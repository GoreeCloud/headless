// SPDX-License-Identifier: Apache-2.0
package main

import "strings"

type semanticReceipt struct {
	Before string `json:"before"`
	After  string `json:"after"`
}
type traceEvent struct {
	Stage     string `json:"stage"`
	ElapsedMs int64  `json:"elapsedMs"`
}

func validEvidence(r result) bool {
	if r.Semantic == nil {
		return false
	}
	const prefix = "- main:\n  - heading \"Headless fixture\" [level=1]\n  - button \"Verify action\"\n  - status: "
	if strings.TrimSpace(r.Semantic.Before) != prefix+"ready" || strings.TrimSpace(r.Semantic.After) != prefix+"verified" {
		return false
	}
	stages := []string{"browser_launched", "fixture_rendered", "before_observed", "action_completed", "after_verified", "artifact_ready", "browser_closed"}
	if len(r.Trace) != len(stages) {
		return false
	}
	var last int64
	for i, e := range r.Trace {
		if e.Stage != stages[i] || e.ElapsedMs < last || e.ElapsedMs > r.DurationMs {
			return false
		}
		last = e.ElapsedMs
	}
	return true
}
