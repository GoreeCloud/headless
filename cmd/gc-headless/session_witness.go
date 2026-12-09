// SPDX-License-Identifier: Apache-2.0
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func (s *sessionStore) witnessDir() string {
	return filepath.Join(filepath.Dir(s.dir), "gc-headless-revocation-witness")
}
func (s *sessionStore) checkWitnessDir(create bool) error {
	dir := s.witnessDir()
	if create {
		if e := os.Mkdir(dir, 0700); e != nil && !errors.Is(e, os.ErrExist) {
			return e
		}
	}
	st, e := os.Lstat(dir)
	if e != nil {
		return e
	}
	real, e := filepath.EvalSymlinks(dir)
	if e != nil || real != dir || !privateOwner(st, os.ModeDir|0700) {
		return errors.New("unsafe revocation witness directory")
	}
	if create {
		return syncDir(filepath.Dir(dir))
	}
	return nil
}
func ledgerHash(v revocationLedger) string { b, _ := json.Marshal(v); return libraryDigest(b) }
func ledgerPrefix(old, next revocationLedger) bool {
	if len(old.Records) > len(next.Records) {
		return false
	}
	for i, r := range old.Records {
		if r != next.Records[i] {
			return false
		}
	}
	return true
}
func (s *sessionStore) witness() (revocationLedger, bool, error) {
	var v revocationLedger
	if e := s.checkWitnessDir(false); e != nil {
		if errors.Is(e, os.ErrNotExist) {
			return v, false, nil
		}
		return v, false, e
	}
	f, e := os.Open(s.witnessDir())
	if e != nil {
		return v, false, e
	}
	defer f.Close()
	entries, e := f.ReadDir(revocationLimit + 1)
	if e != nil && e != io.EOF {
		return v, false, e
	}
	if len(entries) == 0 || len(entries) > revocationLimit {
		return v, false, errors.New("revocation witness empty or over capacity")
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for i, x := range entries {
		n := x.Name()
		if !strings.HasSuffix(n, ".json") {
			return v, false, errors.New("unknown witness entry")
		}
		current, e := readRevocationFile(filepath.Join(s.witnessDir(), n))
		if e != nil {
			return v, false, e
		}
		if current.Version != 2 || len(current.Records) == 0 || n != fmt.Sprintf("%03d.json", len(current.Records)) {
			return v, false, errors.New("invalid witness generation")
		}
		if i > 0 && (len(current.Records) != len(v.Records)+1 || !ledgerPrefix(v, current)) {
			return v, false, errors.New("revocation witness chain mismatch")
		}
		v = current
	}
	return v, true, nil
}
func (s *sessionStore) writeWitness(v revocationLedger) error {
	if e := s.checkWitnessDir(true); e != nil {
		return e
	}
	b, e := encodeRevocations(v)
	if e != nil {
		return e
	}
	path := filepath.Join(s.witnessDir(), fmt.Sprintf("%03d.json", len(v.Records)))
	if e = publishArtifact(path, b); e != nil {
		return e
	}
	if e = syncDir(s.witnessDir()); e != nil {
		return e
	}
	actual, ok, e := s.witness()
	if e != nil || !ok || ledgerHash(actual) != ledgerHash(v) {
		return errors.New("revocation witness readback failed")
	}
	return nil
}

// Read both copies before permitting execution. A legacy primary is supported until
// the first new revocation or explicit enrollment; v2 always requires a witness.
func (s *sessionStore) readRevocations() (revocationLedger, error) {
	primary, e := s.readPrimary()
	if e != nil {
		return primary, e
	}
	w, ok, e := s.witness()
	if e != nil {
		return primary, e
	}
	if !ok {
		if primary.Version == 2 {
			return primary, errors.New("revocation witness missing")
		}
		return primary, nil
	}
	if primary.Version != 2 || ledgerHash(primary) != ledgerHash(w) {
		return primary, errors.New("revocation ledger differs from witness; recovery required")
	}
	return primary, nil
}
func (s *sessionStore) writeRevocations(v revocationLedger) error {
	old, e := s.readRevocations()
	if e != nil {
		return e
	}
	if len(v.Records) != len(old.Records)+1 || !ledgerPrefix(old, v) {
		return errors.New("revocation history must append exactly one receipt")
	}
	v.Version = 2
	if e = s.writeWitness(v); e != nil {
		return e
	}
	if e = s.writePrimary(v); e != nil {
		return e
	}
	actual, e := s.readRevocations()
	if e != nil || ledgerHash(actual) != ledgerHash(v) {
		return errors.New("revocation commit unconfirmed")
	}
	return nil
}
func (s *sessionStore) witnessCommand(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: session witness status | enroll PRIMARY_SHA256 | recover WITNESS_SHA256")
	}
	enc := json.NewEncoder(out)
	p, pe := s.readPrimary()
	w, ok, we := s.witness()
	if we != nil {
		return we
	}
	if pe != nil {
		return pe
	} // corrupt primary is preserved; no blind overwrite.
	status := "legacy"
	if ok {
		status = "blocked"
		if p.Version == 2 && ledgerHash(p) == ledgerHash(w) {
			status = "consistent"
		}
	} else if p.Version == 2 {
		status = "missing_witness"
	}
	switch args[0] {
	case "status":
		if len(args) != 1 {
			return errors.New("status takes no arguments")
		}
		r := map[string]any{"status": status, "primarySha256": ledgerHash(p), "primaryCount": len(p.Records)}
		if ok {
			r["witnessSha256"] = ledgerHash(w)
			r["witnessCount"] = len(w.Records)
		}
		return enc.Encode(r)
	case "enroll":
		if len(args) != 2 || ok || p.Version != 1 || len(p.Records) == 0 || args[1] != ledgerHash(p) {
			return errors.New("enrollment requires exact nonempty legacy primary digest and absent witness")
		}
		p.Version = 2
		if e := s.writeWitness(p); e != nil {
			return e
		}
		if e := s.writePrimary(p); e != nil {
			return e
		}
	case "recover":
		if len(args) != 2 || !ok || args[1] != ledgerHash(w) || !ledgerPrefix(p, w) {
			return errors.New("recovery requires exact witness digest and missing or prefix primary")
		}
		if e := s.writePrimary(w); e != nil {
			return e
		}
	default:
		return errors.New("unsupported witness action")
	}
	actual, e := s.readRevocations()
	if e != nil {
		return e
	}
	return enc.Encode(map[string]any{"status": "consistent", "count": len(actual.Records), "sha256": ledgerHash(actual)})
}
