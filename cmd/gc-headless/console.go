// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	local "github.com/GoreeCloud/headless/sdk/go/client"
)

type consoleAPI interface {
	SubmitDocument(context.Context, string, local.Document) (local.Job, error)
	Sessions(context.Context) ([]local.SessionInfo, error)
	Schedules(context.Context) ([]local.Schedule, error)
	ScheduleAction(context.Context, local.ScheduleRequest) (local.ScheduleState, error)
	Library(context.Context) ([]local.LibraryInfo, error)
	LibraryAction(context.Context, local.LibraryRequest) (local.LibraryResult, error)
	CompareVisual(context.Context, local.VisualRequest) (local.VisualResult, error)
	Overview(context.Context) (local.Overview, error)
	Engines(context.Context) ([]local.Engine, error)
	Submit(context.Context, local.Request) (local.Job, error)
	SubmitWorkflow(context.Context, local.WorkflowPlan) (local.Job, error)
	Delete(context.Context, string) error
	Artifact(context.Context, string) (local.Job, []byte, error)
}

func consoleHandler(c consoleAPI, host, token string, assets map[string][]byte) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(assets["index.html"])
	})
	for _, name := range []string{"app.js", "app.css"} {
		name := name
		mux.HandleFunc("GET /"+name, func(w http.ResponseWriter, r *http.Request) {
			ct := "text/javascript; charset=utf-8"
			if name == "app.css" {
				ct = "text/css; charset=utf-8"
			}
			w.Header().Set("Content-Type", ct)
			_, _ = w.Write(assets[name])
		})
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /console/overview", func(w http.ResponseWriter, r *http.Request) {
		v, e := c.Overview(r.Context())
		if e != nil {
			reject(w, 502, "service_unavailable")
			return
		}
		reply(w, 200, v)
	})
	api.HandleFunc("GET /console/engines", func(w http.ResponseWriter, r *http.Request) {
		v, e := c.Engines(r.Context())
		if e != nil {
			reject(w, 502, "service_unavailable")
			return
		}
		reply(w, 200, v)
	})
	api.HandleFunc("POST /console/jobs", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" {
			reject(w, 415, "json_required")
			return
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		var q local.Request
		if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF || !validProfile(normalizeProfile(q.Profile), q.Engine) || !supports(q.Engine, q.Format) || q.TimeoutMs < 250 || q.TimeoutMs > 45000 {
			reject(w, 400, "invalid_fixture")
			return
		}
		v, e := c.Submit(r.Context(), q)
		if e != nil {
			reject(w, 409, "submission_rejected")
			return
		}
		reply(w, 202, v)
	})
	api.HandleFunc("POST /console/documents/{format}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" {
			reject(w, 415, "json_required")
			return
		}
		format := r.PathValue("format")
		if format != "png" && format != "pdf" {
			reject(w, 400, "invalid_document_format")
			return
		}
		d, e := parseDocumentRequest(w, r)
		if e != nil {
			reject(w, 400, "invalid_document")
			return
		}
		v, e := c.SubmitDocument(r.Context(), format, local.Document{Version: d.Version, Title: d.Title, Paragraphs: d.Paragraphs})
		if e != nil {
			reject(w, 409, "submission_rejected")
			return
		}
		reply(w, 202, v)
	})
	api.HandleFunc("POST /console/workflows", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" {
			reject(w, 415, "json_required")
			return
		}
		p, e := decodeWorkflow(http.MaxBytesReader(w, r.Body, workflowMaxBytes))
		if e != nil {
			reject(w, 400, "invalid_workflow")
			return
		}
		plan := local.WorkflowPlan{Version: p.Version, Policy: p.Policy}
		for _, st := range p.Steps {
			plan.Steps = append(plan.Steps, local.WorkflowStep{ID: st.ID, Engine: st.Engine, Profile: st.Profile, TimeoutMs: st.TimeoutMs})
		}
		v, e := c.SubmitWorkflow(r.Context(), plan)
		if e != nil {
			reject(w, 409, "submission_rejected")
			return
		}
		reply(w, 202, v)
	})
	api.HandleFunc("GET /console/sessions", func(w http.ResponseWriter, r *http.Request) {
		v, e := c.Sessions(r.Context())
		if e != nil {
			reject(w, 409, "session_inventory_unavailable")
			return
		}
		reply(w, 200, v)
	})
	api.HandleFunc("GET /console/schedules", func(w http.ResponseWriter, r *http.Request) {
		v, e := c.Schedules(r.Context())
		if e != nil {
			reject(w, 409, "monitor_unavailable")
			return
		}
		reply(w, 200, v)
	})
	api.HandleFunc("POST /console/schedules", func(w http.ResponseWriter, r *http.Request) {
		q, e := parseScheduleRequest(w, r)
		if e != nil {
			reject(w, 400, "invalid_schedule_request")
			return
		}
		v, e := c.ScheduleAction(r.Context(), q)
		if e != nil {
			reject(w, 409, "schedule_operation_rejected")
			return
		}
		reply(w, 200, v)
	})
	api.HandleFunc("GET /console/library", func(w http.ResponseWriter, r *http.Request) {
		v, e := c.Library(r.Context())
		if e != nil {
			reject(w, 409, "library_unavailable")
			return
		}
		reply(w, 200, v)
	})
	api.HandleFunc("POST /console/library", func(w http.ResponseWriter, r *http.Request) {
		q, e := parseLibraryRequest(w, r)
		if e != nil {
			reject(w, 400, "invalid_library_request")
			return
		}
		v, e := c.LibraryAction(r.Context(), q)
		if e != nil {
			reject(w, 409, "library_operation_rejected")
			return
		}
		reply(w, 200, v)
	})
	api.HandleFunc("POST /console/visual/compare", func(w http.ResponseWriter, r *http.Request) {
		q, e := parseVisualRequest(w, r)
		if e != nil {
			reject(w, 400, "invalid_visual_request")
			return
		}
		v, e := c.CompareVisual(r.Context(), q)
		if e != nil {
			reject(w, 409, "comparison_rejected")
			return
		}
		reply(w, 200, v)
	})
	api.HandleFunc("DELETE /console/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if e := c.Delete(r.Context(), r.PathValue("id")); e != nil {
			reject(w, 409, "operation_rejected")
			return
		}
		w.WriteHeader(204)
	})
	api.HandleFunc("GET /console/jobs/{id}/artifact", func(w http.ResponseWriter, r *http.Request) {
		j, b, e := c.Artifact(r.Context(), r.PathValue("id"))
		if e != nil {
			reject(w, 409, "artifact_unavailable")
			return
		}
		if j.Format != "png" && j.Format != "pdf" {
			reject(w, 409, "unsupported_artifact")
			return
		}
		ct := "image/png"
		if j.Format == "pdf" {
			ct = "application/pdf"
		}
		w.Header().Set("Content-Type", ct)
		name := "fixture"
		if j.Kind == "document" {
			name = "document"
		}
		w.Header().Set("Content-Disposition", "attachment; filename="+name+"."+j.Format)
		_, _ = w.Write(b)
	})
	mux.Handle("/console/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Values("Authorization")
		if len(h) != 1 || subtle.ConstantTimeCompare([]byte(h[0]), []byte("Bearer "+token)) != 1 {
			reject(w, 401, "unauthorized")
			return
		}
		if r.Method != "GET" && r.Header.Get("Origin") != "http://"+host {
			reject(w, 403, "origin_required")
			return
		}
		api.ServeHTTP(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' blob:; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		origin := r.Header.Get("Origin")
		if r.Host != host || (origin != "" && origin != "http://"+host) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			reject(w, 403, "local_console_required")
			return
		}
		mux.ServeHTTP(w, r)
	})
}
func consoleRun(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("console", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	dir := f.String("runtime", "", "")
	if e := f.Parse(args); e != nil {
		return e
	}
	if *dir == "" || f.NArg() != 0 {
		return errors.New("usage: gc-headless console --runtime DIR")
	}
	c, e := local.Open(*dir)
	if e != nil {
		return e
	}
	if _, e = c.Health(ctx); e != nil {
		return e
	}
	assets := map[string][]byte{}
	for _, n := range []string{"index.html", "app.js", "app.css"} {
		p := filepath.Join("web", "dist", n)
		st, e := os.Stat(p)
		if e != nil || !st.Mode().IsRegular() || st.Size() > 4<<20 {
			return errors.New("build console assets from trusted checkout first: npm run build:console")
		}
		b, e := os.ReadFile(p)
		if e != nil {
			return e
		}
		assets[n] = b
	}
	temp, e := os.MkdirTemp("", "gc-headless-console-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(temp)
	token, e := randomHex(32)
	if e != nil {
		return e
	}
	file := filepath.Join(temp, "pairing-token")
	if e = os.WriteFile(file, []byte(token), 0600); e != nil {
		return e
	}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return e
	}
	defer l.Close()
	host := l.Addr().String()
	srv := &http.Server{Handler: consoleHandler(c, host, token, assets), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 8192}
	if e = json.NewEncoder(out).Encode(map[string]string{"url": "http://" + host, "pairingFile": file, "scope": "owner-local-console"}); e != nil {
		return e
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if srv.Shutdown(c) != nil {
				_ = srv.Close()
			}
		case <-done:
		}
	}()
	e = srv.Serve(l)
	close(done)
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return fmt.Errorf("console: %w", e)
}
