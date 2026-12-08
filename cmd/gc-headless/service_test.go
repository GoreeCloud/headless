// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func request(h http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func TestServiceAuthAndInput(t *testing.T) {
	s := newService(context.Background(), "test", func(context.Context, options) (result, error) {
		t.Error("worker unexpectedly called")
		return result{}, nil
	})
	defer s.close()
	h := s.handler()
	if w := request(h, "GET", "/v1/health", "", ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := request(h, "GET", "/v1/health", "", "test"); w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Code)
	}
	for _, b := range []string{`{"engine":"chromium","format":"json","timeoutMs":1000,"url":"https://example.com"}`, `{"engine":"webkit","format":"pdf","timeoutMs":1000}`, `{"engine":"chromium","format":"json","timeoutMs":0}`, `{}{}`} {
		if w := request(h, "POST", "/v1/jobs", b, "test"); w.Code != 400 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	r := httptest.NewRequest("GET", "http://localhost/v1/health", nil)
	r.Header.Set("Authorization", "Bearer test")
	r.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}
func TestServiceCancellationAndAdmission(t *testing.T) {
	s := newService(context.Background(), "test", func(ctx context.Context, o options) (result, error) { <-ctx.Done(); return result{}, ctx.Err() })
	defer s.close()
	h := s.handler()
	b := `{"engine":"chromium","format":"json","timeoutMs":1000}`
	w := request(h, "POST", "/v1/jobs", b, "test")
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	var j jobView
	if err := json.Unmarshal(w.Body.Bytes(), &j); err != nil {
		t.Fatal(err)
	}
	if w = request(h, "POST", "/v1/jobs", b, "test"); w.Code != 429 {
		t.Fatal(w.Code)
	}
	if w = request(h, "DELETE", "/v1/jobs/"+j.ID, "", "test"); w.Code != 202 {
		t.Fatal(w.Code)
	}
	deadline := time.Now().Add(time.Second)
	for {
		w = request(h, "GET", "/v1/jobs/"+j.ID, "", "test")
		if strings.Contains(w.Body.String(), `"state":"cancelled"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(w.Body)
		}
		time.Sleep(time.Millisecond)
	}
	if w = request(h, "DELETE", "/v1/jobs/"+j.ID, "", "test"); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if w = request(h, "GET", "/v1/jobs/"+j.ID, "", "test"); w.Code != 404 {
		t.Fatal(w.Code)
	}
}
func TestServiceArtifact(t *testing.T) {
	s := newService(context.Background(), "test", func(context.Context, options) (result, error) {
		return result{Engine: "chromium", Format: "pdf", Artifact: "JVBERi10ZXN0"}, nil
	})
	defer s.close()
	h := s.handler()
	w := request(h, "POST", "/v1/jobs", `{"engine":"chromium","format":"pdf","timeoutMs":1000}`, "test")
	if w.Code != 202 {
		t.Fatal(w.Code)
	}
	var j jobView
	_ = json.Unmarshal(w.Body.Bytes(), &j)
	deadline := time.Now().Add(time.Second)
	for {
		w = request(h, "GET", "/v1/jobs/"+j.ID+"/artifact", "", "test")
		if w.Code == 200 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(w.Body)
		}
		time.Sleep(time.Millisecond)
	}
	if w.Body.String() != "%PDF-test" || w.Header().Get("Content-Type") != "application/pdf" {
		t.Fatal(w.Body)
	}
	w = request(h, "GET", "/v1/jobs/"+j.ID, "", "test")
	if strings.Contains(w.Body.String(), "JVBER") || !strings.Contains(w.Body.String(), "sha256") {
		t.Fatal(w.Body)
	}
}

func TestServiceRetention(t *testing.T) {
	s := newService(context.Background(), "test", func(context.Context, options) (result, error) { return result{}, nil })
	defer s.close()
	h := s.handler()
	now := time.Now()
	s.mu.Lock()
	for i := 0; i < jobLimit; i++ {
		id := string(rune('a' + i))
		finished := now
		s.jobs[id] = &job{view: jobView{ID: id, State: "succeeded", Finished: &finished}, cancel: func() {}}
	}
	s.mu.Unlock()
	body := `{"engine":"chromium","format":"json","timeoutMs":1000}`
	if w := request(h, "POST", "/v1/jobs", body, "test"); w.Code != 429 {
		t.Fatal(w.Code)
	}
	s.mu.Lock()
	old := now.Add(-jobTTL - time.Second)
	s.jobs["a"].view.Finished = &old
	s.mu.Unlock()
	if w := request(h, "GET", "/v1/jobs/a", "", "test"); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := request(h, "POST", "/v1/jobs", body, "test"); w.Code != 202 {
		t.Fatal(w.Code)
	}
}

// Test the admission gate independently from Linux systemd availability.
func TestIsolatedPolicy(t *testing.T) {
	s := newService(context.Background(), "test", func(ctx context.Context, o options) (result, error) {
		if !o.isolated {
			t.Error("isolated-only policy downgraded")
		}
		return result{}, errIsolationCleanup
	})
	s.policy = isolatedOnlyPolicy
	defer s.close()
	h := s.handler()
	for _, q := range []struct {
		body   string
		status int
	}{
		{`{"engine":"chromium","format":"json","timeoutMs":1000}`, 403},
		{`{"engine":"chromium","format":"json","timeoutMs":1000,"profile":"standard"}`, 403},
		{`{"engine":"firefox","format":"json","timeoutMs":1000,"profile":"isolated"}`, 400},
		{`{"engine":"chromium","format":"json","timeoutMs":1000,"profile":"unknown"}`, 400},
	} {
		if w := request(h, "POST", "/v1/jobs", q.body, "test"); w.Code != q.status {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	body := `{"engine":"chromium","format":"json","timeoutMs":1000,"profile":"isolated"}`
	w := request(h, "POST", "/v1/jobs", body, "test")
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	var j jobView
	if e := json.Unmarshal(w.Body.Bytes(), &j); e != nil {
		t.Fatal(e)
	}
	if j.Profile != "isolated" {
		t.Fatal(j.Profile)
	}
	deadline := time.Now().Add(time.Second)
	for {
		w = request(h, "GET", "/v1/jobs/"+j.ID, "", "test")
		if strings.Contains(w.Body.String(), "worker_cleanup_unconfirmed") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(w.Body)
		}
		time.Sleep(time.Millisecond)
	}
	if w = request(h, "POST", "/v1/jobs", body, "test"); w.Code != 503 {
		t.Fatal(w.Code)
	}
	if w = request(h, "GET", "/v1/overview", "", "test"); !strings.Contains(w.Body.String(), `"blocked":true`) {
		t.Fatal(w.Body)
	}
}
