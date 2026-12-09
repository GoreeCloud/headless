// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"io"
	"mime"
	"net/http"
	"time"
)

// Documents share fixture admission, cancellation, recovery and retention.
func parseDocumentRequest(w http.ResponseWriter, r *http.Request) (renderDocument, error) {
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, documentMax))
	if e != nil {
		return renderDocument{}, e
	}
	return decodeDocument(raw)
}
func (s *fixtureService) createDocument(w http.ResponseWriter, r *http.Request) {
	ct, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || ct != "application/json" {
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
	id, e := randomHex(16)
	if e != nil {
		reject(w, 500, "id_unavailable")
		return
	}
	s.mu.Lock()
	s.purge(time.Now())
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
	view := jobView{Kind: "document", ID: id, State: "running", Engine: "chromium", Format: format, Profile: isolatedProfile, Created: time.Now().UTC()}
	j := &job{view: view, cancel: cancel}
	s.jobs[id] = j
	s.active = true
	s.wg.Add(1)
	s.mu.Unlock()
	go s.executeOptions(ctx, j, options{mode: "document", engine: "chromium", format: format, isolated: true, timeout: maxTimeout, document: &d})
	w.Header().Set("Location", "/v1/jobs/"+id)
	reply(w, 202, view)
}
