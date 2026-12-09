// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	local "github.com/GoreeCloud/headless/sdk/go/client"
	"io"
	"net/http"
	"time"
)

func parseLibraryRequest(w http.ResponseWriter, r *http.Request) (local.LibraryRequest, error) {
	var q local.LibraryRequest
	if r.Header.Get("Content-Type") != "application/json" {
		return q, errors.New("JSON required")
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, workflowMaxBytes))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF || !stepID.MatchString(q.Name) {
		return q, errors.New("invalid library request")
	}
	switch q.Action {
	case "save-workflow":
		if q.Plan == nil || q.Kind != "" || q.SHA256 != "" || q.JobID != "" || q.MaxChangedBps != 0 {
			return q, errors.New("invalid save")
		}
	case "show-workflow", "run-workflow":
		if q.Plan != nil || q.Kind != "" || q.SHA256 != "" || q.JobID != "" || q.MaxChangedBps != 0 {
			return q, errors.New("invalid workflow request")
		}
	case "save-baseline":
		if q.Plan != nil || q.Kind != "" || q.SHA256 != "" || !visualJobID.MatchString(q.JobID) || q.MaxChangedBps != 0 {
			return q, errors.New("invalid baseline save")
		}
	case "check-baseline":
		if q.Plan != nil || q.Kind != "" || q.SHA256 != "" || !visualJobID.MatchString(q.JobID) || q.MaxChangedBps < 0 || q.MaxChangedBps > 10000 {
			return q, errors.New("invalid baseline check")
		}
	case "remove":
		if q.Plan != nil || q.JobID != "" || q.MaxChangedBps != 0 || !validLibraryKey(q.Kind, q.Name) || len(q.SHA256) != 64 {
			return q, errors.New("invalid removal")
		}
	default:
		return q, errors.New("invalid library action")
	}
	return q, nil
}
func (s *fixtureService) listLibrary(w http.ResponseWriter, r *http.Request) {
	store, e := openLibrary()
	if e != nil {
		reject(w, 409, "library_unavailable")
		return
	}
	defer store.close()
	rows, e := store.list()
	if e != nil {
		reject(w, 409, "library_unavailable")
		return
	}
	reply(w, 200, rows)
}
func (s *fixtureService) baselineFromJob(id string) (*libraryBaseline, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purge(time.Now())
	j := s.jobs[id]
	if j == nil || j.view.Kind == "document" || j.view.State != "succeeded" || j.view.Format != "png" || j.view.Result == nil {
		return nil, errors.New("completed PNG required")
	}
	v := j.view.Result
	if len(j.artifact) != v.Bytes || libraryDigest(j.artifact) != v.SHA256 || !validEvidence(*v) {
		return nil, errors.New("artifact integrity failed")
	}
	return &libraryBaseline{Engine: j.view.Engine, Profile: j.view.Profile, BrowserVersion: v.BrowserVersion, Playwright: v.Playwright, Semantic: v.Semantic, PNG: j.artifact}, nil
}
func (s *fixtureService) libraryAction(w http.ResponseWriter, r *http.Request) {
	q, e := parseLibraryRequest(w, r)
	if e != nil {
		reject(w, 400, "invalid_library_request")
		return
	}
	store, e := openLibrary()
	if e != nil {
		reject(w, 409, "library_unavailable")
		return
	}
	defer store.close()
	fail := func() { reject(w, 409, "library_operation_rejected") }
	switch q.Action {
	case "save-workflow":
		raw, e := json.Marshal(q.Plan)
		if e != nil {
			fail()
			return
		}
		p, e := decodeWorkflow(bytes.NewReader(raw))
		if e != nil {
			reject(w, 400, "invalid_workflow")
			return
		}
		if s.policy == isolatedOnlyPolicy && p.Policy != isolatedOnlyPolicy {
			reject(w, 403, "isolated_policy_required")
			return
		}
		v, e := store.save(libraryRecord{Version: 1, Kind: "workflow", Name: q.Name, Created: time.Now().UTC(), Plan: &p})
		if e != nil {
			fail()
			return
		}
		reply(w, 200, map[string]any{"record": v})
	case "show-workflow", "run-workflow":
		rec, _, e := store.read("workflow", q.Name)
		if e != nil {
			fail()
			return
		}
		if q.Action == "show-workflow" {
			reply(w, 200, map[string]any{"plan": rec.Plan})
			return
		}
		// Shared admission, cancellation, retention and cleanup latch. No execution under library lock.
		s.admitWorkflow(w, *rec.Plan, true)
	case "save-baseline":
		b, e := s.baselineFromJob(q.JobID)
		if e != nil {
			fail()
			return
		}
		if s.policy == isolatedOnlyPolicy && b.Profile != isolatedProfile {
			reject(w, 403, "isolated_policy_required")
			return
		}
		v, e := store.save(libraryRecord{Version: 1, Kind: "baseline", Name: q.Name, Created: time.Now().UTC(), Baseline: b})
		if e != nil {
			fail()
			return
		}
		reply(w, 200, map[string]any{"record": v})
	case "check-baseline":
		rec, _, e := store.read("baseline", q.Name)
		if e != nil {
			fail()
			return
		}
		b, e := s.baselineFromJob(q.JobID)
		if e != nil {
			fail()
			return
		}
		if s.policy == isolatedOnlyPolicy && rec.Baseline.Profile != isolatedProfile {
			reject(w, 403, "isolated_policy_required")
			return
		}
		receipt, semantic, status, e := compareLibraryBaseline(r.Context(), rec.Baseline, b, q.MaxChangedBps)
		if e != nil {
			fail()
			return
		}
		reply(w, 200, map[string]any{"status": status, "visual": receipt, "semanticChanged": semantic})
	case "remove":
		if e := store.remove(q.Kind, q.Name, q.SHA256); e != nil {
			fail()
			return
		}
		reply(w, 200, map[string]string{"status": "removed"})
	}
}
