// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	local "github.com/GoreeCloud/headless/sdk/go/client"
	"io"
	"time"
)

func clientRun(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("client", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	dir := f.String("runtime", "", "")
	if e := f.Parse(args); e != nil {
		return e
	}
	a := f.Args()
	if *dir == "" || len(a) == 0 {
		return errors.New("usage: gc-headless client --runtime DIR health|engines|overview|submit|job|delete|download")
	}
	c, e := local.Open(*dir)
	if e != nil {
		return e
	}
	enc := json.NewEncoder(out)
	switch a[0] {
	case "health", "engines", "overview":
		if len(a) != 1 {
			return errors.New("unexpected argument")
		}
		switch a[0] {
		case "health":
			v, e := c.Health(ctx)
			if e != nil {
				return e
			}
			return enc.Encode(v)
		case "engines":
			v, e := c.Engines(ctx)
			if e != nil {
				return e
			}
			return enc.Encode(v)
		default:
			v, e := c.Overview(ctx)
			if e != nil {
				return e
			}
			return enc.Encode(v)
		}
	case "submit":
		p := flag.NewFlagSet("submit", flag.ContinueOnError)
		p.SetOutput(io.Discard)
		engine := p.String("engine", "chromium", "")
		format := p.String("format", "json", "")
		profile := p.String("profile", standardProfile, "")
		timeout := p.Duration("timeout", maxTimeout, "")
		if e := p.Parse(a[1:]); e != nil {
			return e
		}
		if p.NArg() != 0 || !validProfile(*profile, *engine) || !supports(*engine, *format) || *timeout < 250*time.Millisecond || *timeout > maxTimeout {
			return errors.New("invalid fixture request")
		}
		j, e := c.Submit(ctx, local.Request{Profile: *profile, Engine: *engine, Format: *format, TimeoutMs: timeout.Milliseconds()})
		if e != nil {
			return e
		}
		return enc.Encode(j)
	case "workflow":
		if len(a) != 2 {
			return errors.New("workflow requires a plan file")
		}
		plan, e := readWorkflow(a[1])
		if e != nil {
			return e
		}
		p := local.WorkflowPlan{Version: plan.Version, Policy: plan.Policy}
		for _, st := range plan.Steps {
			p.Steps = append(p.Steps, local.WorkflowStep{ID: st.ID, Engine: st.Engine, Profile: st.Profile, TimeoutMs: st.TimeoutMs})
		}
		j, e := c.SubmitWorkflow(ctx, p)
		if e != nil {
			return e
		}
		return enc.Encode(j)
	case "job":
		if len(a) != 2 {
			return errors.New("job requires ID")
		}
		j, e := c.Job(ctx, a[1])
		if e != nil {
			return e
		}
		return enc.Encode(j)
	case "delete":
		if len(a) != 2 {
			return errors.New("delete requires ID")
		}
		if e := c.Delete(ctx, a[1]); e != nil {
			return e
		}
		return enc.Encode(map[string]string{"id": a[1], "status": "accepted"})
	case "download":
		if len(a) != 3 {
			return errors.New("download requires ID and new output file")
		}
		j, b, e := c.Artifact(ctx, a[1])
		if e != nil {
			return e
		}
		n, digest, e := saveArtifact(a[2], j.Format, base64.StdEncoding.EncodeToString(b))
		if e != nil {
			return e
		}
		return enc.Encode(map[string]any{"id": j.ID, "output": a[2], "bytes": n, "sha256": digest})
	default:
		return errors.New("unsupported client command")
	}
}
