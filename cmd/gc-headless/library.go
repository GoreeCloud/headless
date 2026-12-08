// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const libraryLimit = 16
const libraryPNGMax = 1 << 20
const libraryRecordMax = 2 << 20

type libraryBaseline struct {
	Engine         string           `json:"engine"`
	Profile        string           `json:"profile"`
	BrowserVersion string           `json:"browserVersion"`
	Playwright     string           `json:"playwright"`
	Semantic       *semanticReceipt `json:"semantic"`
	PNG            []byte           `json:"png"`
}
type libraryRecord struct {
	Version  int              `json:"version"`
	Kind     string           `json:"kind"`
	Name     string           `json:"name"`
	Created  time.Time        `json:"created"`
	Plan     *workflowPlan    `json:"plan,omitempty"`
	Baseline *libraryBaseline `json:"baseline,omitempty"`
}
type libraryEnvelope struct {
	Digest  string `json:"sha256"`
	Payload []byte `json:"payload"`
}
type libraryInfo struct {
	Kind           string    `json:"kind"`
	Name           string    `json:"name"`
	Created        time.Time `json:"created"`
	SHA256         string    `json:"sha256"`
	Engine         string    `json:"engine,omitempty"`
	Profile        string    `json:"profile,omitempty"`
	BrowserVersion string    `json:"browserVersion,omitempty"`
	PNGSHA256      string    `json:"pngSha256,omitempty"`
	Policy         string    `json:"policy,omitempty"`
	Steps          int       `json:"steps,omitempty"`
}
type libraryStore struct {
	dir  string
	lock *os.File
}

func libraryDigest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func strictLibraryJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return errors.New("invalid library JSON")
	}
	return nil
}
func validLibraryKey(kind, name string) bool {
	return (kind == "workflow" || kind == "baseline") && stepID.MatchString(name)
}
func openLibrary() (*libraryStore, error) {
	recovery, e := recoveryDir()
	if e != nil {
		return nil, e
	}
	dir := filepath.Join(filepath.Dir(recovery), "gc-headless-library")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	real, e := filepath.EvalSymlinks(dir)
	if e != nil || real != dir {
		return nil, errors.New("unsafe library path")
	}
	st, e := os.Lstat(dir)
	if e != nil || !privateOwner(st, os.ModeDir|0700) {
		return nil, errors.New("unsafe library permissions")
	}
	for d := dir; ; d = filepath.Dir(d) {
		if e = syncDir(d); e != nil {
			return nil, errors.New("library directory durability unconfirmed")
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
		return nil, errors.New("library busy")
	}
	return &libraryStore{dir: dir, lock: f}, nil
}
func (s *libraryStore) close() { _ = s.lock.Close() }
func (s *libraryStore) path(kind, name string) string {
	return filepath.Join(s.dir, kind+"-"+name+".json")
}
func validateLibraryRecord(r libraryRecord) error {
	if r.Version != 1 || !validLibraryKey(r.Kind, r.Name) || r.Created.IsZero() {
		return errors.New("invalid record identity")
	}
	if r.Kind == "workflow" {
		if r.Plan == nil || r.Baseline != nil {
			return errors.New("invalid workflow record")
		}
		b, e := json.Marshal(r.Plan)
		if e != nil {
			return e
		}
		_, e = decodeWorkflow(bytes.NewReader(b))
		return e
	}
	b := r.Baseline
	if r.Plan != nil || b == nil || !validProfile(b.Profile, b.Engine) || !supports(b.Engine, "png") || b.BrowserVersion == "" || len(b.BrowserVersion) > 100 || b.Playwright != "1.65.2" || b.Semantic == nil || len(b.Semantic.Before) > 4096 || len(b.Semantic.After) > 4096 || len(b.PNG) > libraryPNGMax {
		return errors.New("invalid baseline record")
	}
	m, e := visualDecode(b.PNG)
	if e != nil || m.Bounds().Dx() != 800 || m.Bounds().Dy() != 600 {
		return errors.New("invalid baseline PNG")
	}
	return nil
}
func (s *libraryStore) read(kind, name string) (libraryRecord, string, error) {
	var r libraryRecord
	if !validLibraryKey(kind, name) {
		return r, "", errors.New("invalid library key")
	}
	f, e := privateFile(s.path(kind, name), syscall.O_RDONLY)
	if e != nil {
		return r, "", e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, libraryRecordMax+1))
	if e != nil || len(b) > libraryRecordMax {
		return r, "", errors.New("library record exceeds limit")
	}
	var env libraryEnvelope
	if e = strictLibraryJSON(b, &env); e != nil || env.Digest != libraryDigest(env.Payload) {
		return r, "", errors.New("library record integrity mismatch")
	}
	if e = strictLibraryJSON(env.Payload, &r); e != nil || r.Kind != kind || r.Name != name {
		return r, "", errors.New("library record identity mismatch")
	}
	if e = validateLibraryRecord(r); e != nil {
		return r, "", e
	}
	return r, env.Digest, nil
}
func recordInfo(r libraryRecord, digest string) libraryInfo {
	v := libraryInfo{Kind: r.Kind, Name: r.Name, Created: r.Created, SHA256: digest}
	if r.Plan != nil {
		v.Policy = r.Plan.Policy
		v.Steps = len(r.Plan.Steps)
	}
	if r.Baseline != nil {
		b := r.Baseline
		v.Engine = b.Engine
		v.Profile = b.Profile
		v.BrowserVersion = b.BrowserVersion
		v.PNGSHA256 = libraryDigest(b.PNG)
	}
	return v
}

