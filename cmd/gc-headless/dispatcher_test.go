// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestDispatchOrder(t *testing.T) {
	now := time.Now()
	rows := []scheduleSummary{{Name: "late", State: monitorState{NextDue: now.Add(time.Hour)}}, {Name: "paused", State: monitorState{NextDue: now.Add(-time.Hour), Paused: true}}, {Name: "beta", State: monitorState{NextDue: now}}, {Name: "alpha", State: monitorState{NextDue: now}}, {Name: "first", State: monitorState{NextDue: now.Add(-time.Minute)}}}
	due := dueSchedules(rows, now)
	if len(due) != 3 || due[0].Name != "first" || due[1].Name != "alpha" || due[2].Name != "beta" {
		t.Fatal(due)
	}
}
func TestDurableOutbox(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	v := monitorState{Version: 1, Baseline: "reference", BaselineSHA256: strings.Repeat("a", 64), IntervalSeconds: 60, NextDue: time.Now(), History: []monitorCheck{}}
	now := time.Now()
	v.start(now)
	if e := v.finish("changed", &visualReceipt{Status: "changed"}, false); e != nil {
		t.Fatal(e)
	}
	key := "headless-" + v.Outbox[0].ID
	for i := 0; i < 40; i++ {
		v.start(now.Add(time.Duration(i+1) * time.Minute))
		if e := v.finish("changed", &visualReceipt{Status: "changed"}, false); e != nil {
			t.Fatal(e)
		}
	}
	if len(v.History) != 32 || len(v.Outbox) != 1 || "headless-"+v.Outbox[0].ID != key {
		t.Fatal("pending event lost")
	}
	s, e := openMonitorNamed("test")
	if e != nil {
		t.Fatal(e)
	}
	if e = s.write(v, true); e != nil {
		t.Fatal(e)
	}
	calls := 0
	fail := func(_ context.Context, ev monitorEvent) (int64, error) {
		calls++
		if ev.ID != key || ev.Message.Topic != "test" {
			t.Fatal(ev)
		}
		return 0, errors.New("uncertain")
	}
	if _, e = deliverPending(context.Background(), s, &v, key, "test", fail); e == nil {
		t.Fatal("failure accepted")
	}
	s.close()
	s, e = openMonitorNamed("test")
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	v, e = s.read()
	if e != nil || len(v.Outbox) != 1 || v.Outbox[0].Topic != "test" {
		t.Fatal(v, e)
	}
	if _, e = deliverPending(context.Background(), s, &v, key, "other", fail); e == nil || calls != 1 {
		t.Fatal("topic changed")
	}
	accept := func(_ context.Context, ev monitorEvent) (int64, error) {
		calls++
		if ev.ID != key || ev.Message.Topic != "test" {
			t.Fatal(ev)
		}
		return 17, nil
	}
	if c, e := deliverPending(context.Background(), s, &v, key, "test", accept); e != nil || c != 17 {
		t.Fatal(c, e)
	}
	v, e = s.read()
	if e != nil || len(v.Outbox) != 0 || len(v.Accepted) != 1 || v.Accepted[0].Cursor != 17 {
		t.Fatal(v, e)
	}
	if _, e = deliverPending(context.Background(), s, &v, key, "test", accept); e == nil || calls != 2 {
		t.Fatal("accepted event resent")
	}
	for i := 0; i < outboxLimit; i++ {
		v.Outbox = append(v.Outbox, pendingEvent{ID: fmt.Sprintf("%032x", i+1), Event: "changed"})
	}
	if e = s.write(v, false); e != nil {
		t.Fatal(e)
	}
	v.start(now.Add(time.Hour))
	if e = v.finish("passed", &visualReceipt{Status: "passed"}, false); e == nil {
		t.Fatal("overflow accepted")
	}
}
