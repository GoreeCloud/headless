// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"syscall"
	"time"
)

const workflowMaxBytes = 16384
const workflowMaxSteps = 4
const workflowMaxMs = 90000

var stepID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

type workflowStep struct {
	ID        string `json:"id"`
	Engine    string `json:"engine"`
	Profile   string `json:"profile"`
	TimeoutMs int64  `json:"timeoutMs"`
}
type workflowPlan struct {
	Version int            `json:"version"`
	Policy  string         `json:"policy"`
	Steps   []workflowStep `json:"steps"`
}
type workflowStepResult struct {
	ID     string  `json:"id"`
	Status string  `json:"status"`
	Result *result `json:"result,omitempty"`
	Error  string  `json:"error,omitempty"`
}
type workflowResult struct {
	Version   int                  `json:"version"`
	Policy    string               `json:"policy"`
	Status    string               `json:"status"`
	Planned   int                  `json:"planned"`
	Completed int                  `json:"completed"`
	Steps     []workflowStepResult `json:"steps"`
}

func decodeWorkflow(r io.Reader) (workflowPlan, error) {
	var p workflowPlan
	data, e := io.ReadAll(io.LimitReader(r, workflowMaxBytes+1))
	if e != nil {
		return p, e
	}
	if len(data) > workflowMaxBytes {
		return p, errors.New("workflow exceeds 16 KiB")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF {
		return p, errors.New("invalid workflow JSON")
	}
	if p.Version != 1 || (p.Policy != mixedPolicy && p.Policy != isolatedOnlyPolicy) || len(p.Steps) < 1 || len(p.Steps) > workflowMaxSteps {
		return p, errors.New("unsupported workflow version, policy or step count")
	}
	seen := map[string]bool{}
	var total int64
	for _, s := range p.Steps {
		if !stepID.MatchString(s.ID) || seen[s.ID] || s.Profile == "" || !validProfile(s.Profile, s.Engine) || !supports(s.Engine, "json") || s.TimeoutMs < 250 || s.TimeoutMs > 45000 {
			return p, errors.New("invalid workflow step")
		}
		if p.Policy == isolatedOnlyPolicy && s.Profile != isolatedProfile {
			return p, errors.New("workflow policy prohibits standard step")
		}
		seen[s.ID] = true
		total += s.TimeoutMs
	}
	if total > workflowMaxMs {
		return p, errors.New("workflow deadlines exceed 90 seconds")
	}
	return p, nil
}
func readWorkflow(path string) (workflowPlan, error) {
	fd, e := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if e != nil {
		return workflowPlan{}, errors.New("cannot open workflow file")
	}
	f := os.NewFile(uintptr(fd), "workflow")
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() {
		return workflowPlan{}, errors.New("workflow must be a regular non-symlink file")
	}
	return decodeWorkflow(f)
}
func workflowExecute(ctx context.Context, p workflowPlan, runner func(context.Context, options) (result, error)) (workflowResult, error) {
	return workflowExecuteProgress(ctx, p, runner, nil)
}
func workflowExecuteProgress(ctx context.Context, p workflowPlan, runner func(context.Context, options) (result, error), progress func(workflowResult)) (workflowResult, error) {
	ctx, cancel := context.WithTimeout(ctx, workflowMaxMs*time.Millisecond)
	defer cancel()
	out := workflowResult{Version: 1, Policy: p.Policy, Status: "succeeded", Planned: len(p.Steps), Steps: []workflowStepResult{}}
	for _, s := range p.Steps {
		var r result
		e := ctx.Err()
		if e == nil {
			r, e = runner(ctx, options{mode: "fixture", engine: s.Engine, format: "json", isolated: s.Profile == isolatedProfile, timeout: time.Duration(s.TimeoutMs) * time.Millisecond})
		}
		if e == nil && s.Profile == isolatedProfile && !validIsolation(r.Isolation) {
			e = errors.New("invalid isolation receipt")
		}
		if e != nil {
			code := "fixture_failed"
			if errors.Is(e, errIsolationCleanup) {
				code = "worker_cleanup_unconfirmed"
			} else if errors.Is(e, context.DeadlineExceeded) {
				code = "deadline_exceeded"
			} else if errors.Is(e, context.Canceled) {
				code = "cancelled"
			}
			out.Status = "failed"
			out.Steps = append(out.Steps, workflowStepResult{ID: s.ID, Status: "failed", Error: code})
			return out, fmt.Errorf("workflow stopped at %s: %s: %w", s.ID, code, e)
		}
		r.Artifact = ""
		r.Output = ""
		out.Steps = append(out.Steps, workflowStepResult{ID: s.ID, Status: "succeeded", Result: &r})
		out.Completed++
		if progress != nil {
			snapshot := out
			snapshot.Steps = append([]workflowStepResult(nil), out.Steps...)
			progress(snapshot)
		}
	}
	return out, nil
}
func workflowRun(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 2 || (args[0] != "validate" && args[0] != "run") {
		return errors.New("usage: gc-headless workflow validate|run PLAN.json")
	}
	p, e := readWorkflow(args[1])
	if e != nil {
		return e
	}
	enc := json.NewEncoder(out)
	if args[0] == "validate" {
		return enc.Encode(map[string]any{"status": "valid", "version": p.Version, "policy": p.Policy, "steps": len(p.Steps)})
	}
	r, e := workflowExecute(ctx, p, worker)
	if writeErr := enc.Encode(r); writeErr != nil {
		return errors.Join(e, writeErr)
	}
	return e
}
