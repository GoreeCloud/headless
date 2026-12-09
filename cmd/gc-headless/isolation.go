// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var errIsolationCleanup = errors.New("transient unit cleanup not confirmed")
var safeMountPath = regexp.MustCompile(`^/[a-zA-Z0-9._/-]+$`)

type isolationReceipt struct {
	Profile          string `json:"profile"`
	Network          string `json:"network"`
	MemoryBytes      int64  `json:"memoryBytes"`
	TaskLimit        int    `json:"taskLimit"`
	CPUQuotaPercent  int    `json:"cpuQuotaPercent"`
	RootReadOnly     bool   `json:"rootReadOnly"`
	HomePrivateTmpfs bool   `json:"homePrivateTmpfs"`
	HomeMasked       bool   `json:"homeMasked"`
	CheckoutHidden   bool   `json:"checkoutHidden"`
	RuntimeReadOnly  bool   `json:"runtimeReadOnly"`
	ScratchWritable  bool   `json:"scratchWritable"`
	NoNewPrivileges  bool   `json:"noNewPrivileges"`
}

func validIsolation(r *isolationReceipt) bool {
	return r != nil && r.Profile == "systemd-user-masked-home" && r.Network == "loopback-only" && r.MemoryBytes == 805306368 && r.TaskLimit == 128 && r.CPUQuotaPercent == 100 && r.NoNewPrivileges && r.RootReadOnly && r.HomePrivateTmpfs && r.HomeMasked && r.CheckoutHidden && r.RuntimeReadOnly && r.ScratchWritable
}
func under(path, base string) bool { return strings.HasPrefix(path, base+"/") }

type runtimeMount struct {
	source, target string
	directory      bool
}

