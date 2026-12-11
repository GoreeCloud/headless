// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

const maxOutput = 4 << 20
const maxTimeout = 45 * time.Second

type result struct {
	Document        *documentReceipt     `json:"document,omitempty"`
	FixtureState    *fixtureStateReceipt `json:"fixtureState,omitempty"`
	Preferences     *preferenceReceipt   `json:"preferences,omitempty"`
	Semantic        *semanticReceipt     `json:"semantic,omitempty"`
	Trace           []traceEvent         `json:"trace,omitempty"`
	Isolation       *isolationReceipt    `json:"isolation,omitempty"`
	Engine          string               `json:"engine"`
	BrowserVersion  string               `json:"browserVersion,omitempty"`
	Playwright      string               `json:"playwright"`
	Title           string               `json:"title,omitempty"`
	Before          string               `json:"before,omitempty"`
	State           string               `json:"state,omitempty"`
	Format          string               `json:"format,omitempty"`
	Scope           string               `json:"scope,omitempty"`
	SandboxRequired bool                 `json:"sandboxRequired,omitempty"`
	DurationMs      int64                `json:"durationMs,omitempty"`
	Artifact        string               `json:"artifact,omitempty"`
	Output          string               `json:"output,omitempty"`
	Bytes           int                  `json:"bytes,omitempty"`
	SHA256          string               `json:"sha256,omitempty"`
}
type capability struct {
	Engine  string   `json:"engine"`
	Status  string   `json:"status"`
	Formats []string `json:"formats"`
}

var capabilities = []capability{
	{"chromium", "fixture-preview", []string{"json", "png", "pdf"}},
	{"firefox", "fixture-preview", []string{"json", "png"}},
	{"webkit", "fixture-preview", []string{"json", "png"}},
	{"servo", "research", []string{}},
}

func supports(engine, format string) bool {
	for _, c := range capabilities {
		if c.Engine == engine {
			for _, f := range c.Formats {
				if f == format {
					return true
				}
			}
		}
	}
	return false
}

type limited struct {
	b   bytes.Buffer
	max int
}

func (l *limited) Write(p []byte) (int, error) {
	if len(p) > l.max-l.b.Len() {
		return 0, errors.New("worker output limit exceeded")
	}
	return l.b.Write(p)
}

type options struct {
	document                     *renderDocument
	stateMode                    string
	preferences                  *sessionProfile
	isolated                     bool
	mode, engine, format, output string
	timeout                      time.Duration
}

