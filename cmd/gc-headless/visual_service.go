// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"time"

	local "github.com/GoreeCloud/headless/sdk/go/client"
)

var visualJobID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func validVisualRequest(q local.VisualRequest) bool {
	return visualJobID.MatchString(q.BaselineID) && visualJobID.MatchString(q.CandidateID) && q.BaselineID != q.CandidateID && q.MaxChangedBps >= 0 && q.MaxChangedBps <= 10000
}
func parseVisualRequest(w http.ResponseWriter, r *http.Request) (local.VisualRequest, error) {
	var q local.VisualRequest
	ct, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || ct != "application/json" {
		return q, errors.New("JSON required")
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF || !validVisualRequest(q) {
		return q, errors.New("invalid comparison")
	}
	return q, nil
}

// Only completed fixture PNGs, never arbitrary paths, uploads or remote content.
func (s *fixtureService) compareJobs(w http.ResponseWriter, r *http.Request) {
	q, e := parseVisualRequest(w, r)
	if e != nil {
		reject(w, 400, "invalid_visual_request")
		return
	}
	if !s.visualMu.TryLock() {
		reject(w, 429, "visual_comparison_busy")
		return
	}
	defer s.visualMu.Unlock()
	s.mu.Lock()
	s.purge(time.Now())
	a, b := s.jobs[q.BaselineID], s.jobs[q.CandidateID]
	available := func(j *job) bool {
		return j != nil && j.view.Kind != "document" && j.view.State == "succeeded" && j.view.Format == "png" && j.view.Result != nil && len(j.artifact) > 0 && len(j.artifact) <= maxOutput
	}
	if !available(a) || !available(b) {
		s.mu.Unlock()
		reject(w, 409, "completed_png_jobs_required")
		return
	}
	av, bv := a.view, b.view
	x, y := a.artifact, b.artifact // immutable completed artifacts; safe even after record removal
	s.mu.Unlock()
	verify := func(v jobView, b []byte) bool {
		h := sha256.Sum256(b)
		return v.Result.Bytes == len(b) && v.Result.SHA256 == hex.EncodeToString(h[:])
	}
	if !verify(av, x) || !verify(bv, y) {
		reject(w, 409, "artifact_integrity_mismatch")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	// Runtime fixtures have a known viewport; reject any other dimensions before comparison.
	for _, data := range [][]byte{x, y} {
		img, e := visualDecode(data)
		if e != nil || img.Bounds().Dx() != 800 || img.Bounds().Dy() != 600 {
			reject(w, 409, "fixture_dimensions_required")
			return
		}
	}
	receipt, e := compareVisual(ctx, x, y, q.MaxChangedBps)
	if e != nil {
		reject(w, 409, "comparison_failed")
		return
	}
	mask, e := visualDiff(ctx, x, y)
	if e != nil || len(mask) > 256<<10 {
		reject(w, 409, "mask_unavailable")
		return
	}
	digest := sha256.Sum256(mask)
	reply(w, 200, map[string]any{"baselineId": q.BaselineID, "candidateId": q.CandidateID, "receipt": receipt, "mask": base64.StdEncoding.EncodeToString(mask), "maskSha256": hex.EncodeToString(digest[:]), "sameEngineVersion": av.Engine == bv.Engine && av.Result.BrowserVersion == bv.Result.BrowserVersion, "sameProfile": av.Profile == bv.Profile})
}
