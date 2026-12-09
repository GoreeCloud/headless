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
	"sort"
	"syscall"
	"time"
)

type sessionAnchor struct {
	Version      int    `json:"version"`
	Count        int    `json:"count"`
	LedgerSHA256 string `json:"ledgerSha256"`
}

func (s *sessionStore) anchorCommand(args []string, out io.Writer) error {
	if len(args) < 2 || !filepath.IsAbs(args[1]) || filepath.Clean(args[1]) != args[1] {
		return errors.New("usage: session anchor export FILE | verify FILE ANCHOR_SHA256")
	}
	v, e := s.readRevocations()
	if e != nil {
		return e
	}
	if v.Version != 2 || len(v.Records) == 0 {
		return errors.New("consistent enrolled revocation witness required")
	}
	path := args[1]
	// Prevent writing foreign entries into policy directories.
	if filepath.Dir(path) == s.dir || filepath.Dir(path) == s.witnessDir() {
		return errors.New("anchor must be outside policy directories")
	}
	a := sessionAnchor{1, len(v.Records), ledgerHash(v)}
	switch args[0] {
	case "export":
		if len(args) != 2 {
			return errors.New("export requires one destination")
		}
		if e = privateSessionDestination(path); e != nil {
			return e
		}
		raw, e := json.Marshal(a)
		if e != nil {
			return e
		}
		if e = publishArtifact(path, raw); e != nil {
			return e
		}
		f, e := privateFile(path, syscall.O_RDONLY)
		if e != nil {
			return e
		}
		defer f.Close()
		actual, e := io.ReadAll(io.LimitReader(f, 4097))
		if e != nil || libraryDigest(actual) != libraryDigest(raw) {
			return errors.New("anchor readback failed")
		}
		return json.NewEncoder(out).Encode(map[string]any{"status": "exported", "count": a.Count, "anchorSha256": libraryDigest(raw)})
	case "verify":
		if len(args) != 3 {
			return errors.New("verify requires independently retained anchor digest")
		}
		result, e := verifySessionAnchor(v, path, args[2])
		if e != nil {
			return e
		}
		return json.NewEncoder(out).Encode(result)
	default:
		return errors.New("unsupported anchor action")
	}
}

func verifySessionAnchor(v revocationLedger, path, digest string) (map[string]any, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !validHexDigest(digest) {
		return nil, errors.New("invalid anchor path or independently retained digest")
	}
	if v.Version != 2 || len(v.Records) == 0 {
		return nil, errors.New("consistent enrolled revocation witness required")
	}
	var a sessionAnchor
	f, e := privateFile(path, syscall.O_RDONLY)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, 4097))
	if e != nil || len(raw) > 4096 || libraryDigest(raw) != digest || strictLibraryJSON(raw, &a) != nil || a.Version != 1 || a.Count < 1 || a.Count > revocationLimit || !validHexDigest(a.LedgerSHA256) {
		return nil, errors.New("anchor verification failed")
	}
	if len(v.Records) < a.Count {
		return nil, errors.New("revocation history older than external anchor")
	}
	prefix := revocationLedger{Version: 2, Records: v.Records[:a.Count]}
	if ledgerHash(prefix) != a.LedgerSHA256 {
		return nil, errors.New("revocation history diverges from external anchor")
	}
	return map[string]any{"status": "verified", "anchorCount": a.Count, "currentCount": len(v.Records), "ledgerSha256": ledgerHash(v)}, nil
}
func (s *sessionStore) evidencePreflight() error {
	entries, e := s.evidenceFiles(false)
	if e != nil {
		return e
	}
	if len(entries) >= lifecycleLimit {
		return errors.New("lifecycle evidence full; preserve history before further operations")
	}
	return nil
}

const lifecycleLimit = 256

type lifecycleEvent struct {
	Version  int       `json:"version"`
	Action   string    `json:"action"`
	Identity string    `json:"recordIdentity"`
	At       time.Time `json:"at"`
	Related  string    `json:"relatedSha256,omitempty"`
	MAC      string    `json:"mac"`
}

