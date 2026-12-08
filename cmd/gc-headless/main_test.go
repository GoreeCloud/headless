// SPDX-License-Identifier: Apache-2.0
package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	for _, args := range [][]string{{}, {"fixture", "https://example.com"}, {"fixture", "--format", "pdf"}, {"fixture", "--format", "json", "--output", "x"}, {"fixture", "--no-sandbox"}, {"doctor", "extra"}, {"fixture", "--engine", "servo"}, {"fixture", "--engine", "webkit", "--format", "pdf", "--output", "x"}, {"fixture", "--timeout", "0s"}, {"fixture", "--timeout", "46s"}} {
		if _, err := parse(args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	for _, args := range [][]string{{"doctor"}, {"engines", "list"}, {"matrix"}, {"fixture"}, {"fixture", "--engine", "firefox", "--format", "png", "--output", "x.png"}, {"fixture", "--engine", "webkit", "--timeout", "250ms"}} {
		if _, err := parse(args); err != nil {
			t.Fatal(err)
		}
	}
	o, err := parse([]string{"fixture"})
	if err != nil || o.engine != "chromium" || o.timeout != 45*time.Second {
		t.Fatalf("%+v %v", o, err)
	}
}
func TestArtifactNoOverwrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.pdf")
	data := base64.StdEncoding.EncodeToString([]byte("%PDF-test"))
	if n, d, err := saveArtifact(p, "pdf", data); err != nil || n != 9 || len(d) != 64 {
		t.Fatalf("%d %s %v", n, d, err)
	}
	if _, _, err := saveArtifact(p, "pdf", data); err == nil {
		t.Fatal("overwrote artifact")
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "%PDF-test" {
		t.Fatalf("%q %v", b, err)
	}
	if st, err := os.Stat(p); err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("unsafe permissions")
	}
	if _, _, err := saveArtifact(filepath.Join(t.TempDir(), "bad.png"), "png", data); err == nil {
		t.Fatal("accepted wrong signature")
	}
}
func TestOutputLimit(t *testing.T) {
	l := limited{max: 3}
	if _, err := l.Write([]byte("abcd")); err == nil {
		t.Fatal("accepted overflow")
	}
}
func TestCapabilities(t *testing.T) {
	for _, c := range capabilities {
		if c.Engine == "servo" {
			if supports(c.Engine, "json") {
				t.Fatal("research engine enabled")
			}
			continue
		}
		if !supports(c.Engine, "json") || !supports(c.Engine, "png") {
			t.Fatal(c.Engine)
		}
		if supports(c.Engine, "pdf") != (c.Engine == "chromium") {
			t.Fatal(c.Engine)
		}
	}
}