func parse(args []string) (options, error) {
	o := options{engine: "chromium", format: "json", timeout: maxTimeout}
	if len(args) == 1 && args[0] == "doctor" {
		o.mode = "doctor"
		return o, nil
	}
	if len(args) == 2 && args[0] == "engines" && args[1] == "list" {
		o.mode = "engines"
		return o, nil
	}
	if len(args) == 1 && args[0] == "matrix" {
		o.mode = "matrix"
		return o, nil
	}
	if len(args) == 0 || args[0] != "fixture" {
		return o, errors.New("usage: gc-headless client | serve | doctor | engines list | matrix | fixture [--engine chromium|firefox|webkit --format json|png|pdf --output FILE --timeout DURATION --isolated]")
	}
	o.mode = "fixture"
	f := flag.NewFlagSet("fixture", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVar(&o.engine, "engine", o.engine, "")
	f.StringVar(&o.format, "format", o.format, "")
	f.StringVar(&o.output, "output", "", "")
	f.DurationVar(&o.timeout, "timeout", o.timeout, "")
	f.BoolVar(&o.isolated, "isolated", false, "")
	if err := f.Parse(args[1:]); err != nil {
		return o, err
	}
	if f.NArg() != 0 {
		return o, errors.New("unexpected argument")
	}
	if o.isolated && o.engine != "chromium" {
		return o, errors.New("isolated preview supports Chromium only")
	}
	if !supports(o.engine, o.format) {
		return o, errors.New("unsupported engine/format combination")
	}
	if o.timeout < 250*time.Millisecond || o.timeout > maxTimeout {
		return o, errors.New("timeout must be between 250ms and 45s")
	}
	if (o.format == "json" && o.output != "") || (o.format != "json" && o.output == "") {
		return o, errors.New("png/pdf require --output; json does not accept --output")
	}
	return o, nil
}
func worker(parent context.Context, o options) (r result, err error) {
	if o.mode == "document" && (!o.isolated || o.engine != "chromium" || o.document == nil || !validDocument(*o.document) || (o.format != "png" && o.format != "pdf") || o.preferences != nil || o.stateMode != "") {
		return r, errors.New("invalid document scope")
	}
	if o.mode != "document" && o.document != nil {
		return r, errors.New("unexpected document input")
	}
	if o.stateMode != "" && (o.preferences == nil || !o.isolated || ((o.stateMode != "capture" || o.preferences.Version != 1) && (o.stateMode != "restore" || o.preferences.Version != 2))) {
		return r, errors.New("invalid fixture-state execution scope")
	}
	if o.preferences != nil && (!o.isolated || o.engine != "chromium" || o.mode != "fixture" || o.format != "json" || !validSessionProfile(*o.preferences)) {
		return r, errors.New("invalid preference execution scope")
	}
	ctx, cancel := context.WithTimeout(parent, o.timeout)
	defer cancel()
	path, err := filepath.Abs("workers/fixture.cjs")
	if err != nil {
		return r, err
	}
	if st, e := os.Stat(path); e != nil || !st.Mode().IsRegular() {
		return r, errors.New("run from the Headless checkout root")
	}
	guard, err := openRecovery()
	if err != nil {
		return r, err
	}
	defer guard.close()
	if err = guard.check(); err != nil {
		return r, err
	}
	// Only a uniquely created, owner-private scratch directory is removed.
	scratch, err := os.MkdirTemp("", "gc-headless-")
	if err != nil {
		return r, err
	}
	defer func() {
		if errors.Is(err, errIsolationCleanup) {
			return
		}
		if e := os.RemoveAll(scratch); e != nil {
			err = errors.Join(err, fmt.Errorf("scratch cleanup: %w", e))
		}
	}()
	args := []string{path, o.mode}
	if o.mode == "fixture" {
		args = append(args, o.engine, o.format)
	}
	cmd := exec.CommandContext(ctx, "node", args...)
	for _, key := range []string{"PATH", "HOME", "XDG_CACHE_HOME", "LANG", "LC_ALL"} {
		if val, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+val)
		}
	}
	cmd.Env = append(cmd.Env, "TMPDIR="+scratch)
	// Allow the pinned Playwright signal handler to close its detached browser process.
	// This is not a hard process-tree or hostile-workload containment boundary.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	var stopUnit func() error
	if o.isolated {
		id, e := randomHex(16)
		if e != nil {
			return r, e
		}
		unit := "gc-headless-fixture-" + id + ".service"
		cmd, stopUnit, err = isolatedCommand(ctx, o, scratch, unit)
		if err != nil {
			return r, err
		}
		cmd.WaitDelay = 5 * time.Second
		if err = guard.begin(unit); err != nil {
			return r, err
		}
		// Clear the durable record only after the owned unit has stopped.
		defer func() {
			if e := stopUnit(); e != nil {
				err = errors.Join(err, e)
				return
			}
			if e := guard.clear(); e != nil {
				err = errors.Join(err, e)
			}
		}()
	}
	stdout := &limited{max: maxOutput}
	stderr := &limited{max: 16 << 10}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if e := cmd.Run(); e != nil {
		if ctx.Err() != nil {
			return r, fmt.Errorf("worker cancelled: %w", ctx.Err())
		}
		return r, fmt.Errorf("worker failed: %w: %s", e, stderr.b.String())
	}
	if e := ctx.Err(); e != nil {
		return r, e
	}
	if e := decodeWorkerReceipt(stdout.b.Bytes(), &r); e != nil {
		return r, fmt.Errorf("invalid worker response: %w", e)
	}
	if o.mode == "document" {
		if r.Engine != o.engine || r.Playwright != "1.65.2" || r.Scope != "structured-document-only" || r.Format != o.format || r.State != "rendered" || r.BrowserVersion == "" || r.Document == nil || !validIsolation(r.Isolation) || r.Preferences != nil || r.FixtureState != nil || r.Semantic != nil || r.Artifact == "" {
			return r, errors.New("document outcome not verified")
		}
		return r, nil
	}
	if r.Document != nil {
		return r, errors.New("unexpected document receipt")
	}
	if r.Engine != o.engine || r.Playwright != "1.65.2" || r.Scope != "fixed-fixture-only" {
		return r, errors.New("unexpected worker identity or scope")
	}
	if o.mode == "doctor" {
		if !r.SandboxRequired {
			return r, errors.New("unexpected worker policy")
		}
		return r, nil
	}
	if r.Before != "ready" || r.State != "verified" || r.Title != "Headless fixture" || r.BrowserVersion == "" || r.Format != o.format {
		return r, errors.New("fixture outcome not verified")
	}
	if !validEvidence(r) {
		return r, errors.New("semantic/trace evidence not verified")
	}
	if o.isolated && !validIsolation(r.Isolation) {
		return r, errors.New("isolation receipt not verified")
	}
	if !validFixtureStateReceipt(o.stateMode, r.FixtureState) {
		return r, errors.New("fixture state receipt not verified")
	}
	if !validPreferenceReceipt(o.preferences, r.Preferences) {
		return r, errors.New("preference receipt not verified")
	}
	if !o.isolated && r.Isolation != nil {
		return r, errors.New("unexpected isolation receipt")
	}
	return r, nil
}
func decodeArtifact(format, encoded string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || len(raw) > maxOutput {
		return nil, errors.New("invalid artifact length")
	}
	if format == "png" && !bytes.HasPrefix(raw, []byte{137, 80, 78, 71, 13, 10, 26, 10}) {
		return nil, errors.New("invalid PNG signature")
	}
	if format == "pdf" && !bytes.HasPrefix(raw, []byte("%PDF-")) {
		return nil, errors.New("invalid PDF signature")
	}
	if format != "png" && format != "pdf" {
		return nil, errors.New("unsupported artifact")
	}
	return raw, nil
}
func saveArtifact(path, format, encoded string) (int, string, error) {
	raw, err := decodeArtifact(format, encoded)
	if err != nil {
		return 0, "", err
	}
	if err = publishArtifact(path, raw); err != nil {
		return 0, "", err
	}
	digest := sha256.Sum256(raw)
	return len(raw), hex.EncodeToString(digest[:]), nil
}
func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "destination" {
		return destinationRun(args[1:], out)
	}
	if len(args) > 0 && args[0] == "document" {
		return documentRun(ctx, args[1:], out)
	}
	if len(args) > 0 && args[0] == "session" {
		if len(args) > 1 && (args[1] == "rotate" || args[1] == "checkpoint") {
			return sessionDerive(ctx, args[1], args[2:], out)
		}
		if len(args) > 1 && args[1] == "run" {
			return sessionFixture(ctx, args[2:], out)
		}
		return sessionRun(args[1:], out)
	}
	if len(args) > 0 && args[0] == "monitor" {
		return monitorRun(ctx, args[1:], out)
	}
	if len(args) > 0 && args[0] == "library" {
		return libraryRun(ctx, args[1:], out)
	}
	if len(args) > 0 && args[0] == "visual" {
		return visualRun(ctx, args[1:], out)
	}
	if len(args) > 0 && args[0] == "recovery" {
		return recoveryRun(ctx, args[1:], out)
	}
	if len(args) > 0 && args[0] == "workflow" {
		return workflowRun(ctx, args[1:], out)
	}
	if len(args) > 0 && args[0] == "console" {
		return consoleRun(ctx, args[1:], out)
	}
	if len(args) > 0 && args[0] == "client" {
		return clientRun(ctx, args[1:], out)
	}
	if len(args) > 0 && args[0] == "serve" {
		return serve(ctx, args[1:], out)
	}
	o, err := parse(args)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	if o.mode == "engines" {
		return enc.Encode(capabilities)
	}
	if o.mode == "matrix" {
		results := []result{}
		for _, c := range capabilities {
			if !supports(c.Engine, "json") {
				continue
			}
			r, e := worker(ctx, options{mode: "fixture", engine: c.Engine, format: "json", timeout: maxTimeout})
			if e != nil {
				return fmt.Errorf("%s: %w", c.Engine, e)
			}
			results = append(results, r)
		}
		return enc.Encode(results)
	}
	r, err := worker(ctx, o)
	if err != nil {
		return err
	}
	if o.output != "" {
		n, digest, e := saveArtifact(o.output, o.format, r.Artifact)
		if e != nil {
			return e
		}
		r.Output = o.output
		r.Bytes = n
		r.SHA256 = digest
	}
	r.Artifact = ""
	return enc.Encode(r)
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
