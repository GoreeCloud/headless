// SPDX-License-Identifier: Apache-2.0
// Package client provides an owner-local Unix socket client for Headless fixtures.
package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const maxResponse = 4 << 20

type Request struct {
	Profile   string `json:"profile,omitempty"`
	Engine    string `json:"engine"`
	Format    string `json:"format"`
	TimeoutMs int64  `json:"timeoutMs"`
}
type Semantic struct {
	Before string `json:"before"`
	After  string `json:"after"`
}
type TraceEvent struct {
	Stage     string `json:"stage"`
	ElapsedMs int64  `json:"elapsedMs"`
}
type Isolation struct {
	Profile          string `json:"profile"`
	Network          string `json:"network"`
	MemoryBytes      int64  `json:"memoryBytes"`
	TaskLimit        int    `json:"taskLimit"`
	CPUQuotaPercent  int    `json:"cpuQuotaPercent"`
	NoNewPrivileges  bool   `json:"noNewPrivileges"`
	RootReadOnly     bool   `json:"rootReadOnly"`
	HomePrivateTmpfs bool   `json:"homePrivateTmpfs"`
	HomeMasked       bool   `json:"homeMasked"`
	CheckoutHidden   bool   `json:"checkoutHidden"`
	RuntimeReadOnly  bool   `json:"runtimeReadOnly"`
	ScratchWritable  bool   `json:"scratchWritable"`
}
type Result struct {
	Document       *DocumentReceipt `json:"document,omitempty"`
	Scope          string           `json:"scope,omitempty"`
	Isolation      *Isolation       `json:"isolation,omitempty"`
	Semantic       *Semantic        `json:"semantic,omitempty"`
	Trace          []TraceEvent     `json:"trace,omitempty"`
	Engine         string           `json:"engine"`
	BrowserVersion string           `json:"browserVersion"`
	State          string           `json:"state"`
	Before         string           `json:"before"`
	DurationMs     int64            `json:"durationMs"`
	Bytes          int              `json:"bytes"`
	SHA256         string           `json:"sha256"`
}
type WorkflowStep struct {
	ID        string `json:"id"`
	Engine    string `json:"engine"`
	Profile   string `json:"profile"`
	TimeoutMs int64  `json:"timeoutMs"`
}
type WorkflowPlan struct {
	Version int            `json:"version"`
	Policy  string         `json:"policy"`
	Steps   []WorkflowStep `json:"steps"`
}
type WorkflowStepResult struct {
	ID     string  `json:"id"`
	Status string  `json:"status"`
	Result *Result `json:"result,omitempty"`
	Error  string  `json:"error,omitempty"`
}
type WorkflowResult struct {
	Version   int                  `json:"version"`
	Policy    string               `json:"policy"`
	Status    string               `json:"status"`
	Planned   int                  `json:"planned"`
	Completed int                  `json:"completed"`
	Steps     []WorkflowStepResult `json:"steps"`
}
type Job struct {
	Kind     string          `json:"kind,omitempty"`
	Workflow *WorkflowResult `json:"workflow,omitempty"`
	Profile  string          `json:"profile"`
	ID       string          `json:"id"`
	State    string          `json:"state"`
	Engine   string          `json:"engine"`
	Format   string          `json:"format"`
	Created  time.Time       `json:"created"`
	Finished *time.Time      `json:"finished,omitempty"`
	Result   *Result         `json:"result,omitempty"`
	Error    string          `json:"error,omitempty"`
}
type Engine struct {
	Engine  string   `json:"engine"`
	Status  string   `json:"status"`
	Formats []string `json:"formats"`
}
type Overview struct {
	Policy    string `json:"policy"`
	Blocked   bool   `json:"blocked"`
	Scope     string `json:"scope"`
	Active    int    `json:"active"`
	Retained  int    `json:"retained"`
	Limit     int    `json:"limit"`
	Accepting bool   `json:"accepting"`
	Jobs      []Job  `json:"jobs"`
}
type Client struct {
	http  *http.Client
	token string
}

