// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const jobLimit = 8
const jobTTL = 10 * time.Minute

const standardProfile = "standard"
const isolatedProfile = "isolated"
const mixedPolicy = "mixed"
const isolatedOnlyPolicy = "isolated-only"

func normalizeProfile(p string) string {
	if p == "" {
		return standardProfile
	}
	return p
}
func validProfile(p, engine string) bool {
	return p == standardProfile || (p == isolatedProfile && engine == "chromium")
}

type jobRequest struct {
	Profile   string `json:"profile,omitempty"`
	Engine    string `json:"engine"`
	Format    string `json:"format"`
	TimeoutMs int64  `json:"timeoutMs"`
}
type jobView struct {
	Kind     string          `json:"kind,omitempty"`
	Workflow *workflowResult `json:"workflow,omitempty"`
	Profile  string          `json:"profile"`
	ID       string          `json:"id"`
	State    string          `json:"state"`
	Engine   string          `json:"engine"`
	Format   string          `json:"format"`
	Created  time.Time       `json:"created"`
	Finished *time.Time      `json:"finished,omitempty"`
	Result   *result         `json:"result,omitempty"`
	Error    string          `json:"error,omitempty"`
}
type job struct {
	view     jobView
	cancel   context.CancelFunc
	artifact []byte
}
type fixtureService struct {
	visualMu sync.Mutex
	policy   string
	blocked  bool
	mu       sync.Mutex
	jobs     map[string]*job
	active   bool
	closing  bool
	wg       sync.WaitGroup
	ctx      context.Context
	token    string
	runner   func(context.Context, options) (result, error)
}

