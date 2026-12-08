// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func awaitWorkflow(t *testing.T, s *fixtureService, id string) jobView {
	t.Helper()
	until := time.Now().Add(2 * time.Second)
	for time.Now().Before(until) {
		s.mu.Lock()
		v := s.jobs[id].view
		s.mu.Unlock()
		if v.Finished != nil {
			return v
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("workflow did not finish")
	return jobView{}
}
func TestWorkflowSharedAdmissionAndCancel(t *testing.T) {
	started := make(chan struct{})
	s := newService(context.Background(), "test", func(ctx context.Context, o options) (result, error) {
		close(started)
		<-ctx.Done()
		return result{}, ctx.Err()
	})
	defer s.close()
	h := s.handler()
	body := `{"version":1,"policy":"mixed","steps":[{"id":"first","engine":"chromium","profile":"standard","timeoutMs":1000},{"id":"second","engine":"firefox","profile":"standard","timeoutMs":1000}]}`
	if w := request(h, "POST", "/v1/workflows", body, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := request(h, "POST", "/v1/workflows", strings.Replace(body, `"id":"first"`, `"id":"first","url":"https://example.com"`, 1), "test"); w.Code != 400 {
		t.Fatal(w.Code)
	}
	w := request(h, "POST", "/v1/workflows", body, "test")
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	var j jobView
	if e := json.Unmarshal(w.Body.Bytes(), &j); e != nil {
		t.Fatal(e)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("worker not started")
	}
	if w = request(h, "POST", "/v1/jobs", `{"engine":"chromium","format":"json","timeoutMs":1000}`, "test"); w.Code != 429 {
		t.Fatal(w.Code)
	}
	if w = request(h, "POST", "/v1/workflows", body, "test"); w.Code != 429 {
		t.Fatal(w.Code)
	}
	if w = request(h, "DELETE", "/v1/jobs/"+j.ID, "", "test"); w.Code != 202 {
		t.Fatal(w.Code)
	}
	v := awaitWorkflow(t, s, j.ID)
	if v.State != "cancelled" || v.Workflow.Completed != 0 || len(v.Workflow.Steps) != 1 {
		t.Fatal(v)
	}
	if w = request(h, "GET", "/v1/jobs/"+j.ID+"/artifact", "", "test"); w.Code != 409 {
		t.Fatal(w.Code)
	}
	if w = request(h, "DELETE", "/v1/jobs/"+j.ID, "", "test"); w.Code != 204 {
		t.Fatal(w.Code)
	}
}
func TestWorkflowPolicyAndCleanupLatch(t *testing.T) {
	calls := 0
	s := newService(context.Background(), "test", func(ctx context.Context, o options) (result, error) {
		calls++
		if !o.isolated {
			t.Error("downgrade")
		}
		return result{}, errors.Join(context.Canceled, errIsolationCleanup)
	})
	s.policy = isolatedOnlyPolicy
	defer s.close()
	h := s.handler()
	body := `{"version":1,"policy":"isolated-only","steps":[{"id":"first","engine":"chromium","profile":"isolated","timeoutMs":1000},{"id":"second","engine":"chromium","profile":"isolated","timeoutMs":1000}]}`
	if w := request(h, "POST", "/v1/workflows", strings.Replace(body, "isolated-only", "mixed", 1), "test"); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w := request(h, "POST", "/v1/workflows", body, "test")
	if w.Code != 202 {
		t.Fatal(w.Code)
	}
	var j jobView
	_ = json.Unmarshal(w.Body.Bytes(), &j)
	v := awaitWorkflow(t, s, j.ID)
	if v.Error != "worker_cleanup_unconfirmed" || v.State != "failed" || calls != 1 {
		t.Fatal(v, calls)
	}
	if w = request(h, "POST", "/v1/workflows", body, "test"); w.Code != 503 {
		t.Fatal(w.Code)
	}
}
