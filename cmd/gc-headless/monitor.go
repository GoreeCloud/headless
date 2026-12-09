// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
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

const monitorHistoryLimit = 32
const monitorMaxBytes = 128 << 10

type monitorCheck struct {
	Queued          bool           `json:"queued,omitempty"`
	At              time.Time      `json:"at"`
	Status          string         `json:"status"`
	Visual          *visualReceipt `json:"visual,omitempty"`
	SemanticChanged bool           `json:"semanticChanged,omitempty"`
	EventID         string         `json:"eventId,omitempty"`
	Event           string         `json:"event,omitempty"`
}
type monitorState struct {
	Outbox          []pendingEvent  `json:"outbox,omitempty"`
	Accepted        []acceptedEvent `json:"accepted,omitempty"`
	Paused          bool            `json:"paused"`
	Version         int             `json:"version"`
	Baseline        string          `json:"baseline"`
	BaselineSHA256  string          `json:"baselineSha256"`
	IntervalSeconds int             `json:"intervalSeconds"`
	MaxChangedBps   int             `json:"maxChangedBps"`
	NextDue         time.Time       `json:"nextDue"`
	Episode         bool            `json:"episode"`
	History         []monitorCheck  `json:"history"`
}
type monitorStore struct {
	dir  string
	lock *os.File
	name string
}

func openMonitor() (*monitorStore, error) { return openMonitorNamed("") }
func openMonitorNamed(name string) (*monitorStore, error) {
	if name != "" && !stepID.MatchString(name) {
		return nil, errors.New("invalid schedule name")
	}
	p, e := recoveryDir()
	if e != nil {
		return nil, e
	}
	dir := filepath.Join(filepath.Dir(p), "gc-headless-monitor")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	real, e := filepath.EvalSymlinks(dir)
	if e != nil || real != dir {
		return nil, errors.New("unsafe monitor path")
	}
	st, e := os.Lstat(dir)
	if e != nil || !privateOwner(st, os.ModeDir|0700) {
		return nil, errors.New("unsafe monitor permissions")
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
		return nil, errors.New("monitor busy")
	}
	return &monitorStore{dir: dir, lock: f, name: name}, nil
}
func (s *monitorStore) close() { _ = s.lock.Close() }
func (s *monitorStore) path() string {
	if s.name == "" {
		return filepath.Join(s.dir, "state.json")
	}
	return filepath.Join(s.dir, "schedule-"+s.name+".json")
}
func validMonitor(v monitorState) bool {
	if !validOutbox(v) {
		return false
	}
	if v.Version != 1 || !validLibraryKey("baseline", v.Baseline) || len(v.BaselineSHA256) != 64 || v.IntervalSeconds < 60 || v.IntervalSeconds > 86400 || v.MaxChangedBps < 0 || v.MaxChangedBps > 10000 || v.NextDue.IsZero() || len(v.History) > monitorHistoryLimit {
		return false
	}
	for _, r := range v.History {
		if r.At.IsZero() {
			return false
		}
		switch r.Status {
		case "started", "passed", "changed", "failed", "cancelled":
		default:
			return false
		}
		if (r.Status == "passed" || r.Status == "changed") != (r.Visual != nil) {
			return false
		}
		if r.Event != "" {
			if (r.Event != "changed" && r.Event != "recovered") || !visualJobID.MatchString(r.EventID) {
				return false
			}
		} else if r.EventID != "" {
			return false
		}
	}
	return true
}
func (s *monitorStore) read() (monitorState, error) {
	var v monitorState
	f, e := privateFile(s.path(), syscall.O_RDONLY)
	if e != nil {
		return v, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, monitorMaxBytes+1))
	if e != nil || len(b) > monitorMaxBytes {
		return v, errors.New("monitor state too large")
	}
	var env libraryEnvelope
	if strictLibraryJSON(b, &env) != nil || env.Digest != libraryDigest(env.Payload) || strictLibraryJSON(env.Payload, &v) != nil || !validMonitor(v) {
		return v, errors.New("monitor state integrity failed")
	}
	return v, nil
}

