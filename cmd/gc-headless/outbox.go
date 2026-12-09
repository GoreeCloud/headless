// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

const outboxLimit = 64

type pendingEvent struct {
	ID    string `json:"id"`
	Event string `json:"event"`
	Topic string `json:"topic,omitempty"`
}
type acceptedEvent struct {
	ID     string    `json:"id"`
	Topic  string    `json:"topic"`
	Cursor int64     `json:"cursor"`
	At     time.Time `json:"at"`
}

func validOutbox(v monitorState) bool {
	if len(v.Outbox) > outboxLimit || len(v.Accepted) > 32 {
		return false
	}
	seen := map[string]bool{}
	for _, p := range v.Outbox {
		if !visualJobID.MatchString(p.ID) || seen[p.ID] || (p.Event != "changed" && p.Event != "recovered") || (p.Topic != "" && !stepID.MatchString(p.Topic)) {
			return false
		}
		seen[p.ID] = true
	}
	for _, p := range v.Accepted {
		if !visualJobID.MatchString(p.ID) || seen[p.ID] || !stepID.MatchString(p.Topic) || p.Cursor < 1 || p.At.IsZero() {
			return false
		}
		seen[p.ID] = true
	}
	return true
}
func monitorOutbox(name string, args []string, out io.Writer) error {
	if len(args) != 0 {
		return errors.New("usage: monitor outbox")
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
	rows := v.Outbox
	if rows == nil {
		rows = []pendingEvent{}
	}
	accepted := v.Accepted
	if accepted == nil {
		accepted = []acceptedEvent{}
	}
	return json.NewEncoder(out).Encode(map[string]any{"pending": rows, "accepted": accepted, "capacity": outboxLimit})
}

type eventSender func(context.Context, monitorEvent) (int64, error)

// Persist the destination before sending. Never retire an event without a verified acceptance.
func deliverPending(ctx context.Context, s *monitorStore, v *monitorState, key, topic string, send eventSender) (int64, error) {
	id := strings.TrimPrefix(key, "headless-")
	for i, p := range v.Outbox {
		if p.ID != id {
			continue
		}
		if p.Topic != "" && p.Topic != topic {
			return 0, errors.New("event topic already pinned")
		}
		v.Outbox[i].Topic = topic
		if e := s.write(*v, false); e != nil {
			return 0, e
		}
		event := monitorEvents(monitorState{History: []monitorCheck{{EventID: id, Event: p.Event}}}, topic)[0]
		cursor, e := send(ctx, event)
		if e != nil {
			return 0, e
		}
		if cursor < 1 {
			return 0, errors.New("invalid acceptance cursor")
		}
		v.Outbox = append(v.Outbox[:i], v.Outbox[i+1:]...)
		v.Accepted = append(v.Accepted, acceptedEvent{ID: id, Topic: topic, Cursor: cursor, At: time.Now().UTC()})
		if len(v.Accepted) > 32 {
			v.Accepted = v.Accepted[len(v.Accepted)-32:]
		}
		if e = s.write(*v, false); e != nil {
			return 0, errors.New("acceptance recorded remotely; local confirmation uncertain")
		}
		return cursor, nil
	}
	return 0, errors.New("event not pending")
}
