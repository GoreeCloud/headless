// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionAuthentication(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	p := sessionProfile{Version: 1, Engine: "chromium", Theme: "dark", Locale: "en-US"}
	a, e := sealSession("test", p, key)
	if e != nil {
		t.Fatal(e)
	}
	b, e := sealSession("test", p, key)
	if e != nil || bytes.Equal(a.Ciphertext, b.Ciphertext) {
		t.Fatal("nonce reuse or encryption failure")
	}
	actual, e := unsealSession(a, key)
	if e != nil || actual != p {
		t.Fatal(e)
	}
	if _, e = unsealSession(a, bytes.Repeat([]byte{8}, 32)); e == nil {
		t.Fatal("wrong key accepted")
	}
	for _, mutate := range []func(*sessionEnvelope){func(v *sessionEnvelope) { v.Name = "other" }, func(v *sessionEnvelope) { v.Created = v.Created.Add(time.Second) }, func(v *sessionEnvelope) { v.Ciphertext[30] ^= 1 }} {
		v := a
		v.Ciphertext = append([]byte{}, a.Ciphertext...)
		mutate(&v)
		if _, e = unsealSession(v, key); e == nil {
			t.Fatal("tampered record accepted")
		}
	}
}
func TestSessionLifecycle(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	keyDir := filepath.Join(dir, "private-keys")
	if e := os.Mkdir(keyDir, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.Chmod(keyDir, 0700); e != nil {
		t.Fatal(e)
	}
	key := filepath.Join(keyDir, "key")
	var out bytes.Buffer
	run := func(args ...string) error { out.Reset(); return sessionRun(args, &out) }
	if e := run("keygen", key); e != nil {
		t.Fatal(e)
	}
	if e := run("keygen", key); e == nil {
		t.Fatal("key overwritten")
	}
	if e := run("save", "test", "dark", "en-US", key); e != nil {
		t.Fatal(e)
	}
	var m sessionMeta
	if e := json.Unmarshal(out.Bytes(), &m); e != nil {
		t.Fatal(e)
	}
	if e := run("save", "test", "light", "en-US", key); e == nil {
		t.Fatal("record overwritten")
	}
	if e := run("verify", "test", key); e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(out.Bytes(), []byte("dark")) {
		t.Fatal("preferences disclosed")
	}
	if e := run("remove", "test", "wrong", key); e == nil {
		t.Fatal("wrong digest removal")
	}
	if e := os.Chmod(key, 0644); e != nil {
		t.Fatal(e)
	}
	if e := run("verify", "test", key); e == nil {
		t.Fatal("public key accepted")
	}
	if e := os.Chmod(key, 0600); e != nil {
		t.Fatal(e)
	}
	if e := run("remove", "test", m.SHA256, key); e != nil {
		t.Fatal(e)
	}
	if e := run("list"); e != nil || out.String() != "[]\n" {
		t.Fatal(out.String(), e)
	}
}

func TestPreferenceReceipt(t *testing.T) {
	p := &sessionProfile{Version: 1, Engine: "chromium", Theme: "dark", Locale: "en-GB"}
	good := &preferenceReceipt{"dark", "en-GB", true}
	if !validPreferenceReceipt(p, good) || validPreferenceReceipt(nil, good) || validPreferenceReceipt(p, nil) {
		t.Fatal("receipt presence")
	}
	bad := *good
	bad.Dark = false
	if validPreferenceReceipt(p, &bad) {
		t.Fatal("wrong color scheme")
	}
	bad = *good
	bad.Locale = "en-US"
	if validPreferenceReceipt(p, &bad) {
		t.Fatal("wrong locale")
	}
}

func TestFixtureStateReceipt(t *testing.T) {
	if !validFixtureStateReceipt("", nil) || !validFixtureStateReceipt("capture", &fixtureStateReceipt{false, true}) || !validFixtureStateReceipt("restore", &fixtureStateReceipt{true, true}) {
		t.Fatal("valid receipt refused")
	}
	if validFixtureStateReceipt("", &fixtureStateReceipt{true, true}) || validFixtureStateReceipt("capture", &fixtureStateReceipt{true, true}) || validFixtureStateReceipt("restore", &fixtureStateReceipt{false, true}) || validFixtureStateReceipt("restore", nil) {
		t.Fatal("invalid receipt accepted")
	}
	p := sessionProfile{Version: 2, Engine: "chromium", Theme: "dark", Locale: "en-GB", FixtureState: "verified"}
	if !validSessionProfile(p) {
		t.Fatal("checkpoint refused")
	}
	p.FixtureState = "arbitrary"
	if validSessionProfile(p) {
		t.Fatal("arbitrary state accepted")
	}
	p.FixtureState = "verified"
	p.Version = 1
	if validSessionProfile(p) {
		t.Fatal("v1 state accepted")
	}
}

func TestSessionExpiration(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	p := sessionProfile{Version: 1, Engine: "chromium", Theme: "dark", Locale: "en-US"}
	expiry := time.Now().UTC().Add(time.Minute)
	v, e := sealSessionExpiring("test", p, key, &expiry)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = unsealSession(v, key); e != nil {
		t.Fatal(e)
	}
	if d, e := sessionExecutionBudget(v, expiry.Add(-time.Second)); e != nil || d != time.Second {
		t.Fatal(d, e)
	}
	if _, e = sessionExecutionBudget(v, expiry); e == nil {
		t.Fatal("expired execution accepted")
	}
	for _, mutate := range []func(*sessionEnvelope){func(x *sessionEnvelope) { x.ExpiresAt = nil }, func(x *sessionEnvelope) { x.ExpiresAt = nil; x.Format = vaultFormat }, func(x *sessionEnvelope) { n := expiry.Add(time.Hour); x.ExpiresAt = &n }} {
		changed := v
		mutate(&changed)
		if _, e = unsealSession(changed, key); e == nil {
			t.Fatal("expiration tampering accepted")
		}
	}
	if _, e = unsealSession(v, key); e != nil {
		t.Fatal("recovery refused")
	}
}