func prepareRuntime(scratch string) (string, string, string, []runtimeMount, error) {
	home, e := os.UserHomeDir()
	if e != nil {
		return "", "", "", nil, e
	}
	cwd, e := os.Getwd()
	if e != nil {
		return "", "", "", nil, e
	}
	home, e = filepath.EvalSymlinks(home)
	if e != nil {
		return "", "", "", nil, e
	}
	cwd, e = filepath.EvalSymlinks(cwd)
	if e != nil {
		return "", "", "", nil, e
	}
	// This profile is intentionally qualified only for a normal Linux /home checkout.
	if !under(home, "/home") || !under(cwd, home) || !safeMountPath.MatchString(home) || !safeMountPath.MatchString(cwd) || !under(scratch, "/tmp") || !safeMountPath.MatchString(scratch) {
		return "", "", "", nil, errors.New("masked-home profile requires qualified home checkout and /tmp scratch")
	}
	node, e := exec.LookPath("node")
	if e != nil {
		return "", "", "", nil, e
	}
	node, e = filepath.EvalSymlinks(node)
	if e != nil {
		return "", "", "", nil, e
	}
	cache := filepath.Join(home, ".cache", "ms-playwright", "chromium_headless_shell-1255")
	if x := os.Getenv("XDG_CACHE_HOME"); x != "" && x != filepath.Join(home, ".cache") {
		return "", "", "", nil, errors.New("custom browser cache not qualified")
	}
	base := filepath.Join(scratch, "run")
	app := filepath.Join(base, "app")
	mounts := []runtimeMount{
		{node, filepath.Join(base, "node"), false},
		{filepath.Join(cwd, "workers", "fixture.cjs"), filepath.Join(app, "workers", "fixture.cjs"), false},
		{filepath.Join(cwd, "workers", "isolated.cjs"), filepath.Join(app, "workers", "isolated.cjs"), false},
		{filepath.Join(cwd, "node_modules", "playwright-core"), filepath.Join(app, "node_modules", "playwright-core"), true},
		{cache, filepath.Join(base, "browsers", "chromium_headless_shell-1255"), true},
	}
	if e = os.Mkdir(filepath.Join(scratch, "home"), 0700); e != nil {
		return "", "", "", nil, e
	}
	for _, m := range mounts {
		if !safeMountPath.MatchString(m.source) || !safeMountPath.MatchString(m.target) {
			return "", "", "", nil, errors.New("unsupported runtime mount path")
		}
		real, e := filepath.EvalSymlinks(m.source)
		if e != nil || real != m.source {
			return "", "", "", nil, errors.New("missing or symlinked runtime source")
		}
		st, e := os.Stat(m.source)
		if e != nil || ((m.directory && !st.IsDir()) || (!m.directory && !st.Mode().IsRegular())) {
			return "", "", "", nil, errors.New("invalid runtime source")
		}
		if m.directory {
			e = os.MkdirAll(m.target, 0700)
		} else {
			if e = os.MkdirAll(filepath.Dir(m.target), 0700); e == nil {
				var f *os.File
				f, e = os.OpenFile(m.target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if e == nil {
					e = f.Close()
				}
			}
		}
		if e != nil {
			return "", "", "", nil, e
		}
	}
	return home, cwd, base, mounts, nil
}

// Launch a fixed fixture or structured document in a uniquely named transient user unit.
func isolatedCommand(ctx context.Context, o options, scratch, unit string) (*exec.Cmd, func() error, error) {
	if o.engine != "chromium" || (o.mode != "fixture" && o.mode != "document") {
		return nil, nil, errors.New("isolation preview supports Chromium fixtures and structured documents only")
	}
	parent, e := os.Readlink("/proc/self/ns/net")
	if e != nil {
		return nil, nil, e
	}
	home, cwd, base, mounts, e := prepareRuntime(scratch)
	if e != nil {
		return nil, nil, e
	}
	if !unitPattern.MatchString(unit) {
		return nil, nil, errors.New("invalid owned unit")
	}
	bindings := make([]string, 0, len(mounts))
	for _, m := range mounts {
		bindings = append(bindings, m.source+":"+m.target)
	}
	args := []string{"--user", "--wait", "--pipe", "--collect", "--quiet", "--unit=" + unit, "--working-directory=" + filepath.Join(base, "app"),
		"--property=PrivateNetwork=yes", "--property=ProtectSystem=strict", "--property=ProtectHome=tmpfs", "--property=ReadWritePaths=" + scratch, "--property=BindReadOnlyPaths=" + strings.Join(bindings, " "),
		"--property=MemoryMax=768M", "--property=TasksMax=128", "--property=CPUQuota=100%", "--property=NoNewPrivileges=yes", "--property=KillMode=control-group", "--property=TimeoutStopSec=5s", "--property=RuntimeMaxSec=45s",
		"/usr/bin/env", "-i", "PATH=/usr/bin:/bin", "TMPDIR=" + scratch, "HOME=" + filepath.Join(scratch, "home"), "PLAYWRIGHT_BROWSERS_PATH=" + filepath.Join(base, "browsers"), "LANG=C.UTF-8",
		filepath.Join(base, "node"), filepath.Join(base, "app", "workers", "isolated.cjs"), parent, home, cwd, o.mode, o.engine, o.format}
	if o.preferences != nil {
		args = append(args, o.preferences.Theme, o.preferences.Locale)
		if o.stateMode != "" {
			args = append(args, o.stateMode)
		}
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/systemd-run", args...)
	if o.mode == "document" {
		raw, e := json.Marshal(o.document)
		if e != nil {
			return nil, nil, e
		}
		cmd.Stdin = strings.NewReader(string(raw))
	}
	stop := func() error {
		c, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		x := exec.CommandContext(c, "/usr/bin/systemctl", "--user", "stop", unit)
		if e := x.Run(); e != nil {
			check := exec.CommandContext(c, "/usr/bin/systemctl", "--user", "show", unit, "--property=LoadState", "--property=ActiveState", "--value")
			b, ce := check.Output()
			if ce == nil && (string(b) == "not-found\ninactive\n" || string(b) == "inactive\nnot-found\n") {
				return nil
			}
			return fmt.Errorf("%w: %v", errIsolationCleanup, e)
		}
		return nil
	}
	return cmd, stop, nil
}
