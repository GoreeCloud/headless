// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMonitorEpisodeAndRetention(t *testing.T) {
	v := monitorState{Version: 1, Baseline: "reference", BaselineSHA256: strings.Repeat("a", 64), IntervalSeconds: 60, NextDue: time.Now(), History: []monitorCheck{}}
	now := time.Now()
	receipt := &visualReceipt{Version: 1, Status: "changed"}
	for i, st := range []string{"changed", "changed", "failed", "changed", "passed", "changed"} {
		v.start(now.Add(time.Duration(i) * time.Minute))
		r := receipt
		if st == "failed" {
			r = nil
		}
		if e := v.finish(st, r, false); e != nil {
			t.Fatal(e)
		}
	}
	if v.History[0].Event != "changed" || v.History[1].Event != "" || v.History[2].Event != "" || v.History[3].Event != "" || v.History[4].Event != "recovered" || v.History[5].Event != "changed" {
		t.Fatal(v.History)
	}
	for i := 0; i < 40; i++ {
		v.start(now.Add(time.Duration(i+6) * time.Minute))
		if e := v.finish("changed", receipt, false); e != nil {
			t.Fatal(e)
		}
	}
	if len(v.History) != 32 || !v.Episode || v.History[31].Event != "" {
		t.Fatal(v)
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, e := openMonitor()
	if e != nil {
		t.Fatal(e)
	}
	if e = s.write(v, true); e != nil {
		t.Fatal(e)
	}
	if e = s.write(v, true); e == nil {
		t.Fatal("overwrite accepted")
	}
	if x, e := openMonitor(); e == nil {
		x.close()
		t.Fatal("lock accepted")
	}
	s.close()
	s, e = openMonitor()
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	w, e := s.read()
	if e != nil || len(w.History) != 32 || !w.Episode {
		t.Fatal(w, e)
	}
	w.start(now.Add(time.Hour))
	if e = s.write(w, false); e != nil {
		t.Fatal(e)
	}
	w, e = s.read()
	if e != nil || w.History[31].Status != "started" {
		t.Fatal(w, e)
	}
	if e = os.WriteFile(s.path(), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.read(); e == nil {
		t.Fatal("corruption accepted")
	}
}

func TestMonitorEventPrivacy(t *testing.T) {
	v := monitorState{Baseline: "private-reference", BaselineSHA256: strings.Repeat("a", 64), History: []monitorCheck{{Event: "changed", EventID: strings.Repeat("b", 32)}, {Event: "recovered", EventID: strings.Repeat("c", 32)}}}
	a := monitorEvents(v, "test")
	b := monitorEvents(v, "test")
	if len(a) != 2 || a[0] != b[0] || a[0].ID != "headless-"+strings.Repeat("b", 32) || a[0].Message.Topic != "test" || a[0].Message.Source != "headless" || a[1].Message.Priority != 2 {
		t.Fatal(a, b)
	}
	raw, _ := json.Marshal(a)
	if strings.Contains(string(raw), v.Baseline) || strings.Contains(string(raw), v.BaselineSHA256) {
		t.Fatal("private metadata leaked")
	}
}

func TestNotifyPublisherContract(t *testing.T) {
	v := monitorState{History: []monitorCheck{{Event: "changed", EventID: strings.Repeat("b", 32)}}}
	event := monitorEvents(v, "test")[0]
	token := strings.Repeat("a", 64)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.URL.Path != "/api/v1/notifications" || r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("Idempotency-Key") != event.ID {
			t.Error("request contract mismatch")
		}
		var m notifyMessage
		if json.NewDecoder(r.Body).Decode(&m) != nil || m != event.Message {
			t.Error("payload mismatch")
		}
		if calls == 1 {
			w.WriteHeader(201)
		}
		_ = json.NewEncoder(w).Encode(struct {
			notifyMessage
			Cursor    int64  `json:"cursor"`
			CreatedAt string `json:"created_at"`
		}{m, 1, "2026-12-08T00:00:00Z"})
	}))
	defer srv.Close()
	for i := 0; i < 2; i++ {
		c, e := publishMonitorEvent(context.Background(), srv.URL+"/api/v1/notifications", token, event)
		if e != nil || c != 1 {
			t.Fatal(c, e)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	denied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }))
	defer denied.Close()
	if _, e := publishMonitorEvent(context.Background(), denied.URL, token, event); e == nil {
		t.Fatal("denial accepted")
	}
	redirects := 0
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirects++
		http.Redirect(w, r, srv.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	if _, e := publishMonitorEvent(context.Background(), redirect.URL, token, event); e == nil || redirects != 1 || calls != 2 {
		t.Fatal("redirect followed")
	}
}
