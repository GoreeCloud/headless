// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"
)

type notifyMessage struct {
	Topic    string `json:"topic"`
	Source   string `json:"source"`
	Title    string `json:"title"`
	Body     string `json:"message"`
	Priority int    `json:"priority"`
}
type monitorEvent struct {
	ID      string        `json:"idempotencyKey"`
	Event   string        `json:"event"`
	Message notifyMessage `json:"payload"`
}

func monitorEvents(v monitorState, topic string) []monitorEvent {
	rows := []monitorEvent{}
	for _, r := range v.History {
		if r.EventID == "" {
			continue
		}
		title, body, priority := "Headless change detected", "An isolated fixture differs from its saved reference.", 3
		if r.Event == "recovered" {
			title = "Headless reference restored"
			body = "An isolated fixture is within its saved reference threshold."
			priority = 2
		}
		// No baseline name, path, screenshot, hash, semantic content or device identity.
		rows = append(rows, monitorEvent{ID: "headless-" + r.EventID, Event: r.Event, Message: notifyMessage{Topic: topic, Source: "headless", Title: title, Body: body, Priority: priority}})
	}
	return rows
}
func monitorExport(args []string, out io.Writer) error { return monitorExportNamed(args, out, "") }
func monitorExportNamed(args []string, out io.Writer, name string) error {
	if len(args) != 1 || !stepID.MatchString(args[0]) {
		return errors.New("usage: gc-headless monitor events TOPIC")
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
	return json.NewEncoder(out).Encode(monitorEvents(v, args[0]))
}

// Explicit publisher only. The foreground scheduler never sends network requests.
func publishMonitorEvent(ctx context.Context, endpoint, token string, event monitorEvent) (int64, error) {
	body, e := json.Marshal(event.Message)
	if e != nil {
		return 0, e
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if e != nil {
		return 0, errors.New("invalid Notify request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Idempotency-Key", event.ID)
	transport := &http.Transport{DisableKeepAlives: true, DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		return 0, errors.New("Notify acceptance unconfirmed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 && resp.StatusCode != 201 {
		return 0, fmt.Errorf("Notify rejected event (HTTP %d)", resp.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, 8193))
	if e != nil || len(b) > 8192 {
		return 0, errors.New("Notify receipt unconfirmed")
	}
	var result struct {
		notifyMessage
		Cursor    int64  `json:"cursor"`
		CreatedAt string `json:"created_at"`
	}
	if json.Unmarshal(b, &result) != nil || result.notifyMessage != event.Message || result.Cursor < 1 || result.CreatedAt == "" {
		return 0, errors.New("Notify receipt unconfirmed")
	}
	return result.Cursor, nil
}
func monitorPublish(ctx context.Context, args []string, out io.Writer) error {
	return monitorPublishNamed(ctx, args, out, "")
}
func monitorPublishNamed(ctx context.Context, args []string, out io.Writer, name string) error {
	if len(args) != 3 || !strings.HasPrefix(args[0], "headless-") || !visualJobID.MatchString(strings.TrimPrefix(args[0], "headless-")) || !stepID.MatchString(args[1]) {
		return errors.New("usage: gc-headless monitor publish EVENT_KEY TOPIC TOKEN_FILE")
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
	// Legacy history-only events remain explicitly publishable; new events use the durable outbox.
	var legacy *monitorEvent
	for _, r := range v.History {
		if !r.Queued && "headless-"+r.EventID == args[0] {
			legacyEvent := monitorEvents(monitorState{History: []monitorCheck{r}}, args[1])[0]
			legacy = &legacyEvent
			break
		}
	}
	f, e := privateFile(args[2], syscall.O_RDONLY)
	if e != nil {
		return errors.New("unsafe publisher token file")
	}
	raw, e := io.ReadAll(io.LimitReader(f, 129))
	f.Close()
	token := strings.TrimSpace(string(raw))
	if e != nil || len(raw) > 128 || len(token) != 64 {
		return errors.New("invalid publisher token")
	}
	if _, e = hex.DecodeString(token); e != nil {
		return errors.New("invalid publisher token")
	}
	send := func(ctx context.Context, event monitorEvent) (int64, error) {
		return publishMonitorEvent(ctx, "http://127.0.0.1:17871/api/v1/notifications", token, event)
	}
	var cursor int64
	if legacy != nil {
		cursor, e = send(ctx, *legacy)
	} else {
		cursor, e = deliverPending(ctx, s, &v, args[0], args[1], send)
	}

	if e != nil {
		return e
	}
	return json.NewEncoder(out).Encode(map[string]any{"status": "accepted", "eventKey": args[0], "cursor": cursor})
}