// All updates under the same owner-local lock. Rename replaces only verified state.
func (s *monitorStore) write(v monitorState, create bool) error {
	if !validMonitor(v) {
		return errors.New("invalid monitor state")
	}
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	raw, e := json.Marshal(libraryEnvelope{Digest: libraryDigest(b), Payload: b})
	if e != nil || len(raw) > monitorMaxBytes {
		return errors.New("monitor state limit exceeded")
	}
	if create {
		if s.name != "" {
			names, e := s.names()
			if e != nil {
				return e
			}
			if len(names) >= 8 {
				return errors.New("named schedule capacity reached")
			}
		}
		if e = publishArtifact(s.path(), raw); e != nil {
			return e
		}
		if e = syncDir(s.dir); e != nil {
			return e
		}
		return s.verify(v)
	}
	if _, e = s.read(); e != nil {
		return e
	}
	f, e := os.CreateTemp(s.dir, ".monitor-state-")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	n, e := f.Write(raw)
	if e == nil && n != len(raw) {
		e = io.ErrShortWrite
	}
	if e == nil {
		e = f.Sync()
	}
	e = errors.Join(e, f.Close())
	if e != nil {
		return e
	}
	if e = os.Rename(tmp, s.path()); e != nil {
		return e
	}
	if e = syncDir(s.dir); e != nil {
		return e
	}
	return s.verify(v)
}
func (s *monitorStore) verify(v monitorState) error {
	actual, e := s.read()
	if e != nil {
		return e
	}
	a, e := json.Marshal(actual)
	if e != nil {
		return e
	}
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	if libraryDigest(a) != libraryDigest(b) {
		return errors.New("monitor readback mismatch")
	}
	return nil
}
func (v *monitorState) start(now time.Time) {
	v.NextDue = now.Add(time.Duration(v.IntervalSeconds) * time.Second)
	v.History = append(v.History, monitorCheck{At: now, Status: "started"})
	if len(v.History) > monitorHistoryLimit {
		v.History = v.History[len(v.History)-monitorHistoryLimit:]
	}
}
func (v *monitorState) finish(status string, visual *visualReceipt, semantic bool) error {
	r := &v.History[len(v.History)-1]
	r.Status = status
	r.Visual = visual
	r.SemanticChanged = semantic
	if status == "changed" && !v.Episode || status == "passed" && v.Episode {
		id, e := randomHex(16)
		if e != nil {
			return e
		}
		if len(v.Outbox) >= outboxLimit {
			return errors.New("notification outbox full")
		}
		r.EventID = id
		r.Queued = true
		if status == "changed" {
			r.Event = "changed"
			v.Episode = true
		} else {
			r.Event = "recovered"
			v.Episode = false
		}
		v.Outbox = append(v.Outbox, pendingEvent{ID: id, Event: r.Event})
	}
	return nil
}
func monitorBaseline(v monitorState) (*libraryStore, libraryRecord, error) {
	lib, e := openLibrary()
	if e != nil {
		return nil, libraryRecord{}, e
	}
	r, d, e := lib.read("baseline", v.Baseline)
	if e != nil || d != v.BaselineSHA256 || r.Baseline.Profile != isolatedProfile {
		lib.close()
		return nil, r, errors.New("isolated baseline missing or replaced")
	}
	return lib, r, nil
}
func monitorTick(ctx context.Context, now time.Time, out io.Writer) (time.Time, error) {
	return monitorTickNamed(ctx, now, out, "")
}
func monitorTickNamed(ctx context.Context, now time.Time, out io.Writer, name string) (time.Time, error) {
	s, e := openMonitorNamed(name)
	if e != nil {
		return time.Time{}, e
	}
	defer s.close()
	v, e := s.read()
	if e != nil {
		return time.Time{}, e
	}
	if v.Paused {
		return time.Time{}, json.NewEncoder(out).Encode(map[string]string{"status": "paused"})
	}
	if now.Before(v.NextDue) {
		return v.NextDue, json.NewEncoder(out).Encode(map[string]any{"status": "not_due", "nextDue": v.NextDue})
	}
	if len(v.Outbox) >= outboxLimit {
		return time.Time{}, errors.New("notification outbox full; explicit delivery required")
	}
	if e = recoveryPreflight(); e != nil {
		return time.Time{}, e
	}
	lib, r, e := monitorBaseline(v)
	if e != nil {
		return time.Time{}, e
	}
	defer lib.close()
	// Reserve the interval before launching; an abrupt interruption is not replayed.
	v.start(now)
	if e = s.write(v, false); e != nil {
		return time.Time{}, e
	}
	b, runErr := captureLibraryBaseline(ctx, r.Baseline.Engine, r.Baseline.Profile)
	status := "failed"
	var receipt *visualReceipt
	semantic := false
	if runErr == nil {
		x, changed, st, e := compareLibraryBaseline(ctx, r.Baseline, b, v.MaxChangedBps)
		if e == nil {
			receipt = &x
			semantic = changed
			status = st
		} else {
			runErr = e
		}
	}
	if errors.Is(runErr, context.Canceled) {
		status = "cancelled"
	}
	if e = v.finish(status, receipt, semantic); e != nil {
		return time.Time{}, e
	}
	if e = s.write(v, false); e != nil {
		return time.Time{}, e
	}
	if e = json.NewEncoder(out).Encode(v.History[len(v.History)-1]); e != nil {
		return time.Time{}, e
	}
	// Do not automatically retry errors; stop foreground runner for investigation.
	return v.NextDue, runErr
}
func monitorRun(ctx context.Context, args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "dispatch" {
		return dispatchRun(ctx, args[1:], out)
	}
	if len(args) > 0 && args[0] == "list" {
		if len(args) != 1 {
			return errors.New("usage: monitor list")
		}
		s, e := openMonitor()
		if e != nil {
			return e
		}
		defer s.close()
		names, e := s.names()
		if e != nil {
			return e
		}
		rows := []scheduleSummary{}
		for _, name := range append([]string{""}, names...) {
			s.name = name
			v, e := s.read()
			if name == "" && errors.Is(e, os.ErrNotExist) {
				continue
			}
			if e != nil {
				return e
			}
			rows = append(rows, scheduleSummary{Name: name, State: v})
		}
		return json.NewEncoder(out).Encode(rows)
	}
	if len(args) >= 3 && args[0] == "named" && stepID.MatchString(args[1]) {
		return monitorRunNamed(ctx, args[2:], out, args[1])
	}
	return monitorRunNamed(ctx, args, out, "")
}

