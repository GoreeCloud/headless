// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestLifecycleCapacity(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, e := openSessionStore()
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	if e = s.evidencePreflight(); e != nil {
		t.Fatal(e)
	}
	if _, e = s.evidenceFiles(true); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < lifecycleLimit; i++ {
		if e = os.WriteFile(filepath.Join(s.evidenceDir(), fmt.Sprintf("fixture-%d", i)), []byte("synthetic"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if e = s.evidencePreflight(); e == nil {
		t.Fatal("full evidence store accepted")
	}
	key := bytes.Repeat([]byte{7}, 32)
	v, e := sealSession("test", sessionProfile{Version: 1, Engine: "chromium", Theme: "dark", Locale: "en-US"}, key)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.evidence(v, "save", "", key); e == nil {
		t.Fatal("capacity exceeded")
	}
	// Security-critical revocation remains possible even when evidence is full.
	if _, e = s.revoke(v, key); e != nil {
		t.Fatal(e)
	}
	if e = s.requireNotRevoked(v, key); e == nil {
		t.Fatal("revocation lost")
	}
}
