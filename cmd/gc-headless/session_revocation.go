// SPDX-License-Identifier: Apache-2.0
package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const revocationLimit = 128
const revocationMax = 128 << 10

type revocationReceipt struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	At   time.Time `json:"at"`
	MAC  string    `json:"mac"`
}
type revocationLedger struct {
	Version int                 `json:"version"`
	Records []revocationReceipt `json:"records"`
}

// Canonical identity is independent of JSON whitespace and key ordering.
func sessionIdentity(v sessionEnvelope) string {
	raw, _ := json.Marshal([][]byte{sessionAAD(v), v.Ciphertext})
	return libraryDigest(raw)
}
func revocationMAC(r revocationReceipt, key []byte) string {
	raw, _ := json.Marshal([]string{"gc-headless-revocation-v1", r.ID, r.Name, r.At.UTC().Format(time.RFC3339Nano)})
	m := hmac.New(sha256.New, key)
	_, _ = m.Write(raw)
	return hex.EncodeToString(m.Sum(nil))
}
func validHexDigest(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && hex.EncodeToString(b) == s
}
func (s *sessionStore) ledgerPath() string { return filepath.Join(s.dir, "revocations.json") }
func readRevocationFile(path string) (revocationLedger, error) {
	v := revocationLedger{Version: 1, Records: []revocationReceipt{}}
	f, e := privateFile(path, syscall.O_RDONLY)

	if e != nil {
		return v, e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, revocationMax+1))
	if e != nil || len(raw) > revocationMax {
		return v, errors.New("revocation ledger too large")
	}
	var env libraryEnvelope
	if strictLibraryJSON(raw, &env) != nil || libraryDigest(env.Payload) != env.Digest || strictLibraryJSON(env.Payload, &v) != nil || (v.Version != 1 && v.Version != 2) || len(v.Records) > revocationLimit {
		return v, errors.New("revocation ledger integrity failed")
	}
	seen := map[string]bool{}
	for _, r := range v.Records {
		if !validHexDigest(r.ID) || !validHexDigest(r.MAC) || !stepID.MatchString(r.Name) || r.At.IsZero() || seen[r.ID] {
			return v, errors.New("invalid revocation receipt")
		}
		seen[r.ID] = true
	}
	return v, nil
}
func (s *sessionStore) readPrimary() (revocationLedger, error) {
	v, e := readRevocationFile(s.ledgerPath())
	if errors.Is(e, os.ErrNotExist) {
		return revocationLedger{Version: 1, Records: []revocationReceipt{}}, nil
	}
	return v, e
}
func encodeRevocations(v revocationLedger) ([]byte, error) {
	raw, e := json.Marshal(v)
	if e != nil {
		return nil, e
	}
	b, e := json.Marshal(libraryEnvelope{Digest: libraryDigest(raw), Payload: raw})
	if e != nil || len(b) > revocationMax {
		return nil, errors.New("revocation ledger limit exceeded")
	}
	return b, nil
}
func (s *sessionStore) writePrimary(v revocationLedger) error {
	b, e := encodeRevocations(v)
	if e != nil {
		return e
	}
	if _, e = s.readPrimary(); e != nil {
		return e
	}
	f, e := os.CreateTemp(s.dir, ".revocation-")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	n, e := f.Write(b)
	if e == nil && n != len(b) {
		e = io.ErrShortWrite
	}
	if e == nil {
		e = f.Sync()
	}
	e = errors.Join(e, f.Close())
	if e != nil {
		return e
	}
	if e = os.Rename(tmp, s.ledgerPath()); e != nil {
		return e
	}
	if e = syncDir(s.dir); e != nil {
		return e
	}
	check, e := s.readPrimary()
	if e != nil {
		return e
	}
	actual, e := json.Marshal(check)
	if e != nil || libraryDigest(actual) != ledgerHash(v) {
		return errors.New("revocation readback failed")
	}
	return nil
}
func (s *sessionStore) revocation(v sessionEnvelope, key []byte) (*revocationReceipt, error) {
	ledger, e := s.readRevocations()
	if e != nil {
		return nil, e
	}
	id := sessionIdentity(v)
	for _, r := range ledger.Records {
		if r.ID == id {
			if key != nil && !hmac.Equal([]byte(r.MAC), []byte(revocationMAC(r, key))) {
				return nil, errors.New("revocation authentication failed")
			}
			return &r, nil
		}
	}
	return nil, nil
}
func (s *sessionStore) requireNotRevoked(v sessionEnvelope, key []byte) error {
	r, e := s.revocation(v, key)
	if e != nil {
		return e
	}
	if r != nil {
		return errors.New("session locally revoked")
	}
	return nil
}
func (s *sessionStore) revoke(v sessionEnvelope, key []byte) (revocationReceipt, error) {
	var r revocationReceipt
	existing, e := s.revocation(v, key)
	if e != nil {
		return r, e
	}
	if existing != nil {
		return *existing, nil
	}
	ledger, e := s.readRevocations()
	if e != nil {
		return r, e
	}
	if len(ledger.Records) >= revocationLimit {
		return r, errors.New("revocation ledger full; no automatic pruning")
	}
	r = revocationReceipt{ID: sessionIdentity(v), Name: v.Name, At: time.Now().UTC()}
	r.MAC = revocationMAC(r, key)
	ledger.Records = append(ledger.Records, r)
	if e = s.writeRevocations(ledger); e != nil {
		return r, e
	}
	return r, nil
}