func ownerMode(info os.FileInfo, mode os.FileMode) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Geteuid()) && info.Mode() == mode
}
func privatePath(path string, mode os.FileMode) error {
	i, e := os.Lstat(path)
	if e != nil || !ownerMode(i, mode) {
		return errors.New("unsafe runtime path or permissions")
	}
	return nil
}

// Open trusts only an explicitly selected runtime directory owned by the current UID.
// Same-UID processes and trusted parent paths remain within the trust boundary.
func Open(dir string) (*Client, error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New("runtime directory must be absolute")
	}
	dir = filepath.Clean(dir)
	if e := privatePath(dir, os.ModeDir|0700); e != nil {
		return nil, e
	}
	sock := filepath.Join(dir, "api.sock")
	if e := privatePath(sock, os.ModeSocket|0600); e != nil {
		return nil, e
	}
	tokenPath := filepath.Join(dir, "token")
	fd, e := syscall.Open(tokenPath, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if e != nil {
		return nil, errors.New("cannot read owner token")
	}
	f := os.NewFile(uintptr(fd), "token")
	defer f.Close()
	i, e := f.Stat()
	if e != nil || !ownerMode(i, 0600) || i.Size() != 64 {
		return nil, errors.New("unsafe token file")
	}
	b, e := io.ReadAll(io.LimitReader(f, 65))
	if e != nil || len(b) != 64 {
		return nil, errors.New("invalid token")
	}
	if _, e = hex.DecodeString(string(b)); e != nil {
		return nil, errors.New("invalid token")
	}
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		if e := privatePath(sock, os.ModeSocket|0600); e != nil {
			return nil, e
		}
		return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "unix", sock)
	}, ResponseHeaderTimeout: 5 * time.Second}
	return &Client{http: &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, token: string(b)}, nil
}
func (c *Client) call(ctx context.Context, method, route string, body any, allowed ...int) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return nil, e
		}
		reader = bytes.NewReader(b)
	}
	r, e := http.NewRequestWithContext(ctx, method, "http://localhost"+route, reader)
	if e != nil {
		return nil, e
	}
	r.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	resp, e := c.http.Do(r)
	if e != nil {
		return nil, errors.New("local API request failed")
	}
	defer resp.Body.Close()
	data, e := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if e != nil || len(data) > maxResponse {
		return nil, errors.New("API response exceeds limit or cannot be read")
	}
	for _, status := range allowed {
		if resp.StatusCode == status {
			return data, nil
		}
	}
	return nil, fmt.Errorf("local API returned HTTP %d", resp.StatusCode)
}
func getJSON[T any](ctx context.Context, c *Client, method, route string, body any, status int) (T, error) {
	var v T
	b, e := c.call(ctx, method, route, body, status)
	if e != nil {
		return v, e
	}
	e = json.Unmarshal(b, &v)
	return v, e
}
func validID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, e := hex.DecodeString(id)
	return e == nil
}
func (c *Client) Health(ctx context.Context) (map[string]string, error) {
	return getJSON[map[string]string](ctx, c, "GET", "/v1/health", nil, 200)
}
func (c *Client) Engines(ctx context.Context) ([]Engine, error) {
	return getJSON[[]Engine](ctx, c, "GET", "/v1/engines", nil, 200)
}
func (c *Client) Overview(ctx context.Context) (Overview, error) {
	return getJSON[Overview](ctx, c, "GET", "/v1/overview", nil, 200)
}
func (c *Client) Submit(ctx context.Context, q Request) (Job, error) {
	return getJSON[Job](ctx, c, "POST", "/v1/jobs", q, 202)
}
func (c *Client) Job(ctx context.Context, id string) (Job, error) {
	if !validID(id) {
		return Job{}, errors.New("invalid job ID")
	}
	return getJSON[Job](ctx, c, "GET", "/v1/jobs/"+id, nil, 200)
}
func (c *Client) Delete(ctx context.Context, id string) error {
	if !validID(id) {
		return errors.New("invalid job ID")
	}
	_, e := c.call(ctx, "DELETE", "/v1/jobs/"+id, nil, 202, 204)
	return e
}
func (c *Client) Artifact(ctx context.Context, id string) (Job, []byte, error) {
	j, e := c.Job(ctx, id)
	if e != nil {
		return j, nil, e
	}
	if j.ID != id || j.State != "succeeded" || j.Result == nil || (j.Format != "png" && j.Format != "pdf") {
		return j, nil, errors.New("artifact unavailable")
	}
	b, e := c.call(ctx, "GET", "/v1/jobs/"+id+"/artifact", nil, 200)
	if e != nil {
		return j, nil, e
	}
	sum := sha256.Sum256(b)
	if len(b) != j.Result.Bytes || hex.EncodeToString(sum[:]) != j.Result.SHA256 {
		return j, nil, errors.New("artifact integrity mismatch")
	}
	return j, b, nil
}

