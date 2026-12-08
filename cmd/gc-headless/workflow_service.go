// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"time"
)

// Workflows and fixtures share the same job inventory and admission budget.
func (s *fixtureService) createWorkflow(w http.ResponseWriter, r *http.Request) {
	ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || ct != "application/json" {
		reject(w, 415, "json_required")
		return
	}
	p, err := decodeWorkflow(http.MaxBytesReader(w, r.Body, workflowMaxBytes))
	if err != nil {
		reject(w, 400, "invalid_workflow")
		return
	}
	s.admitWorkflow(w, p, false)
}
func (s *fixtureService) admitWorkflow(w http.ResponseWriter, p workflowPlan, library bool) {
	if s.policy == isolatedOnlyPolicy && p.Policy != isolatedOnlyPolicy {
		reject(w, 403, "isolated_policy_required")
		return
	}
	id, err := randomHex(16)
	if err != nil {
		reject(w, 500, "id_unavailable")
		return
	}
	s.mu.Lock()
	s.purge(time.Now())
	if s.blocked {
		s.mu.Unlock()
		reject(w, 503, "worker_cleanup_unconfirmed")
		return
	}
	if s.closing || s.ctx.Err() != nil {
		s.mu.Unlock()
		reject(w, 503, "shutting_down")
		return
	}
	if s.active || len(s.jobs) >= jobLimit {
		s.mu.Unlock()
		w.Header().Set("Retry-After", "1")
		reject(w, 429, "capacity_exhausted")
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	view := jobView{Kind: "workflow", ID: id, State: "running", Engine: "workflow", Format: "json", Profile: p.Policy, Created: time.Now().UTC(), Workflow: &workflowResult{Version: 1, Policy: p.Policy, Status: "running", Planned: len(p.Steps), Steps: []workflowStepResult{}}}
	j := &job{view: view, cancel: cancel}
	s.jobs[id] = j
	s.active = true
	s.wg.Add(1)
	s.mu.Unlock()
	go s.executeWorkflow(ctx, j, p)
	w.Header().Set("Location", "/v1/jobs/"+id)
	if library {
		reply(w, 200, map[string]any{"job": view})
	} else {
		reply(w, 202, view)
	}
}
func (s *fixtureService) executeWorkflow(ctx context.Context, j *job, p workflowPlan) {
	defer s.wg.Done()
	out, err := workflowExecuteProgress(ctx, p, s.runner, func(v workflowResult) {
		s.mu.Lock()
		defer s.mu.Unlock()
		v.Status = "running"
		j.view.Workflow = &v
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	defer j.cancel()
	s.active = false
	now := time.Now().UTC()
	j.view.Finished = &now
	switch {
	case errors.Is(err, errIsolationCleanup):
		s.blocked = true
		j.view.State = "failed"
		j.view.Error = "worker_cleanup_unconfirmed"
	case ctx.Err() != nil:
		j.view.State = "cancelled"
		j.view.Error = "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		j.view.State = "failed"
		j.view.Error = "deadline_exceeded"
	case err != nil:
		j.view.State = "failed"
		j.view.Error = "workflow_failed"
	default:
		j.view.State = "succeeded"
	}
	out.Status = j.view.State
	j.view.Workflow = &out
}
