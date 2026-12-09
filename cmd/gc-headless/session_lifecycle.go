// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"time"
)

type fixtureStateReceipt struct {
	Before bool `json:"before"`
	After  bool `json:"after"`
}

func validFixtureStateReceipt(mode string, r *fixtureStateReceipt) bool {
	switch mode {
	case "":
		return r == nil
	case "capture":
		return r != nil && !r.Before && r.After
	case "restore":
		return r != nil && r.Before && r.After
	default:
		return false
	}
}
func (s *sessionStore) saveDerived(name string, p sessionProfile, key []byte, expires *time.Time) (sessionMeta, error) {
	var m sessionMeta
	rows, e := s.list()
	if e != nil {
		return m, e
	}
	if len(rows) >= vaultLimit {
		return m, errors.New("session vault full")
	}
	for _, r := range rows {
		if r.Name == name {
			return m, errors.New("destination already exists")
		}
	}
	v, e := sealSessionExpiring(name, p, key, expires)
	if e != nil {
		return m, e
	}
	raw, e := json.Marshal(v)
	if e != nil {
		return m, e
	}
	if e = publishArtifact(s.path(name), raw); e != nil {
		return m, e
	}
	if e = syncDir(s.dir); e != nil {
		return m, e
	}
	actual, d, e := s.read(name)
	if e != nil {
		return m, e
	}
	check, e := unsealSession(actual, key)
	if e != nil || check != p || d != libraryDigest(raw) {
		return m, errors.New("derived record readback failed")
	}
	return sessionMeta{ExpiresAt: v.ExpiresAt, Name: name, Created: v.Created, SHA256: d}, nil
}
func sessionDerive(ctx context.Context, action string, args []string, out io.Writer) error {
	if (action == "rotate" && len(args) != 5) || (action == "checkpoint" && len(args) != 4) || !stepID.MatchString(args[0]) || !stepID.MatchString(args[2]) || args[0] == args[2] {
		return errors.New("usage: session rotate SOURCE SHA256 DEST OLD_KEY NEW_KEY | session checkpoint SOURCE SHA256 DEST KEY_FILE")
	}
	s, e := openSessionStore()
	if e != nil {
		return e
	}
	defer s.close()
	if e = s.evidencePreflight(); e != nil {
		return e
	}
	v, d, e := s.read(args[0])
	if e != nil {
		return e
	}
	if d != args[1] {
		return errors.New("source digest mismatch")
	}
	rows, e := s.list()
	if e != nil {
		return e
	}
	if len(rows) >= vaultLimit {
		return errors.New("session vault full")
	}
	for _, r := range rows {
		if r.Name == args[2] {
			return errors.New("destination already exists")
		}
	}
	key, e := readSessionKey(args[3])
	if e != nil {
		return e
	}
	defer clear(key)
	p, e := unsealSession(v, key)
	if e != nil {
		return e
	}
	if e = s.requireNotRevoked(v, key); e != nil {
		return e
	}
	budget, e := sessionExecutionBudget(v, time.Now())
	if e != nil {
		return e
	}
	destinationKey := key
	if action == "rotate" {
		destinationKey, e = readSessionKey(args[4])
		if e != nil {
			return e
		}
		defer clear(destinationKey)
		if subtle.ConstantTimeCompare(key, destinationKey) == 1 {
			return errors.New("rotation requires a different key")
		}
	} else {
		if p.Version != 1 {
			return errors.New("checkpoint requires an original preference-only record")
		}
		r, e := worker(ctx, options{mode: "fixture", engine: "chromium", format: "json", isolated: true, timeout: budget, preferences: &p, stateMode: "capture"})
		if e != nil {
			return errors.New("checkpoint failed: " + safeSessionFailure(e))
		}
		if !validFixtureStateReceipt("capture", r.FixtureState) {
			return errors.New("checkpoint not verified")
		}
		p.Version = 2
		p.FixtureState = "verified"
	}
	if _, e = sessionExecutionBudget(v, time.Now()); e != nil {
		return e
	}
	m, e := s.saveDerived(args[2], p, destinationKey, v.ExpiresAt)
	if e != nil {
		return e
	}
	derived, _, e := s.read(m.Name)
	if e != nil {
		return errors.New("derived record created; evidence readback failed")
	}
	if e = s.evidence(derived, action, d, destinationKey); e != nil {
		return errors.New("derived record created; lifecycle evidence unavailable")
	}
	// The original remains intact; never retire the old key or record automatically.
	return json.NewEncoder(out).Encode(struct {
		SourceSHA256 string      `json:"sourceSha256"`
		Record       sessionMeta `json:"record"`
		Status       string      `json:"status"`
	}{d, m, "created"})
}