func lifecycleKey(key []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("gc-headless-lifecycle-key-v1"))
	return m.Sum(nil)
}
func lifecycleMAC(r lifecycleEvent, key []byte) string {
	raw, _ := json.Marshal([]string{"gc-headless-lifecycle-v1", r.Action, r.Identity, r.At.UTC().Format(time.RFC3339Nano), r.Related})
	m := hmac.New(sha256.New, key)
	m.Write(raw)
	return hex.EncodeToString(m.Sum(nil))
}
func (s *sessionStore) evidenceDir() string {
	return filepath.Join(filepath.Dir(s.dir), "gc-headless-session-evidence")
}
func (s *sessionStore) evidenceFiles(create bool) ([]os.DirEntry, error) {
	dir := s.evidenceDir()
	if create {
		if e := os.Mkdir(dir, 0700); e != nil && !errors.Is(e, os.ErrExist) {
			return nil, e
		}
	}
	st, e := os.Lstat(dir)
	if errors.Is(e, os.ErrNotExist) && !create {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	real, e := filepath.EvalSymlinks(dir)
	if e != nil || real != dir || !privateOwner(st, os.ModeDir|0700) {
		return nil, errors.New("unsafe lifecycle evidence directory")
	}
	if create {
		if e = syncDir(filepath.Dir(dir)); e != nil {
			return nil, e
		}
	}
	f, e := os.Open(dir)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	entries, e := f.ReadDir(lifecycleLimit + 1)
	if e != nil && e != io.EOF {
		return nil, e
	}
	if len(entries) > lifecycleLimit {
		return nil, errors.New("lifecycle evidence capacity exceeded")
	}
	return entries, nil
}
func validLifecycleAction(a string) bool {
	switch a {
	case "save", "import", "export", "run", "checkpoint", "rotate", "remove", "revoke":
		return true
	}
	return false
}
func (s *sessionStore) evidence(v sessionEnvelope, action, related string, key []byte) error {
	audit := lifecycleKey(key)
	defer clear(audit)
	return s.evidenceWithKey(v, action, related, audit)
}
func (s *sessionStore) evidenceWithKey(v sessionEnvelope, action, related string, key []byte) error {
	entries, e := s.evidenceFiles(true)
	if e != nil {
		return e
	}
	if len(entries) >= lifecycleLimit {
		return errors.New("lifecycle evidence full; operation may already be committed")
	}
	r := lifecycleEvent{Version: 1, Action: action, Identity: sessionIdentity(v), At: time.Now().UTC(), Related: related}
	r.MAC = lifecycleMAC(r, key)
	raw, e := json.Marshal(r)
	if e != nil {
		return e
	}
	path := filepath.Join(s.evidenceDir(), libraryDigest(raw)+".json")
	if e = publishArtifact(path, raw); e != nil {
		return e
	}
	f, e := privateFile(path, syscall.O_RDONLY)
	if e != nil {
		return e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 4097))
	if e != nil || libraryDigest(b) != libraryDigest(raw) {
		return errors.New("lifecycle evidence readback failed")
	}
	return nil
}
func (s *sessionStore) evidenceCommand(args []string, out io.Writer) error {
	if len(args) != 2 || !stepID.MatchString(args[0]) {
		return errors.New("usage: session evidence NAME KEY_FILE")
	}
	v, _, e := s.read(args[0])
	if e != nil {
		return e
	}
	key, e := readSessionKey(args[1])
	if e != nil {
		return e
	}
	defer clear(key)
	if _, e = unsealSession(v, key); e != nil {
		return e
	}
	entries, e := s.evidenceFiles(false)
	if e != nil {
		return e
	}
	audit := lifecycleKey(key)
	defer clear(audit)
	rows := []lifecycleEvent{}
	for _, entry := range entries {
		n := entry.Name()
		f, e := privateFile(filepath.Join(s.evidenceDir(), n), syscall.O_RDONLY)
		if e != nil {
			return e
		}
		raw, e := io.ReadAll(io.LimitReader(f, 4097))
		f.Close()
		var r lifecycleEvent
		if e != nil || len(raw) > 4096 || n != libraryDigest(raw)+".json" || strictLibraryJSON(raw, &r) != nil || r.Version != 1 || !validLifecycleAction(r.Action) || !validHexDigest(r.Identity) || !validHexDigest(r.MAC) || r.At.IsZero() || (r.Related != "" && !validHexDigest(r.Related)) {
			return errors.New("invalid lifecycle evidence")
		}
		if r.Identity != sessionIdentity(v) {
			continue
		}
		if !hmac.Equal([]byte(r.MAC), []byte(lifecycleMAC(r, audit))) {
			return errors.New("lifecycle receipt authentication failed")
		}
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].At.Before(rows[j].At) })
	return json.NewEncoder(out).Encode(rows)
}
