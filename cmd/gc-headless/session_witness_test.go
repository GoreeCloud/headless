// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWitnessRecovery(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, e := openSessionStore()
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	key := bytes.Repeat([]byte{7}, 32)
	p := sessionProfile{Version: 1, Engine: "chromium", Theme: "dark", Locale: "en-US"}
	a, e := sealSession("alpha", p, key)
	if e != nil {
		t.Fatal(e)
	}
	b, e := sealSession("beta", p, key)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.revoke(a, key); e != nil {
		t.Fatal(e)
	}
	old, e := os.ReadFile(s.ledgerPath())
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.revoke(b, key); e != nil {
		t.Fatal(e)
	}
	latest, e := os.ReadFile(s.ledgerPath())
	if e != nil {
		t.Fatal(e)
	}
	w, ok, e := s.witness()
	if e != nil || !ok || len(w.Records) != 2 {
		t.Fatal(w, ok, e)
	}
	var out bytes.Buffer
	if e = os.WriteFile(s.ledgerPath(), old, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.readRevocations(); e == nil {
		t.Fatal("stale primary accepted")
	}
	if e = s.witnessCommand([]string{"recover", "bad"}, &out); e == nil {
		t.Fatal("wrong recovery digest accepted")
	}
	if e = s.witnessCommand([]string{"recover", ledgerHash(w)}, &out); e != nil {
		t.Fatal(e)
	}
	if v, e := os.ReadFile(s.ledgerPath()); e != nil || !bytes.Equal(v, latest) {
		t.Fatal("recovery mismatch")
	}
	if e = os.Remove(s.ledgerPath()); e != nil {
		t.Fatal(e)
	}
	if _, e = s.readRevocations(); e == nil {
		t.Fatal("missing primary accepted")
	}
	if e = s.witnessCommand([]string{"recover", ledgerHash(w)}, &out); e != nil {
		t.Fatal(e)
	}
	if e = s.requireNotRevoked(b, key); e == nil {
		t.Fatal("restored revoked record allowed")
	}
	last := filepath.Join(s.witnessDir(), "002.json")
	raw, e := os.ReadFile(last)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(last); e != nil {
		t.Fatal(e)
	}
	if _, e = s.readRevocations(); e == nil {
		t.Fatal("stale witness accepted")
	}
	first, ok, e := s.witness()
	if e != nil || !ok {
		t.Fatal(e)
	}
	if e = s.witnessCommand([]string{"recover", ledgerHash(first)}, &out); e == nil {
		t.Fatal("witness downgrade allowed")
	}
	if e = publishArtifact(last, raw); e != nil {
		t.Fatal(e)
	}
	if _, e = s.readRevocations(); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(s.witnessDir(), s.witnessDir()+"-saved"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.readRevocations(); e == nil {
		t.Fatal("missing witness accepted")
	}
	if e = os.Rename(s.witnessDir()+"-saved", s.witnessDir()); e != nil {
		t.Fatal(e)
	}
	if _, e = s.readRevocations(); e != nil {
		t.Fatal(e)
	}
}
func TestWitnessLegacyEnrollment(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, e := openSessionStore()
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	key := bytes.Repeat([]byte{7}, 32)
	p := sessionProfile{Version: 1, Engine: "chromium", Theme: "dark", Locale: "en-US"}
	a, e := sealSession("alpha", p, key)
	if e != nil {
		t.Fatal(e)
	}
	r := revocationReceipt{ID: sessionIdentity(a), Name: a.Name, At: a.Created}
	r.MAC = revocationMAC(r, key)
	v := revocationLedger{Version: 1, Records: []revocationReceipt{r}}
	if e = s.writePrimary(v); e != nil {
		t.Fatal(e)
	}
	var out bytes.Buffer
	if e = s.witnessCommand([]string{"enroll", ledgerHash(v)}, &out); e != nil {
		t.Fatal(e)
	}
	var result map[string]any
	if json.Unmarshal(out.Bytes(), &result) != nil || result["status"] != "consistent" {
		t.Fatal(out.String())
	}
	if e = s.requireNotRevoked(a, key); e == nil {
		t.Fatal("legacy revocation lost")
	}
}

func TestWitnessFullLedger(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, e := openSessionStore()
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	key := bytes.Repeat([]byte{7}, 32)
	p := sessionProfile{Version: 1, Engine: "chromium", Theme: "dark", Locale: "en-US"}
	ledger := revocationLedger{Version: 1, Records: []revocationReceipt{}}
	for i := 0; i < revocationLimit; i++ {
		r := revocationReceipt{ID: fmt.Sprintf("%064x", i+1), Name: "test", At: time.Now().UTC()}
		r.MAC = revocationMAC(r, key)
		ledger.Records = append(ledger.Records, r)
	}
	if e = s.writePrimary(ledger); e != nil {
		t.Fatal(e)
	}
	var out bytes.Buffer
	if e = s.witnessCommand([]string{"enroll", ledgerHash(ledger)}, &out); e != nil {
		t.Fatal(e)
	}
	before, ok, e := s.witness()
	if e != nil || !ok {
		t.Fatal(e)
	}
	next, e := sealSession("next", p, key)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.revoke(next, key); e == nil {
		t.Fatal("full ledger allowed append")
	}
	after, e := s.readRevocations()
	if e != nil || ledgerHash(before) != ledgerHash(after) {
		t.Fatal("capacity failure changed history", e)
	}
}