// Bound directory enumeration and verify every record; unknown entries are retained, not swept.
func (s *libraryStore) list() ([]libraryInfo, error) {
	f, e := os.Open(s.dir)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	entries, e := f.ReadDir(2*libraryLimit + 2)
	if e != nil && e != io.EOF {
		return nil, e
	}
	if len(entries) > 2*libraryLimit+1 {
		return nil, errors.New("library directory exceeds entry limit")
	}
	rows := []libraryInfo{}
	counts := map[string]int{}
	for _, entry := range entries {
		n := entry.Name()
		if n == "lock" {
			continue
		}
		kind, name, ok := strings.Cut(strings.TrimSuffix(n, ".json"), "-")
		if !ok || !strings.HasSuffix(n, ".json") || !validLibraryKey(kind, name) {
			return nil, errors.New("unknown library entry; investigate without automatic deletion")
		}
		r, d, e := s.read(kind, name)
		if e != nil {
			return nil, e
		}
		counts[kind]++
		if counts[kind] > libraryLimit {
			return nil, errors.New("library capacity exceeded")
		}
		rows = append(rows, recordInfo(r, d))
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Kind == rows[j].Kind {
			return rows[i].Name < rows[j].Name
		}
		return rows[i].Kind < rows[j].Kind
	})
	return rows, nil
}
func (s *libraryStore) save(r libraryRecord) (libraryInfo, error) {
	if e := validateLibraryRecord(r); e != nil {
		return libraryInfo{}, e
	}
	rows, e := s.list()
	if e != nil {
		return libraryInfo{}, e
	}
	count := 0
	for _, v := range rows {
		if v.Kind == r.Kind {
			count++
		}
		if v.Kind == r.Kind && v.Name == r.Name {
			return libraryInfo{}, errors.New("record already exists; use a new name")
		}
	}
	if count >= libraryLimit {
		return libraryInfo{}, errors.New("library capacity reached")
	}
	raw, e := json.Marshal(r)
	if e != nil {
		return libraryInfo{}, e
	}
	digest := libraryDigest(raw)
	encoded, e := json.Marshal(libraryEnvelope{Digest: digest, Payload: raw})
	if e != nil || len(encoded) > libraryRecordMax {
		return libraryInfo{}, errors.New("library record too large")
	}
	if e = publishArtifact(s.path(r.Kind, r.Name), encoded); e != nil {
		return libraryInfo{}, e
	}
	// Sync after temp-link removal as well, then verify the final record.
	if e = syncDir(s.dir); e != nil {
		return libraryInfo{}, e
	}
	v, d, e := s.read(r.Kind, r.Name)
	if e != nil || d != digest {
		return libraryInfo{}, errors.New("library publication not verified")
	}
	return recordInfo(v, d), nil
}
func captureLibraryBaseline(ctx context.Context, engine, profile string) (*libraryBaseline, error) {
	if !validProfile(profile, engine) || !supports(engine, "png") {
		return nil, errors.New("invalid baseline engine or profile")
	}
	r, e := worker(ctx, options{mode: "fixture", engine: engine, format: "png", isolated: profile == isolatedProfile, timeout: maxTimeout})
	if e != nil {
		return nil, e
	}
	raw, e := decodeArtifact("png", r.Artifact)
	if e != nil {
		return nil, e
	}
	return &libraryBaseline{Engine: engine, Profile: profile, BrowserVersion: r.BrowserVersion, Playwright: r.Playwright, Semantic: r.Semantic, PNG: raw}, nil
}
func compareLibraryBaseline(ctx context.Context, a, b *libraryBaseline, limit int) (visualReceipt, bool, string, error) {
	if a.Engine != b.Engine || a.Profile != b.Profile || a.BrowserVersion != b.BrowserVersion || a.Playwright != b.Playwright {
		return visualReceipt{}, false, "", errors.New("browser provenance changed; explicit new baseline required")
	}
	if a.Semantic == nil || b.Semantic == nil {
		return visualReceipt{}, false, "", errors.New("semantic evidence missing")
	}
	receipt, e := compareVisual(ctx, a.PNG, b.PNG, limit)
	if e != nil {
		return receipt, false, "", e
	}
	semanticChanged := *a.Semantic != *b.Semantic
	status := receipt.Status
	if semanticChanged {
		status = "changed"
	}
	return receipt, semanticChanged, status, nil
}
func libraryRun(ctx context.Context, args []string, out io.Writer) error {
	usage := errors.New("usage: gc-headless library list | save-workflow NAME PLAN.json | show-workflow NAME | run-workflow NAME | capture-baseline NAME ENGINE PROFILE | check-baseline NAME [MAX_CHANGED_BPS] | remove KIND NAME SHA256")
	if len(args) < 1 {
		return usage
	}
	enc := json.NewEncoder(out)
	s, e := openLibrary()
	if e != nil {
		return e
	}
	defer s.close()
	switch args[0] {
	case "list":
		if len(args) != 1 {
			return usage
		}
		rows, e := s.list()
		if e != nil {
			return e
		}
		return enc.Encode(rows)
	case "save-workflow":
		if len(args) != 3 || !validLibraryKey("workflow", args[1]) {
			return usage
		}
		p, e := readWorkflow(args[2])
		if e != nil {
			return e
		}
		v, e := s.save(libraryRecord{Version: 1, Kind: "workflow", Name: args[1], Created: time.Now().UTC(), Plan: &p})
		if e != nil {
			return e
		}
		return enc.Encode(v)
	case "show-workflow", "run-workflow":
		if len(args) != 2 {
			return usage
		}
		r, _, e := s.read("workflow", args[1])
		if e != nil {
			return e
		}
		if args[0] == "show-workflow" {
			return enc.Encode(r.Plan)
		}
		v, e := workflowExecute(ctx, *r.Plan, worker)
		return errors.Join(e, enc.Encode(v))
	case "capture-baseline":
		if len(args) != 4 || !validLibraryKey("baseline", args[1]) || !validProfile(args[3], args[2]) {
			return usage
		}
		rows, e := s.list()
		if e != nil {
			return e
		}
		n := 0
		for _, v := range rows {
			if v.Kind == "baseline" {
				n++
				if v.Name == args[1] {
					return errors.New("baseline already exists")
				}
			}
		}
		if n >= libraryLimit {
			return errors.New("baseline capacity reached")
		}
		b, e := captureLibraryBaseline(ctx, args[2], args[3])
		if e != nil {
			return e
		}
		v, e := s.save(libraryRecord{Version: 1, Kind: "baseline", Name: args[1], Created: time.Now().UTC(), Baseline: b})
		if e != nil {
			return e
		}
		return enc.Encode(v)
	case "check-baseline":
		if len(args) < 2 || len(args) > 3 {
			return usage
		}
		limit := 0
		if len(args) == 3 {
			limit, e = strconv.Atoi(args[2])
			if e != nil || limit < 0 || limit > 10000 {
				return usage
			}
		}
		r, d, e := s.read("baseline", args[1])
		if e != nil {
			return e
		}
		a := r.Baseline
		b, e := captureLibraryBaseline(ctx, a.Engine, a.Profile)
		if e != nil {
			return e
		}
		receipt, semanticChanged, status, e := compareLibraryBaseline(ctx, a, b, limit)
		if e != nil {
			return e
		}
		if e = enc.Encode(map[string]any{"version": 1, "status": status, "baseline": r.Name, "baselineRecordSha256": d, "engine": a.Engine, "profile": a.Profile, "browserVersion": a.BrowserVersion, "semanticChanged": semanticChanged, "visual": receipt}); e != nil {
			return e
		}
		if status != "passed" {
			return errors.New("baseline change detected")
		}
		return nil
	case "remove":
		if len(args) != 4 || !validLibraryKey(args[1], args[2]) {
			return usage
		}
		if e = s.remove(args[1], args[2], args[3]); e != nil {
			return e
		}
		return enc.Encode(map[string]string{"status": "removed", "kind": args[1], "name": args[2]})
	default:
		return fmt.Errorf("%w", usage)
	}
}

func (s *libraryStore) remove(kind, name, digest string) error {
	_, d, e := s.read(kind, name)
	if e != nil {
		return e
	}
	if d != digest {
		return errors.New("record digest mismatch; no removal")
	}
	if e = os.Remove(s.path(kind, name)); e != nil {
		return e
	}
	return syncDir(s.dir)
}