type scheduleSummary struct {
	Name  string       `json:"name"`
	State monitorState `json:"state"`
}

func (s *monitorStore) names() ([]string, error) {
	f, e := os.Open(s.dir)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	entries, e := f.ReadDir(11)
	if e != nil && e != io.EOF {
		return nil, e
	}
	if len(entries) > 10 {
		return nil, errors.New("monitor directory exceeds capacity")
	}
	names := []string{}
	for _, entry := range entries {
		n := entry.Name()
		if n == "lock" || n == "state.json" {
			continue
		}
		if !strings.HasPrefix(n, "schedule-") || !strings.HasSuffix(n, ".json") {
			return nil, errors.New("unknown monitor entry; investigate")
		}
		name := strings.TrimSuffix(strings.TrimPrefix(n, "schedule-"), ".json")
		if !stepID.MatchString(name) {
			return nil, errors.New("invalid schedule entry")
		}
		names = append(names, name)
	}
	if len(names) > 8 {
		return nil, errors.New("named schedule capacity exceeded")
	}
	sort.Strings(names)
	return names, nil
}
func monitorRunNamed(ctx context.Context, args []string, out io.Writer, name string) error {
	usage := errors.New("usage: gc-headless monitor configure BASELINE INTERVAL_SECONDS MAX_CHANGED_BPS | interval SECONDS | status | pause | resume | once | run | events TOPIC | publish EVENT_KEY TOPIC TOKEN_FILE")
	if len(args) == 0 {
		return usage
	}
	if args[0] == "outbox" {
		return monitorOutbox(name, args[1:], out)
	}
	if args[0] == "publish" {
		return monitorPublishNamed(ctx, args[1:], out, name)
	}
	if args[0] == "events" {
		return monitorExportNamed(args[1:], out, name)
	}
	if args[0] == "configure" {
		if len(args) != 4 || !validLibraryKey("baseline", args[1]) {
			return usage
		}
		interval, e := strconv.Atoi(args[2])
		if e != nil || interval < 60 || interval > 86400 {
			return usage
		}
		threshold, e := strconv.Atoi(args[3])
		if e != nil || threshold < 0 || threshold > 10000 {
			return usage
		}
		s, e := openMonitorNamed(name)
		if e != nil {
			return e
		}
		defer s.close()
		lib, e := openLibrary()
		if e != nil {
			return e
		}
		defer lib.close()
		r, d, e := lib.read("baseline", args[1])
		if e != nil {
			return e
		}
		if r.Baseline.Profile != isolatedProfile {
			return errors.New("monitor requires isolated baseline")
		}
		v := monitorState{Version: 1, Baseline: args[1], BaselineSHA256: d, IntervalSeconds: interval, MaxChangedBps: threshold, NextDue: time.Now().UTC(), History: []monitorCheck{}}
		if e = s.write(v, true); e != nil {
			return e
		}
		return json.NewEncoder(out).Encode(v)
	}
	if args[0] == "interval" {
		if len(args) != 2 {
			return usage
		}
		interval, e := strconv.Atoi(args[1])
		if e != nil || interval < 60 || interval > 86400 {
			return usage
		}
		s, e := openMonitorNamed(name)
		if e != nil {
			return e
		}
		defer s.close()
		v, e := s.read()
		if e != nil {
			return e
		}
		if !v.Paused {
			return errors.New("pause schedule before editing interval")
		}
		v.IntervalSeconds = interval
		v.NextDue = time.Now().UTC().Add(time.Duration(interval) * time.Second)
		if e = s.write(v, false); e != nil {
			return e
		}
		return json.NewEncoder(out).Encode(v)
	}
	if len(args) != 1 {
		return usage
	}
	switch args[0] {
	case "status":
		s, e := openMonitorNamed(name)
		if e != nil {
			return e
		}
		defer s.close()
		v, e := s.read()
		if errors.Is(e, os.ErrNotExist) {
			return json.NewEncoder(out).Encode(map[string]string{"status": "unconfigured"})
		}
		if e != nil {
			return e
		}
		return json.NewEncoder(out).Encode(v)
	case "pause", "resume":
		s, e := openMonitorNamed(name)
		if e != nil {
			return e
		}
		defer s.close()
		v, e := s.read()
		if e != nil {
			return e
		}
		if args[0] == "pause" {
			v.Paused = true
		} else if v.Paused {
			v.Paused = false
			v.NextDue = time.Now().UTC().Add(time.Duration(v.IntervalSeconds) * time.Second)
		}
		if e = s.write(v, false); e != nil {
			return e
		}
		return json.NewEncoder(out).Encode(v)
	case "once":
		_, e := monitorTickNamed(ctx, time.Now().UTC(), out, name)
		return e
	case "run":
		for {
			if ctx.Err() != nil {
				return nil
			}
			next, e := monitorTickNamed(ctx, time.Now().UTC(), out, name)
			if e != nil {
				return e
			}
			if next.IsZero() {
				return nil
			}
			wait := time.Until(next)
			if wait < time.Second {
				wait = time.Second
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
		}
	}
	return usage
}
