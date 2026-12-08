// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type isolationReceipt struct {
	Profile         string `json:"profile"`
	Network         string `json:"network"`
	MemoryBytes     int64  `json:"memoryBytes"`
	TaskLimit       int    `json:"taskLimit"`
	CPUQuotaPercent int    `json:"cpuQuotaPercent"`
	NoNewPrivileges bool   `json:"noNewPrivileges"`
}

func validIsolation(r *isolationReceipt) bool {
	return r != nil && r.Profile == "systemd-user-private-network" && r.Network == "loopback-only" && r.MemoryBytes == 805306368 && r.TaskLimit == 128 && r.CPUQuotaPercent == 100 && r.NoNewPrivileges
}

// Launch in a uniquely named transient unit. Fixed fixture, no arbitrary command or unit name.
func isolatedCommand(ctx context.Context, o options, scratch string) (*exec.Cmd, func() error, error) {
	if o.engine != "chromium" || o.mode != "fixture" {
		return nil, nil, errors.New("isolation preview supports Chromium fixtures only")
	}
	parent, e := os.Readlink("/proc/self/ns/net")
	if e != nil {
		return nil, nil, e
	}
	node, e := exec.LookPath("node")
	if e != nil {
		return nil, nil, e
	}
	node, e = filepath.Abs(node)
	if e != nil {
		return nil, nil, e
	}
	script, e := filepath.Abs("workers/isolated.cjs")
	if e != nil {
		return nil, nil, e
	}
	cwd, e := os.Getwd()
	if e != nil {
		return nil, nil, e
	}
	id, e := randomHex(16)
	if e != nil {
		return nil, nil, e
	}
	unit := "gc-headless-fixture-" + id + ".service"
	args := []string{"--user", "--wait", "--pipe", "--collect", "--quiet", "--unit=" + unit, "--working-directory=" + cwd,
		"--property=PrivateNetwork=yes", "--property=MemoryMax=768M", "--property=TasksMax=128", "--property=CPUQuota=100%", "--property=NoNewPrivileges=yes", "--property=KillMode=control-group", "--property=TimeoutStopSec=5s", "--property=RuntimeMaxSec=45s", "/usr/bin/env", "-i", "PATH=/usr/bin:/bin", "TMPDIR=" + scratch}
	for _, k := range []string{"HOME", "XDG_CACHE_HOME", "LANG", "LC_ALL"} {
		if v, ok := os.LookupEnv(k); ok {
			args = append(args, k+"="+v)
		}
	}
	args = append(args, node, script, parent, o.mode, o.engine, o.format)
	cmd := exec.CommandContext(ctx, "/usr/bin/systemd-run", args...)
	stop := func() error {
		c, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		// Only our randomly named transient unit. Never touch shared browser or system units.
		x := exec.CommandContext(c, "/usr/bin/systemctl", "--user", "stop", unit)
		if e := x.Run(); e != nil {
			check := exec.CommandContext(c, "/usr/bin/systemctl", "--user", "show", unit, "--property=LoadState", "--property=ActiveState", "--value")
			b, ce := check.Output()
			if ce == nil && (string(b) == "not-found\ninactive\n" || string(b) == "inactive\nnot-found\n") {
				return nil
			}
			return fmt.Errorf("transient unit cleanup not confirmed: %w", e)
		}
		return nil
	}
	return cmd, stop, nil
}