func (c *Client) SubmitWorkflow(ctx context.Context, p WorkflowPlan) (Job, error) {
	return getJSON[Job](ctx, c, "POST", "/v1/workflows", p, 202)
}

// VisualGuard compares only two retained, completed PNG jobs.
type VisualRequest struct {
	BaselineID    string `json:"baselineId"`
	CandidateID   string `json:"candidateId"`
	MaxChangedBps int    `json:"maxChangedBps"`
}
type VisualBounds struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}
type VisualReceipt struct {
	Version         int           `json:"version"`
	Status          string        `json:"status"`
	Width           int           `json:"width"`
	Height          int           `json:"height"`
	Pixels          int           `json:"pixels"`
	ChangedPixels   int           `json:"changedPixels"`
	ChangedPercent  float64       `json:"changedPercent"`
	MaxChangedBps   int           `json:"maxChangedBps"`
	BaselineSHA256  string        `json:"baselineSha256"`
	CandidateSHA256 string        `json:"candidateSha256"`
	Bounds          *VisualBounds `json:"bounds,omitempty"`
}
type VisualResult struct {
	BaselineID        string        `json:"baselineId"`
	CandidateID       string        `json:"candidateId"`
	Receipt           VisualReceipt `json:"receipt"`
	Mask              string        `json:"mask"`
	MaskSHA256        string        `json:"maskSha256"`
	SameEngineVersion bool          `json:"sameEngineVersion"`
	SameProfile       bool          `json:"sameProfile"`
}

func (c *Client) CompareVisual(ctx context.Context, q VisualRequest) (VisualResult, error) {
	if !validID(q.BaselineID) || !validID(q.CandidateID) || q.BaselineID == q.CandidateID || q.MaxChangedBps < 0 || q.MaxChangedBps > 10000 {
		return VisualResult{}, errors.New("invalid visual request")
	}
	v, e := getJSON[VisualResult](ctx, c, "POST", "/v1/visual/compare", q, 200)
	if e != nil {
		return v, e
	}
	mask, e := base64.StdEncoding.DecodeString(v.Mask)
	if e != nil || len(mask) == 0 || len(mask) > 256<<10 || !bytes.HasPrefix(mask, []byte{137, 80, 78, 71, 13, 10, 26, 10}) {
		return VisualResult{}, errors.New("invalid visual mask")
	}
	digest := sha256.Sum256(mask)
	if v.BaselineID != q.BaselineID || v.CandidateID != q.CandidateID || v.Receipt.MaxChangedBps != q.MaxChangedBps || hex.EncodeToString(digest[:]) != v.MaskSHA256 {
		return VisualResult{}, errors.New("visual receipt integrity mismatch")
	}
	return v, nil
}