func newService(ctx context.Context, token string, runner func(context.Context, options) (result, error)) *fixtureService {
	return &fixtureService{policy: mixedPolicy, jobs: make(map[string]*job), ctx: ctx, token: token, runner: runner}
}
func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func reject(w http.ResponseWriter, status int, code string) {
	reply(w, status, map[string]string{"error": code})
}
func (s *fixtureService) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]string{"status": "ready", "scope": "controlled-local", "auth": "local-owner-token", "policy": s.policy})
	})
	mux.HandleFunc("GET /v1/engines", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, capabilities) })
	mux.HandleFunc("GET /v1/overview", s.overview)
	mux.HandleFunc("POST /v1/jobs", s.create)
	mux.HandleFunc("POST /v1/workflows", s.createWorkflow)
	mux.HandleFunc("POST /v1/documents/{format}", s.createDocument)
	mux.HandleFunc("GET /v1/library", s.listLibrary)
	mux.HandleFunc("GET /v1/schedules", listSchedules)
	mux.HandleFunc("GET /v1/sessions", listSessions)
	mux.HandleFunc("POST /v1/schedules", scheduleAction)
	mux.HandleFunc("POST /v1/library", s.libraryAction)
	mux.HandleFunc("POST /v1/visual/compare", s.compareJobs)
	mux.HandleFunc("GET /v1/jobs/{id}", s.get)
	mux.HandleFunc("DELETE /v1/jobs/{id}", s.cancelOrRemove)
	mux.HandleFunc("GET /v1/jobs/{id}/artifact", s.download)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; sandbox")
		if r.Host != "localhost" || r.Header.Get("Origin") != "" {
			reject(w, 403, "local_client_required")
			return
		}
		auth := r.Header.Values("Authorization")
		if len(auth) != 1 || subtle.ConstantTimeCompare([]byte(auth[0]), []byte("Bearer "+s.token)) != 1 {
			reject(w, 401, "unauthorized")
			return
		}
		mux.ServeHTTP(w, r)
	})
}
func (s *fixtureService) purge(now time.Time) {
	for id, j := range s.jobs {
		if j.view.Finished != nil && now.Sub(*j.view.Finished) >= jobTTL {
			delete(s.jobs, id)
		}
	}
}
func (s *fixtureService) create(w http.ResponseWriter, r *http.Request) {
	ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || ct != "application/json" {
		reject(w, 415, "json_required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var q jobRequest
	if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF {
		reject(w, 400, "invalid_request")
		return
	}
	q.Profile = normalizeProfile(q.Profile)
	if !validProfile(q.Profile, q.Engine) || !supports(q.Engine, q.Format) || q.TimeoutMs < 250 || q.TimeoutMs > 45000 {
		reject(w, 400, "unsupported_engine_format_or_deadline")
		return
	}
	id, err := randomHex(16)
	if err != nil {
		reject(w, 500, "id_unavailable")
		return
	}
	s.mu.Lock()
	s.purge(time.Now())
	if s.policy == isolatedOnlyPolicy && q.Profile != isolatedProfile {
		s.mu.Unlock()
		reject(w, 403, "isolated_profile_required")
		return
	}
	if s.blocked {
		s.mu.Unlock()
		reject(w, 503, "worker_cleanup_unconfirmed")
		return
	}
	if s.closing || s.ctx.Err() != nil {
		s.mu.Unlock()
		reject(w, 503, "shutting_down")
		return
	}
	if s.active || len(s.jobs) >= jobLimit {
		s.mu.Unlock()
		w.Header().Set("Retry-After", "1")
		reject(w, 429, "capacity_exhausted")
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	view := jobView{Profile: q.Profile, ID: id, State: "running", Engine: q.Engine, Format: q.Format, Created: time.Now().UTC()}
	j := &job{view: view, cancel: cancel}
	s.jobs[id] = j
	s.active = true
	s.wg.Add(1)
	s.mu.Unlock()
	go s.execute(ctx, j, q)
	w.Header().Set("Location", "/v1/jobs/"+id)
	reply(w, 202, view)
}
func (s *fixtureService) execute(ctx context.Context, j *job, q jobRequest) {
	s.executeOptions(ctx, j, options{isolated: q.Profile == isolatedProfile, mode: "fixture", engine: q.Engine, format: q.Format, timeout: time.Duration(q.TimeoutMs) * time.Millisecond})
}
func (s *fixtureService) executeOptions(ctx context.Context, j *job, o options) {
	defer s.wg.Done()
	r, err := s.runner(ctx, o)
	if err == nil && o.mode == "document" && (o.document == nil || !validDocumentReceipt(*o.document, r.Document) || r.Scope != "structured-document-only" || r.Format != o.format || r.State != "rendered") {
		err = errors.New("invalid document receipt")
	}
	if err == nil && o.isolated && !validIsolation(r.Isolation) {
		err = errors.New("invalid isolation receipt")
	}
	var artifact []byte
	if err == nil && o.format != "json" {
		artifact, err = decodeArtifact(o.format, r.Artifact)
		if err == nil && o.mode == "document" && len(artifact) > 2<<20 {
			err = errors.New("document artifact too large")
		}
		if err == nil {
			d := sha256.Sum256(artifact)
			r.SHA256 = hex.EncodeToString(d[:])
			r.Bytes = len(artifact)
		}
	}
	r.Artifact = ""
	r.Output = ""
	s.mu.Lock()
	defer s.mu.Unlock()
	defer j.cancel()
	s.active = false
	now := time.Now().UTC()
	j.view.Finished = &now
	switch {
	case errors.Is(err, errIsolationCleanup):
		s.blocked = true
		j.view.State = "failed"
		j.view.Error = "worker_cleanup_unconfirmed"
	case ctx.Err() != nil:
		j.view.State = "cancelled"
		j.view.Error = "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		j.view.State = "failed"
		j.view.Error = "deadline_exceeded"
	case err != nil:
		j.view.State = "failed"
		j.view.Error = o.mode + "_failed"
	default:
		j.view.State = "succeeded"
		j.view.Result = &r
		j.artifact = artifact
	}
}
func (s *fixtureService) get(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.purge(time.Now())
	j := s.jobs[r.PathValue("id")]
	if j == nil {
		s.mu.Unlock()
		reject(w, 404, "job_not_found")
		return
	}
	v := j.view
	s.mu.Unlock()
	reply(w, 200, v)
}
func (s *fixtureService) cancelOrRemove(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purge(time.Now())
	id := r.PathValue("id")
	j := s.jobs[id]
	if j == nil {
		reject(w, 404, "job_not_found")
		return
	}
	if j.view.Finished == nil {
		j.view.State = "cancelling"
		j.cancel()
		reply(w, 202, j.view)
		return
	}
	delete(s.jobs, id)
	w.WriteHeader(204)
}
func (s *fixtureService) download(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.purge(time.Now())
	j := s.jobs[r.PathValue("id")]
	if j == nil {
		s.mu.Unlock()
		reject(w, 404, "job_not_found")
		return
	}
	if j.view.State != "succeeded" || len(j.artifact) == 0 {
		s.mu.Unlock()
		reject(w, 409, "artifact_unavailable")
		return
	}
	data, format, kind := j.artifact, j.view.Format, j.view.Kind
	s.mu.Unlock()
	ct := "image/png"
	if format == "pdf" {
		ct = "application/pdf"
	}
	w.Header().Set("Content-Type", ct)
	name := "fixture"
	if kind == "document" {
		name = "document"
	}
	w.Header().Set("Content-Disposition", "attachment; filename="+name+"."+format)
	w.WriteHeader(200)
	_, _ = w.Write(data)
}
func (s *fixtureService) close() {
	s.mu.Lock()
	s.closing = true
	for _, j := range s.jobs {
		j.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
}
func serve(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("serve", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	policy := f.String("policy", mixedPolicy, "")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 || (*policy != mixedPolicy && *policy != isolatedOnlyPolicy) {
		return errors.New("usage: gc-headless serve [--policy mixed|isolated-only]")
	}
	if e := recoveryPreflight(); e != nil {
		return e
	}
	// Fresh owner-private directory. No TCP listener and no pre-existing path removal.
	dir, err := os.MkdirTemp("", "gc-headless-service-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	token, err := randomHex(32)
	if err != nil {
		return err
	}
	tokenPath := filepath.Join(dir, "token")
	if err = os.WriteFile(tokenPath, []byte(token), 0600); err != nil {
		return err
	}
	sock := filepath.Join(dir, "api.sock")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		return err
	}
	defer l.Close()
	if err = os.Chmod(sock, 0600); err != nil {
		return err
	}
	s := newService(ctx, token, worker)
	s.policy = *policy
	defer s.close()
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 8192}
	if err = json.NewEncoder(out).Encode(map[string]string{"socket": sock, "tokenFile": tokenPath, "scope": "controlled-local", "policy": *policy}); err != nil {
		return err
	}
	stopped := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if srv.Shutdown(c) != nil {
				_ = srv.Close()
			}
		case <-stopped:
		}
	}()
	err = srv.Serve(l)
	close(stopped)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return fmt.Errorf("local service: %w", err)
}

func (s *fixtureService) overview(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.purge(time.Now())
	rows := make([]jobView, 0, len(s.jobs))
	for _, j := range s.jobs {
		rows = append(rows, j.view)
	}
	active := 0
	if s.active {
		active = 1
	}
	blocked := s.blocked
	accepting := !blocked && !s.closing && s.ctx.Err() == nil && !s.active && len(rows) < jobLimit
	s.mu.Unlock()
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Created.Equal(rows[j].Created) {
			return rows[i].ID < rows[j].ID
		}
		return rows[i].Created.After(rows[j].Created)
	})
	reply(w, 200, map[string]any{"scope": "controlled-local", "policy": s.policy, "blocked": blocked, "active": active, "retained": len(rows), "limit": jobLimit, "accepting": accepting, "jobs": rows})
}
