// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecoveryJournal(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	g, e := openRecovery()
	if e != nil {
		t.Fatal(e)
	}
	defer g.close()
	if e = g.check(); e != nil {
		t.Fatal(e)
	}
	if x, e := openRecovery(); !errors.Is(e, errWorkerBusy) {
		if x != nil {
			x.close()
		}
		t.Fatal("lock not exclusive", e)
	}
	unit := "gc-headless-fixture-" + strings.Repeat("a", 32) + ".service"
	if e = g.begin(unit); e != nil {
		t.Fatal(e)
	}
	r, e := g.read()
	if e != nil || r.Unit != unit {
		t.Fatal(r, e)
	}
	if e = g.check(); !errors.Is(e, errIsolationCleanup) {
		t.Fatal("pending record not blocked", e)
	}
	boot, e := bootID()
	if e != nil {
		t.Fatal(e)
	}
	if priorBoot(r, boot) || !priorBoot(r, "00000000-0000-0000-0000-000000000000") {
		t.Fatal("boot comparison")
	}
	if e = g.clear(); e != nil {
		t.Fatal(e)
	}
	if e = g.check(); e != nil {
		t.Fatal(e)
	}
}
func TestRecoveryAcrossOpenAndSameBoot(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	g, e := openRecovery()
	if e != nil {
		t.Fatal(e)
	}
	if e = g.begin("gc-headless-fixture-" + strings.Repeat("b", 32) + ".service"); e != nil {
		t.Fatal(e)
	}
	g.close()
	if e = recoveryPreflight(); !errors.Is(e, errIsolationCleanup) {
		t.Fatal(e)
	}
	var out bytes.Buffer
	if e = recoveryRun(context.Background(), []string{"status"}, &out); e != nil || !strings.Contains(out.String(), `"status":"blocked"`) {
		t.Fatal(out.String(), e)
	}
	if e = recoveryRun(context.Background(), []string{"acknowledge-reboot"}, &out); e == nil {
		t.Fatal("same boot cleared")
	}
	if e = recoveryPreflight(); !errors.Is(e, errIsolationCleanup) {
		t.Fatal(e)
	}
}
func TestMalformedRecoveryFailsClosed(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	g, e := openRecovery()
	if e != nil {
		t.Fatal(e)
	}
	defer g.close()
	p := filepath.Join(g.dir, "pending.json")
	if e = os.WriteFile(p, []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = g.check(); !errors.Is(e, errIsolationCleanup) {
		t.Fatal(e)
	}
	if e = os.Remove(p); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink("lock", p); e != nil {
		t.Fatal(e)
	}
	if e = g.check(); !errors.Is(e, errIsolationCleanup) {
		t.Fatal(e)
	}
}