// Library operations are owner-local and do not accept arbitrary file paths.
type LibraryInfo struct {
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
type LibraryRequest struct {
	Action        string        `json:"action"`
	Kind          string        `json:"kind,omitempty"`
	Name          string        `json:"name"`
	SHA256        string        `json:"sha256,omitempty"`
	Plan          *WorkflowPlan `json:"plan,omitempty"`
	JobID         string        `json:"jobId,omitempty"`
	MaxChangedBps int           `json:"maxChangedBps,omitempty"`
}
type LibraryResult struct {
	Record          *LibraryInfo   `json:"record,omitempty"`
	Plan            *WorkflowPlan  `json:"plan,omitempty"`
	Job             *Job           `json:"job,omitempty"`
	Status          string         `json:"status,omitempty"`
	Visual          *VisualReceipt `json:"visual,omitempty"`
	SemanticChanged bool           `json:"semanticChanged,omitempty"`
}

func (c *Client) Library(ctx context.Context) ([]LibraryInfo, error) {
	return getJSON[[]LibraryInfo](ctx, c, "GET", "/v1/library", nil, 200)
}
func (c *Client) LibraryAction(ctx context.Context, q LibraryRequest) (LibraryResult, error) {
	return getJSON[LibraryResult](ctx, c, "POST", "/v1/library", q, 200)
}

// Schedule management never starts a background process or sends notifications.
type ScheduleRequest struct {
	Action          string `json:"action"`
	Name            string `json:"name"`
	Baseline        string `json:"baseline,omitempty"`
	IntervalSeconds int    `json:"intervalSeconds,omitempty"`
	MaxChangedBps   int    `json:"maxChangedBps,omitempty"`
}
type ScheduleCheck struct {
	At              time.Time      `json:"at"`
	Status          string         `json:"status"`
	Visual          *VisualReceipt `json:"visual,omitempty"`
	SemanticChanged bool           `json:"semanticChanged,omitempty"`
	EventID         string         `json:"eventId,omitempty"`
	Event           string         `json:"event,omitempty"`
}
type PendingEvent struct {
	ID    string `json:"id"`
	Event string `json:"event"`
	Topic string `json:"topic,omitempty"`
}
type AcceptedEvent struct {
	ID     string    `json:"id"`
	Topic  string    `json:"topic"`
	Cursor int64     `json:"cursor"`
	At     time.Time `json:"at"`
}
type ScheduleState struct {
	Outbox          []PendingEvent  `json:"outbox,omitempty"`
	Accepted        []AcceptedEvent `json:"accepted,omitempty"`
	Paused          bool            `json:"paused"`
	Version         int             `json:"version"`
	Baseline        string          `json:"baseline"`
	BaselineSHA256  string          `json:"baselineSha256"`
	IntervalSeconds int             `json:"intervalSeconds"`
	MaxChangedBps   int             `json:"maxChangedBps"`
	NextDue         time.Time       `json:"nextDue"`
	Episode         bool            `json:"episode"`
	History         []ScheduleCheck `json:"history"`
}
type Schedule struct {
	Name  string        `json:"name"`
	State ScheduleState `json:"state"`
}

func (c *Client) Schedules(ctx context.Context) ([]Schedule, error) {
	return getJSON[[]Schedule](ctx, c, "GET", "/v1/schedules", nil, 200)
}
func (c *Client) ScheduleAction(ctx context.Context, q ScheduleRequest) (ScheduleState, error) {
	return getJSON[ScheduleState](ctx, c, "POST", "/v1/schedules", q, 200)
}

// Session inventory contains only unverified visible envelope metadata.
type SessionInfo struct {
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
	Name      string     `json:"name"`
	Created   time.Time  `json:"created"`
	SHA256    string     `json:"sha256"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

func (c *Client) Sessions(ctx context.Context) ([]SessionInfo, error) {
	return getJSON[[]SessionInfo](ctx, c, "GET", "/v1/sessions", nil, 200)
}

type Document struct {
	Version    int      `json:"version"`
	Title      string   `json:"title"`
	Paragraphs []string `json:"paragraphs"`
}
type DocumentReceipt struct {
	InputSHA256    string `json:"inputSha256"`
	TextSHA256     string `json:"textSha256"`
	Paragraphs     int    `json:"paragraphs"`
	ScriptDisabled bool   `json:"scriptDisabled"`
	NetworkDenied  bool   `json:"networkDenied"`
}

func (c *Client) SubmitDocument(ctx context.Context, format string, d Document) (Job, error) {
	if format != "png" && format != "pdf" {
		return Job{}, errors.New("invalid document format")
	}
	return getJSON[Job](ctx, c, "POST", "/v1/documents/"+format, d, 202)
}
