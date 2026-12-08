// SPDX-License-Identifier: Apache-2.0
package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestParse(t *testing.T) {
	for _, args := range [][]string{{}, {"fixture", "https://example.com"}, {"fixture", "--format", "pdf"}, {"fixture", "--format", "json", "--output", "x"}, {"fixture", "--no-sandbox"}, {"doctor", "extra"}} {
		if _, _, _, err := parse(args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	for _, args := range [][]string{{"doctor"}, {"engines", "list"}, {"fixture"}, {"fixture", "--format", "png", "--output", "x.png"}} {
		if _, _, _, err := parse(args); err != nil {
			t.Fatal(err)
		}
	}
}
func TestArtifactNoOverwrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.pdf")
	data := base64.StdEncoding.EncodeToString([]byte("%PDF-test"))
	if n, err := saveArtifact(p, "pdf", data); err != nil || n != 9 {
		t.Fatalf("%d %v", n, err)
	}
	if _, err := saveArtifact(p, "pdf", data); err == nil {
		t.Fatal("overwrote artifact")
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "%PDF-test" {
		t.Fatalf("%q %v", b, err)
	}
	if st, err := os.Stat(p); err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("unsafe permissions")
	}
	if _, err := saveArtifact(filepath.Join(t.TempDir(), "bad.png"), "png", data); err == nil {
		t.Fatal("accepted wrong signature")
	}
}
func TestOutputLimit(t *testing.T) {
	l := limited{max: 3}
	if _, err := l.Write([]byte("abcd")); err == nil {
		t.Fatal("accepted overflow")
	}
}
