// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

const maxOutput = 4 << 20

type result struct {
	Engine          string `json:"engine"`
	BrowserVersion  string `json:"browserVersion,omitempty"`
	Playwright      string `json:"playwright"`
	Title           string `json:"title,omitempty"`
	State           string `json:"state,omitempty"`
	Format          string `json:"format,omitempty"`
	Scope           string `json:"scope,omitempty"`
	SandboxRequired bool   `json:"sandboxRequired,omitempty"`
	Artifact        string `json:"artifact,omitempty"`
	Output          string `json:"output,omitempty"`
	Bytes           int    `json:"bytes,omitempty"`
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

func parse(args []string) (mode, format, output string, err error) {
	if len(args) == 1 && args[0] == "doctor" {
		return "doctor", "", "", nil
	}
	if len(args) == 2 && args[0] == "engines" && args[1] == "list" {
		return "engines", "", "", nil
	}
	if len(args) == 0 || args[0] != "fixture" {
		return "", "", "", errors.New("usage: gc-headless doctor | engines list | fixture [--format json|png|pdf --output FILE]")
	}
	f := flag.NewFlagSet("fixture", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVar(&format, "format", "json", "")
	f.StringVar(&output, "output", "", "")
	if err = f.Parse(args[1:]); err != nil {
		return
	}
	if f.NArg() != 0 {
		err = errors.New("unexpected argument")
		return
	}
	if format != "json" && format != "png" && format != "pdf" {
		err = errors.New("unsupported format")
		return
	}
	if (format == "json" && output != "") || (format != "json" && output == "") {
		err = errors.New("png/pdf require --output; json does not accept --output")
		return
	}
	return "fixture", format, output, nil
}

func worker(ctx context.Context, mode, format string) (result, error) {
	var r result
	// Developer-preview checkout only: run from the verified repository root.
	path, err := filepath.Abs("workers/fixture.cjs")
	if err != nil {
		return r, err
	}
	if st, e := os.Stat(path); e != nil || !st.Mode().IsRegular() {
		return r, errors.New("run from the Headless checkout root")
	}
	args := []string{path, mode}
	if format != "" {
		args = append(args, format)
	}
	cmd := exec.CommandContext(ctx, "node", args...)
	// Do not inherit arbitrary credentials or Node preload settings.
	for _, key := range []string{"PATH", "HOME", "XDG_CACHE_HOME", "TMPDIR", "LANG", "LC_ALL"} {
		if val, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+val)
		}
	}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	stdout := &limited{max: maxOutput}
	stderr := &limited{max: 16 << 10}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return r, fmt.Errorf("worker failed: %w: %s", err, stderr.b.String())
	}
	if err := json.Unmarshal(stdout.b.Bytes(), &r); err != nil {
		return r, fmt.Errorf("invalid worker response: %w", err)
	}
	if r.Engine != "chromium" || r.Playwright != "1.65.2" {
		return r, errors.New("unexpected engine or adapter")
	}
	if mode == "doctor" {
		if !r.SandboxRequired || r.Scope != "fixed-fixture-only" {
			return r, errors.New("unexpected worker policy")
		}
		return r, nil
	}
	if r.State != "verified" || r.Title != "Headless fixture" || r.BrowserVersion == "" || r.Format != format {
		return r, errors.New("fixture outcome not verified")
	}
	return r, nil
}

func saveArtifact(path, format, encoded string) (int, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return 0, err
	}
	if len(raw) == 0 || len(raw) > maxOutput {
		return 0, errors.New("invalid artifact length")
	}
	if format == "png" && !bytes.HasPrefix(raw, []byte{137, 80, 78, 71, 13, 10, 26, 10}) {
		return 0, errors.New("invalid PNG signature")
	}
	if format == "pdf" && !bytes.HasPrefix(raw, []byte("%PDF-")) {
		return 0, errors.New("invalid PDF signature")
	}
	if format != "png" && format != "pdf" {
		return 0, errors.New("unsupported artifact")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return 0, err
	}
	n, writeErr := f.Write(raw)
	closeErr := f.Close()
	if writeErr != nil {
		return n, writeErr
	}
	if closeErr != nil {
		return n, closeErr
	}
	if n != len(raw) {
		return n, io.ErrShortWrite
	}
	return n, nil
}

func run(args []string, out io.Writer) error {
	mode, format, output, err := parse(args)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	if mode == "engines" {
		return enc.Encode([]map[string]string{{"engine": "chromium", "status": "fixture-preview"}, {"engine": "firefox", "status": "planned"}, {"engine": "webkit", "status": "planned"}, {"engine": "servo", "status": "research"}})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	r, err := worker(ctx, mode, format)
	if err != nil {
		return err
	}
	if output != "" {
		n, err := saveArtifact(output, format, r.Artifact)
		if err != nil {
			return err
		}
		r.Output = output
		r.Bytes = n
	}
	r.Artifact = ""
	return enc.Encode(r)
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
