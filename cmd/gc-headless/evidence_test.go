// SPDX-License-Identifier: Apache-2.0
package main

import "testing"

func TestEvidenceValidation(t *testing.T) {
	prefix := "- main:\n  - heading \"Headless fixture\" [level=1]\n  - button \"Verify action\"\n  - status: "
	r := result{DurationMs: 20, Semantic: &semanticReceipt{Before: prefix + "ready", After: prefix + "verified"}}
	for i, s := range []string{"browser_launched", "fixture_rendered", "before_observed", "action_completed", "after_verified", "artifact_ready", "browser_closed"} {
		r.Trace = append(r.Trace, traceEvent{Stage: s, ElapsedMs: int64(i)})
	}
	if !validEvidence(r) {
		t.Fatal("valid evidence rejected")
	}
	r.Trace[4].ElapsedMs = 1
	if validEvidence(r) {
		t.Fatal("nonmonotonic trace accepted")
	}
	r.Trace[4].ElapsedMs = 4
	r.Semantic.After = prefix + "ready"
	if validEvidence(r) {
		t.Fatal("unverified semantic result accepted")
	}
}
func TestIsolationGate(t *testing.T) {
	r := &isolationReceipt{Profile: "systemd-user-masked-home", Network: "loopback-only", MemoryBytes: 805306368, TaskLimit: 128, CPUQuotaPercent: 100, NoNewPrivileges: true, RootReadOnly: true, HomePrivateTmpfs: true, HomeMasked: true, CheckoutHidden: true, RuntimeReadOnly: true, ScratchWritable: true}
	if !validIsolation(r) {
		t.Fatal("valid receipt rejected")
	}
	r.Network = "host"
	if validIsolation(r) || validIsolation(nil) {
		t.Fatal("unsafe receipt accepted")
	}
	if _, e := parse([]string{"fixture", "--isolated", "--engine", "firefox"}); e == nil {
		t.Fatal("unqualified engine accepted")
	}
}
