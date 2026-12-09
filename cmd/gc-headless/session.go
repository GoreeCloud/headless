// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const vaultLimit = 16
const vaultMax = 1 << 20
const vaultFormat = "gc-headless-session-v1"
const expiringVaultFormat = "gc-headless-session-v2"

type sessionEnvelope struct {
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
	Format     string     `json:"format"`
	Name       string     `json:"name"`
	Created    time.Time  `json:"created"`
	Ciphertext []byte     `json:"ciphertext"`
}

// The first version stores only fixture preferences, not browser cookies or credentials.
type sessionProfile struct {
	FixtureState string `json:"fixtureState,omitempty"`
	Version      int    `json:"version"`
	Engine       string `json:"engine"`
	Theme        string `json:"theme"`
	Locale       string `json:"locale"`
}
type sessionMeta struct {
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	Name      string     `json:"name"`
	Created   time.Time  `json:"created"`
	SHA256    string     `json:"sha256"`
}
type sessionStore struct {
	dir  string
	lock *os.File
}

func openSessionStore() (*sessionStore, error) {
	p, e := recoveryDir()
	if e != nil {
		return nil, e
	}
	dir := filepath.Join(filepath.Dir(p), "gc-headless-session-vault")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	real, e := filepath.EvalSymlinks(dir)
	if e != nil || real != dir {
		return nil, errors.New("unsafe session vault path")
	}
	st, e := os.Lstat(dir)
	if e != nil || !privateOwner(st, os.ModeDir|0700) {
		return nil, errors.New("unsafe session vault permissions")
	}
	for d := dir; ; d = filepath.Dir(d) {
		if e = syncDir(d); e != nil {
			return nil, e
		}
		if d == "/" {
			break
		}
	}
	f, e := privateFile(filepath.Join(dir, "lock"), syscall.O_RDWR|syscall.O_CREAT)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, errors.New("session vault busy")
	}
	return &sessionStore{dir, f}, nil
}
func (s *sessionStore) close()                  { _ = s.lock.Close() }
func (s *sessionStore) path(name string) string { return filepath.Join(s.dir, "session-"+name+".json") }
func readSessionKey(path string) ([]byte, error) {
	f, e := privateFile(path, syscall.O_RDONLY)
	if e != nil {
		return nil, errors.New("unsafe session key file")
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 33))
	if e != nil || len(b) != 32 {
		clear(b)
		return nil, errors.New("session key must contain exactly 32 random bytes")
	}
	return b, nil
}
func sessionAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("invalid session key")
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCMWithRandomNonce(block)
}
func sessionAAD(v sessionEnvelope) []byte {
	// The authenticated context binds format, name and creation time, not just ciphertext.
	fields := []string{v.Format, v.Name, v.Created.UTC().Format(time.RFC3339Nano)}
	if v.ExpiresAt != nil {
		fields = append(fields, v.ExpiresAt.UTC().Format(time.RFC3339Nano))
	}
	b, _ := json.Marshal(fields)
	return b
}
func validSessionProfile(v sessionProfile) bool {
	return ((v.Version == 1 && v.FixtureState == "") || (v.Version == 2 && v.FixtureState == "verified")) && v.Engine == "chromium" && (v.Theme == "light" || v.Theme == "dark" || v.Theme == "system") && (v.Locale == "en-US" || v.Locale == "en-GB")
}
func sealSession(name string, p sessionProfile, key []byte) (sessionEnvelope, error) {
	return sealSessionExpiring(name, p, key, nil)
}
func sealSessionExpiring(name string, p sessionProfile, key []byte, expires *time.Time) (sessionEnvelope, error) {
	v := sessionEnvelope{Format: vaultFormat, Name: name, Created: time.Now().UTC(), ExpiresAt: expires}
	if expires != nil {
		v.Format = expiringVaultFormat
	}
	if !validSessionEnvelopePolicy(v) {
		return v, errors.New("invalid session expiration")
	}
	if !stepID.MatchString(name) || !validSessionProfile(p) {
		return v, errors.New("invalid session preferences")
	}
	a, e := sessionAEAD(key)
	if e != nil {
		return v, e
	}
	raw, e := json.Marshal(p)
	if e != nil {
		return v, e
	}
	defer clear(raw)
	v.Ciphertext = a.Seal(nil, nil, raw, sessionAAD(v))
	return v, nil
}
func validSessionEnvelopePolicy(v sessionEnvelope) bool {
	if v.Format == vaultFormat {
		return v.ExpiresAt == nil
	}
	return v.Format == expiringVaultFormat && v.ExpiresAt != nil && v.ExpiresAt.After(v.Created) && v.ExpiresAt.Sub(v.Created) <= 365*24*time.Hour
}
func sessionExecutionBudget(v sessionEnvelope, now time.Time) (time.Duration, error) {
	if v.ExpiresAt == nil {
		return maxTimeout, nil
	}
	remaining := v.ExpiresAt.Sub(now)
	if remaining < 250*time.Millisecond {
		return 0, errors.New("session expired or insufficient remaining lifetime")
	}
	if remaining > maxTimeout {
		remaining = maxTimeout
	}
	return remaining, nil
}
func unsealSession(v sessionEnvelope, key []byte) (sessionProfile, error) {
	var p sessionProfile
	if !validSessionEnvelopePolicy(v) || !stepID.MatchString(v.Name) || v.Created.IsZero() || len(v.Ciphertext) < 28 || len(v.Ciphertext) > vaultMax {
		return p, errors.New("invalid encrypted session record")
	}
	a, e := sessionAEAD(key)
	if e != nil {
		return p, e
	}
	raw, e := a.Open(nil, nil, v.Ciphertext, sessionAAD(v))
	if e != nil {
		return p, errors.New("session authentication failed")
	}
	defer clear(raw)
	if strictLibraryJSON(raw, &p) != nil || !validSessionProfile(p) {
		return sessionProfile{}, errors.New("invalid decrypted session preferences")
	}
	return p, nil
}
func readSessionEnvelope(path, name string) (sessionEnvelope, string, error) {
	var v sessionEnvelope
	if !stepID.MatchString(name) {
		return v, "", errors.New("invalid session name")
	}
	f, e := privateFile(path, syscall.O_RDONLY)
	if e != nil {
		return v, "", e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, vaultMax+1))
	if e != nil || len(raw) > vaultMax || strictLibraryJSON(raw, &v) != nil || !validSessionEnvelopePolicy(v) || v.Name != name || v.Created.IsZero() || len(v.Ciphertext) < 28 || len(v.Ciphertext) > vaultMax {
		return v, "", errors.New("invalid encrypted session record")
	}
	return v, libraryDigest(raw), nil
}
func (s *sessionStore) read(name string) (sessionEnvelope, string, error) {
	if !stepID.MatchString(name) {
		return sessionEnvelope{}, "", errors.New("invalid session name")
	}
	return readSessionEnvelope(s.path(name), name)
}
func privateSessionDestination(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("absolute clean destination required")
	}
	dir := filepath.Dir(path)
	real, e := filepath.EvalSymlinks(dir)
	if e != nil || real != dir {
		return errors.New("unsafe destination directory")
	}
	st, e := os.Lstat(dir)
	if e != nil || !privateOwner(st, os.ModeDir|0700) {
		return errors.New("destination directory must be owner-private")
	}
	return nil
}
func (s *sessionStore) list() ([]sessionMeta, error) {
	f, e := os.Open(s.dir)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	if _, e = s.readRevocations(); e != nil {
		return nil, e
	}
	entries, e := f.ReadDir(vaultLimit + 3)
	if e != nil && e != io.EOF {
		return nil, e
	}
	if len(entries) > vaultLimit+2 {
		return nil, errors.New("session vault capacity exceeded")
	}
	rows := []sessionMeta{}
	for _, x := range entries {
		n := x.Name()
		if n == "lock" || n == "revocations.json" {
			continue
		}
		if !strings.HasPrefix(n, "session-") || !strings.HasSuffix(n, ".json") {
			return nil, errors.New("unknown session vault entry")
		}
		name := strings.TrimSuffix(strings.TrimPrefix(n, "session-"), ".json")
		v, d, e := s.read(name)
		if e != nil {
			return nil, e
		}
		m := sessionMeta{ExpiresAt: v.ExpiresAt, Name: name, Created: v.Created, SHA256: d}
		r, e := s.revocation(v, nil)
		if e != nil {
			return nil, e
		}
		if r != nil {
			m.RevokedAt = &r.At
		}
		rows = append(rows, m)
		if len(rows) > vaultLimit {
			return nil, errors.New("session vault capacity exceeded")
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows, nil
}
func sessionRun(args []string, out io.Writer) error {
	usage := errors.New("usage: gc-headless session keygen KEY_FILE | list | revocations | evidence NAME KEY_FILE | anchor export/verify | witness status/enroll/recover | save NAME THEME LOCALE KEY_FILE [TTL_SECONDS] | verify NAME KEY_FILE | revoke NAME SHA256 KEY_FILE | remove NAME SHA256 KEY_FILE | export NAME KEY_FILE DESTINATION | import NAME KEY_FILE SOURCE")
	if len(args) == 0 {
		return usage
	}
	enc := json.NewEncoder(out)
	if args[0] == "keygen" {
		if len(args) != 2 || !filepath.IsAbs(args[1]) {
			return usage
		}
		// Require a private owner-controlled directory for the independently backed-up key.
		dir := filepath.Dir(args[1])
		real, e := filepath.EvalSymlinks(dir)
		if e != nil || real != dir {
			return errors.New("unsafe key directory")
		}
		st, e := os.Lstat(dir)
		if e != nil || !privateOwner(st, os.ModeDir|0700) {
			return errors.New("key directory must be owner-private")
		}
		key := make([]byte, 32)
		defer clear(key)
		if _, e = rand.Read(key); e != nil {
			return e
		}
		if e = publishArtifact(args[1], key); e != nil {
			return e
		}
		if e = syncDir(dir); e != nil {
			return e
		}
		b, e := readSessionKey(args[1])
		defer clear(b)
		if e != nil || subtle.ConstantTimeCompare(b, key) != 1 {
			return errors.New("key readback failed")
		}
		return enc.Encode(map[string]string{"status": "created"})
	}
	s, e := openSessionStore()
	if e != nil {
		return e
	}
	defer s.close()
	switch args[0] {
	case "anchor":
		return s.anchorCommand(args[1:], out)
	case "evidence":
		return s.evidenceCommand(args[1:], out)
	case "witness":
		return s.witnessCommand(args[1:], out)
	case "revocations":
		if len(args) != 1 {
			return usage
		}
		ledger, e := s.readRevocations()
		if e != nil {
			return e
		}
		rows := []map[string]any{}
		for _, r := range ledger.Records {
			rows = append(rows, map[string]any{"recordIdentity": r.ID, "name": r.Name, "revokedAt": r.At})
		}
		return enc.Encode(rows)
	case "list":
		if len(args) != 1 {
			return usage
		}
		rows, e := s.list()
		if e != nil {
			return e
		}
		return enc.Encode(rows)
	case "save":
		if e = s.evidencePreflight(); e != nil {
			return e
		}
		if (len(args) != 5 && len(args) != 6) || !stepID.MatchString(args[1]) {
			return usage
		}
		rows, e := s.list()
		if e != nil {
			return e
		}
		if len(rows) >= vaultLimit {
			return errors.New("session vault full")
		}
		key, e := readSessionKey(args[4])
		if e != nil {
			return e
		}
		defer clear(key)
		var expires *time.Time
		if len(args) == 6 {
			ttl, err := strconv.Atoi(args[5])
			if err != nil || ttl < 60 || ttl > 31536000 {
				return errors.New("lifetime must be 60–31536000 seconds")
			}
			t := time.Now().UTC().Add(time.Duration(ttl) * time.Second)
			expires = &t
		}
		v, e := sealSessionExpiring(args[1], sessionProfile{Version: 1, Engine: "chromium", Theme: args[2], Locale: args[3]}, key, expires)
		if e != nil {
			return e
		}
		raw, e := json.Marshal(v)
		if e != nil {
			return e
		}
		if e = publishArtifact(s.path(v.Name), raw); e != nil {
			return e
		}
		if e = syncDir(s.dir); e != nil {
			return e
		}
		actual, d, e := s.read(v.Name)
		if e != nil {
			return e
		}
		if _, e = unsealSession(actual, key); e != nil || d != libraryDigest(raw) {
			return errors.New("encrypted record readback failed")
		}
		m := sessionMeta{ExpiresAt: v.ExpiresAt, Name: v.Name, Created: v.Created, SHA256: d}
		r, e := s.revocation(v, key)
		if e != nil {
			return e
		}
		if r != nil {
			m.RevokedAt = &r.At
		}
		if e = s.evidence(v, args[0], "", key); e != nil {
			return errors.New("record operation completed; lifecycle evidence unavailable: " + e.Error())
		}
		return enc.Encode(m)
	case "export", "import":
		if e = s.evidencePreflight(); e != nil {
			return e
		}
		if len(args) != 4 || !stepID.MatchString(args[1]) || !filepath.IsAbs(args[3]) {
			return usage
		}
		key, e := readSessionKey(args[2])
		if e != nil {
			return e
		}
		defer clear(key)
		var v sessionEnvelope
		if args[0] == "export" {
			if e = privateSessionDestination(args[3]); e != nil {
				return e
			}
			if filepath.Dir(args[3]) == s.dir {
				return errors.New("export requires a separate private directory")
			}
			v, _, e = s.read(args[1])
		} else {
			rows, err := s.list()
			if err != nil {
				return err
			}
			if len(rows) >= vaultLimit {
				return errors.New("session vault full")
			}
			v, _, e = readSessionEnvelope(args[3], args[1])
		}
		if e != nil {
			return e
		}
		if _, e = unsealSession(v, key); e != nil {
			return e
		}
		if _, e = s.revocation(v, key); e != nil {
			return e
		}
		raw, e := json.Marshal(v)
		if e != nil {
			return e
		}
		destination := args[3]
		if args[0] == "import" {
			destination = s.path(v.Name)
		}
		if e = publishArtifact(destination, raw); e != nil {
			return e
		}
		if e = syncDir(filepath.Dir(destination)); e != nil {
			return e
		}
		actual, d, e := readSessionEnvelope(destination, v.Name)
		if e != nil {
			return e
		}
		if _, e = unsealSession(actual, key); e != nil || d != libraryDigest(raw) {
			return errors.New("encrypted copy readback failed")
		}
		m := sessionMeta{ExpiresAt: v.ExpiresAt, Name: v.Name, Created: v.Created, SHA256: d}
		r, e := s.revocation(v, key)
		if e != nil {
			return e
		}
		if r != nil {
			m.RevokedAt = &r.At
		}
		if e = s.evidence(v, args[0], "", key); e != nil {
			return errors.New("record operation completed; lifecycle evidence unavailable: " + e.Error())
		}
		return enc.Encode(m)
	case "verify", "remove", "revoke":
		if args[0] == "verify" && len(args) != 3 || (args[0] == "remove" || args[0] == "revoke") && len(args) != 4 {
			return usage
		}
		key, e := readSessionKey(args[len(args)-1])
		if e != nil {
			return e
		}
		defer clear(key)
		v, d, e := s.read(args[1])
		if e != nil {
			return e
		}
		if _, e = unsealSession(v, key); e != nil {
			return e
		}
		if args[0] == "revoke" {
			if args[2] != d {
				return errors.New("record digest mismatch")
			}
			r, e := s.revoke(v, key)
			if e != nil {
				return e
			}
			if e = s.evidence(v, "revoke", "", key); e != nil {
				return errors.New("revocation committed; lifecycle evidence unavailable")
			}
			return enc.Encode(map[string]any{"status": "revoked", "name": r.Name, "revokedAt": r.At, "recordIdentity": r.ID})
		}
		if args[0] == "remove" {
			if args[2] != d {
				return errors.New("record digest mismatch")
			}
			if e = os.Remove(s.path(v.Name)); e != nil {
				return e
			}
			if e = syncDir(s.dir); e != nil {
				return e
			}
			if e = s.evidence(v, "remove", "", key); e != nil {
				return errors.New("record removed; lifecycle evidence unavailable")
			}
			return enc.Encode(map[string]string{"status": "removed", "name": v.Name})
		}
		r, e := s.revocation(v, key)
		if e != nil {
			return e
		}
		receipt := map[string]any{"status": "authenticated", "name": v.Name, "sha256": d, "locallyRevoked": r != nil}
		if r != nil {
			receipt["revokedAt"] = r.At
			receipt["recordIdentity"] = r.ID
		}
		return enc.Encode(receipt)
	}
	return usage
}

// Only allow-listed, non-secret preferences are passed across the worker boundary.
type preferenceReceipt struct {
	Theme  string `json:"theme"`
	Locale string `json:"locale"`
	Dark   bool   `json:"dark"`
}

func validPreferenceReceipt(p *sessionProfile, r *preferenceReceipt) bool {
	if p == nil {
		return r == nil
	}
	if r == nil || r.Theme != p.Theme || r.Locale != p.Locale {
		return false
	}
	return p.Theme == "system" || (p.Theme == "dark") == r.Dark
}
func sessionFixture(ctx context.Context, args []string, out io.Writer) error {
	if (len(args) != 2 && len(args) != 4) || !stepID.MatchString(args[0]) {
		return errors.New("usage: gc-headless session run NAME KEY_FILE [ANCHOR_FILE ANCHOR_SHA256]")
	}
	s, e := openSessionStore()
	if e != nil {
		return e
	}
	defer s.close()
	if e = s.evidencePreflight(); e != nil {
		return e
	}
	if len(args) == 4 {
		ledger, err := s.readRevocations()
		if err != nil {
			return err
		}
		if _, err = verifySessionAnchor(ledger, args[2], args[3]); err != nil {
			return err
		}
	}
	v, d, e := s.read(args[0])
	if e != nil {
		return e
	}
	key, e := readSessionKey(args[1])
	if e != nil {
		return e
	}
	p, e := unsealSession(v, key)
	if e == nil {
		e = s.requireNotRevoked(v, key)
	}
	audit := lifecycleKey(key)
	clear(key)
	defer clear(audit)
	if e != nil {
		return e
	}
	budget, e := sessionExecutionBudget(v, time.Now())
	if e != nil {
		return e
	}
	mode := ""
	if p.Version == 2 {
		mode = "restore"
	}
	r, e := worker(ctx, options{mode: "fixture", engine: "chromium", format: "json", isolated: true, timeout: budget, preferences: &p, stateMode: mode})
	if e != nil {
		return errors.New("isolated session fixture failed: " + safeSessionFailure(e))
	}
	if _, e = sessionExecutionBudget(v, time.Now()); e != nil {
		return e
	}
	if e = s.evidenceWithKey(v, "run", "", audit); e != nil {
		return errors.New("session run verified; lifecycle evidence unavailable")
	}
	return json.NewEncoder(out).Encode(struct {
		RecordSHA256 string `json:"recordSha256"`
		Result       result `json:"result"`
	}{d, r})
}
func safeSessionFailure(e error) string {
	switch {
	case errors.Is(e, errIsolationCleanup):
		return "worker cleanup unconfirmed"
	case errors.Is(e, errWorkerBusy):
		return "worker busy"
	case errors.Is(e, context.Canceled):
		return "cancelled"
	case errors.Is(e, context.DeadlineExceeded):
		return "deadline exceeded"
	default:
		return "execution or verification failed"
	}
}
