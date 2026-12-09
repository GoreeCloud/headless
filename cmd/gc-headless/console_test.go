// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	local "github.com/GoreeCloud/headless/sdk/go/client"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeConsole struct{ submitted, deleted bool }

func (f *fakeConsole) Overview(context.Context) (local.Overview, error) {
	return local.Overview{Limit: 8, Accepting: true}, nil
}
func (f *fakeConsole) Engines(context.Context) ([]local.Engine, error) { return nil, nil }
func (f *fakeConsole) Submit(_ context.Context, q local.Request) (local.Job, error) {
	f.submitted = true
	return local.Job{Engine: q.Engine, Format: q.Format}, nil
}
func (f *fakeConsole) Delete(context.Context, string) error { f.deleted = true; return nil }
func (f *fakeConsole) Artifact(context.Context, string) (local.Job, []byte, error) {
	return local.Job{Format: "png"}, []byte("fixture"), nil
}
func TestConsoleBoundary(t *testing.T) {
	f := &fakeConsole{}
	const host = "127.0.0.1:12345"
	const body = `{"engine":"chromium","format":"png","timeoutMs":1000}`
	h := consoleHandler(f, host, "test", map[string][]byte{"index.html": []byte("preview")})
	call := func(method, path, hostname, origin, token, payload string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://"+hostname+path, strings.NewReader(payload))
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if payload != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, v := range []struct {
		method, path, hostname, origin, token, body string
		status                                      int
	}{
		{"GET", "/", host, "", "", "", 200},
		{"GET", "/console/overview", host, "", "", "", 401},
		{"GET", "/console/overview", "example.org", "", "test", "", 403},
		{"GET", "/console/overview", host, "https://example.org", "test", "", 403},
		{"POST", "/console/jobs", host, "", "test", body, 403},
		{"POST", "/console/jobs", host, "http://" + host, "", body, 401},
		{"POST", "/console/jobs", host, "http://" + host, "test", `{"url":"https://example.org"}`, 400},
		{"GET", "/console/overview", host, "", "test", "", 200},
	} {
		w := call(v.method, v.path, v.hostname, v.origin, v.token, v.body)
		if w.Code != v.status {
			t.Fatalf("%s: got %d want %d", v.path, w.Code, v.status)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cache policy missing")
		}
	}
	if f.submitted || f.deleted {
		t.Fatal("rejected requests caused a side effect")
	}
	if w := call("POST", "/console/jobs", host, "http://"+host, "test", body); w.Code != http.StatusAccepted || !f.submitted {
		t.Fatal(w.Code)
	}
	if w := call("DELETE", "/console/jobs/fixture", host, "http://"+host, "test", ""); w.Code != 204 || !f.deleted {
		t.Fatal(w.Code)
	}
	if w := call("GET", "/console/jobs/fixture/artifact", host, "", "test", ""); w.Code != 200 || w.Header().Get("Content-Disposition") != "attachment; filename=fixture.png" {
		t.Fatal(w.Code)
	}
}

func (f *fakeConsole) SubmitWorkflow(_ context.Context, p local.WorkflowPlan) (local.Job, error) {
	f.submitted = true
	return local.Job{Kind: "workflow"}, nil
}

func (f *fakeConsole) CompareVisual(_ context.Context, q local.VisualRequest) (local.VisualResult, error) {
	return local.VisualResult{}, nil
}

func (f *fakeConsole) Library(_ context.Context) ([]local.LibraryInfo, error) {
	return []local.LibraryInfo{}, nil
}
func (f *fakeConsole) LibraryAction(_ context.Context, q local.LibraryRequest) (local.LibraryResult, error) {
	return local.LibraryResult{}, nil
}

func (f *fakeConsole) Schedules(_ context.Context) ([]local.Schedule, error) {
	return []local.Schedule{}, nil
}
func (f *fakeConsole) ScheduleAction(_ context.Context, q local.ScheduleRequest) (local.ScheduleState, error) {
	return local.ScheduleState{}, nil
}

func (f *fakeConsole) Sessions(_ context.Context) ([]local.SessionInfo, error) {
	return []local.SessionInfo{}, nil
}

func (f *fakeConsole) SubmitDocument(_ context.Context, format string, d local.Document) (local.Job, error) {
	f.submitted = true
	return local.Job{Kind: "document", Format: format}, nil
}
