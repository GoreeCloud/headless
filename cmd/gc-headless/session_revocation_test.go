// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestSessionRevocation(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, e := openSessionStore()
	if e != nil {
		t.Fatal(e)
	}
	key := bytes.Repeat([]byte{7}, 32)
	v, e := sealSession("test", sessionProfile{Version: 1, Engine: "chromium", Theme: "dark", Locale: "en-US"}, key)
	if e != nil {
		t.Fatal(e)
	}
	r, e := s.revoke(v, key)
	if e != nil {
		t.Fatal(e)
	}
	duplicate, e := s.revoke(v, key)
	if e != nil || duplicate != r {
		t.Fatal("not idempotent", e)
	}
	s.close()
	s, e = openSessionStore()
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	if e = s.requireNotRevoked(v, key); e == nil {
		t.Fatal("revoked permitted")
	}
	raw, _ := json.MarshalIndent(v, "", "  ")
	var formatted sessionEnvelope
	if json.Unmarshal(raw, &formatted) != nil || sessionIdentity(formatted) != r.ID {
		t.Fatal("identity changed")
	}
	if _, e = s.revocation(v, bytes.Repeat([]byte{8}, 32)); e == nil {
		t.Fatal("wrong key accepted")
	}
	ledger, e := s.readRevocations()
	if e != nil {
		t.Fatal(e)
	}
	ledger.Records[0].At = ledger.Records[0].At.Add(time.Second)
	if e = s.writePrimary(ledger); e != nil {
		t.Fatal(e)
	}
	if _, e = s.revocation(v, key); e == nil {
		t.Fatal("modified receipt or witness mismatch accepted")
	}
	if e = os.WriteFile(s.ledgerPath(), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = s.requireNotRevoked(v, key); e == nil {
		t.Fatal("corruption accepted")
	}
}
