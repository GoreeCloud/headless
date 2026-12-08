// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLibraryPersistence(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	p, e := decodeWorkflow(strings.NewReader(goodWorkflow))
	if e != nil {
		t.Fatal(e)
	}
	r := libraryRecord{Version: 1, Kind: "workflow", Name: "saved-check", Created: time.Now().UTC(), Plan: &p}
	s, e := openLibrary()
	if e != nil {
		t.Fatal(e)
	}
	v, e := s.save(r)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.save(r); e == nil {
		t.Fatal("overwrite accepted")
	}
	if x, e := openLibrary(); e == nil {
		x.close()
		t.Fatal("concurrent lock accepted")
	}
	s.close()
	s, e = openLibrary()
	if e != nil {
		t.Fatal(e)
	}
	restored, d, e := s.read("workflow", r.Name)
	if e != nil || d != v.SHA256 || len(restored.Plan.Steps) != 2 {
		t.Fatal(d, e)
	}
	st, e := os.Stat(s.path("workflow", r.Name))
	if e != nil || st.Mode().Perm() != 0600 {
		t.Fatal(st, e)
	}
	s.close()
	var out bytes.Buffer
	if e = libraryRun(context.Background(), []string{"remove", "workflow", r.Name, strings.Repeat("0", 64)}, &out); e == nil {
		t.Fatal("wrong digest removal")
	}
	if e = libraryRun(context.Background(), []string{"remove", "workflow", r.Name, d}, &out); e != nil {
		t.Fatal(e)
	}
	out.Reset()
	if e = libraryRun(context.Background(), []string{"list"}, &out); e != nil || strings.TrimSpace(out.String()) != "[]" {
		t.Fatal(out.String(), e)
	}
}
func TestLibraryIntegrityAndCapacity(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, e := openLibrary()
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	p, e := decodeWorkflow(strings.NewReader(goodWorkflow))
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < libraryLimit; i++ {
		r := libraryRecord{Version: 1, Kind: "workflow", Name: fmt.Sprintf("check-%d", i), Created: time.Now().UTC(), Plan: &p}
		if _, e = s.save(r); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = s.save(libraryRecord{Version: 1, Kind: "workflow", Name: "overflow", Created: time.Now().UTC(), Plan: &p}); e == nil {
		t.Fatal("capacity exceeded")
	}
	path := s.path("workflow", "check-0")
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	var env libraryEnvelope
	if e = json.Unmarshal(raw, &env); e != nil {
		t.Fatal(e)
	}
	env.Payload[0] = ' '
	raw, e = json.Marshal(env)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.read("workflow", "check-0"); e == nil {
		t.Fatal("corruption accepted")
	}
	if _, e = s.list(); e == nil {
		t.Fatal("corrupt inventory accepted")
	}
	if _, _, e = s.read("workflow", "../../outside"); e == nil {
		t.Fatal("traversal accepted")
	}
	if e = os.Symlink(path, filepath.Join(s.dir, "workflow-link.json")); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.read("workflow", "link"); e == nil {
		t.Fatal("symlink accepted")
	}
}

func TestBaselineChangePolicy(t *testing.T) {
	a := &libraryBaseline{Engine: "chromium", Profile: "isolated", BrowserVersion: "test", Playwright: "1.65.2", Semantic: &semanticReceipt{Before: "ready", After: "verified"}, PNG: tinyPNG(t, 2, 2, false)}
	b := *a
	b.PNG = tinyPNG(t, 2, 2, true)
	_, semantic, status, e := compareLibraryBaseline(context.Background(), a, &b, 0)
	if e != nil || semantic || status != "changed" {
		t.Fatal(semantic, status, e)
	}
	_, semantic, status, e = compareLibraryBaseline(context.Background(), a, &b, 2500)
	if e != nil || semantic || status != "passed" {
		t.Fatal(semantic, status, e)
	}
	b.Semantic = &semanticReceipt{Before: "ready", After: "different"}
	_, semantic, status, e = compareLibraryBaseline(context.Background(), a, &b, 10000)
	if e != nil || !semantic || status != "changed" {
		t.Fatal(semantic, status, e)
	}
	b.BrowserVersion = "different"
	if _, _, _, e = compareLibraryBaseline(context.Background(), a, &b, 10000); e == nil {
		t.Fatal("version mismatch accepted")
	}
}
