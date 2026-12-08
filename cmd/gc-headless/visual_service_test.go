// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	local "github.com/GoreeCloud/headless/sdk/go/client"
)

func TestVisualJobComparison(t *testing.T) {
	s := newService(context.Background(), "test", nil)
	defer s.close()
	a, b := strings.Repeat("a", 32), strings.Repeat("b", 32)
	now := time.Now()
	for _, v := range []struct {
		id      string
		changed bool
	}{{a, false}, {b, true}} {
		raw := tinyPNG(t, 800, 600, v.changed)
		digest := sha256.Sum256(raw)
		s.jobs[v.id] = &job{view: jobView{ID: v.id, State: "succeeded", Engine: "chromium", Format: "png", Profile: isolatedProfile, Finished: &now, Result: &result{Bytes: len(raw), SHA256: hex.EncodeToString(digest[:]), BrowserVersion: "test"}}, artifact: raw, cancel: func() {}}
	}
	h := s.handler()
	body := `{"baselineId":"` + a + `","candidateId":"` + b + `","maxChangedBps":0}`
	if w := request(h, "POST", "/v1/visual/compare", body, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := request(h, "POST", "/v1/visual/compare", strings.Replace(body, `"maxChangedBps":0`, `"path":"/tmp/image.png"`, 1), "test"); w.Code != 400 {
		t.Fatal(w.Code)
	}
	w := request(h, "POST", "/v1/visual/compare", body, "test")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	var v local.VisualResult
	if e := json.Unmarshal(w.Body.Bytes(), &v); e != nil || v.Receipt.Status != "changed" || v.Receipt.ChangedPixels != 1 || !v.SameEngineVersion || !v.SameProfile || v.Mask == "" {
		t.Fatal(v, e)
	}
	s.visualMu.Lock()
	w = request(h, "POST", "/v1/visual/compare", body, "test")
	s.visualMu.Unlock()
	if w.Code != 429 {
		t.Fatal(w.Code)
	}
	s.jobs[b].view.Result.SHA256 = "invalid"
	if w = request(h, "POST", "/v1/visual/compare", body, "test"); w.Code != 409 {
		t.Fatal(w.Code)
	}
	delete(s.jobs, b)
	if w = request(h, "POST", "/v1/visual/compare", body, "test"); w.Code != 409 {
		t.Fatal(w.Code)
	}
}
