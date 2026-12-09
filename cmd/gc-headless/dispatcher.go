// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sort"
	"time"
)

// Snapshot under the monitor lock; each actual check revalidates its own state.
func scheduleSnapshot() ([]scheduleSummary, error) {
	s, e := openMonitor()
	if e != nil {
		return nil, e
	}
	defer s.close()
	names, e := s.names()
	if e != nil {
		return nil, e
	}
	rows := []scheduleSummary{}
	for _, name := range append([]string{""}, names...) {
		s.name = name
		v, e := s.read()
		if name == "" && errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil {
			return nil, e
		}
		rows = append(rows, scheduleSummary{Name: name, State: v})
	}
	return rows, nil
}
func dueSchedules(rows []scheduleSummary, now time.Time) []scheduleSummary {
	due := []scheduleSummary{}
	for _, r := range rows {
		if !r.State.Paused && !now.Before(r.State.NextDue) {
			due = append(due, r)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		if due[i].State.NextDue.Equal(due[j].State.NextDue) {
			return due[i].Name < due[j].Name
		}
		return due[i].State.NextDue.Before(due[j].State.NextDue)
	})
	return due
}
func dispatchCycle(ctx context.Context, out io.Writer) error {
	rows, e := scheduleSnapshot()
	if e != nil {
		return e
	}
	due := dueSchedules(rows, time.Now().UTC())
	for _, r := range due {
		if e = ctx.Err(); e != nil {
			return e
		}
		var b bytes.Buffer
		_, e = monitorTickNamed(ctx, time.Now().UTC(), &b, r.Name)
		if b.Len() > 0 {
			if err := json.NewEncoder(out).Encode(map[string]any{"schedule": r.Name, "check": json.RawMessage(b.Bytes())}); err != nil {
				return err
			}
		}
		if e != nil {
			return e
		}
	}
	if len(due) == 0 {
		return json.NewEncoder(out).Encode(map[string]string{"status": "no_due_schedules"})
	}
	return nil
}
func dispatchRun(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 1 || (args[0] != "once" && args[0] != "run") {
		return errors.New("usage: monitor dispatch once|run")
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		if e := dispatchCycle(ctx, out); e != nil {
			return e
		}
		if args[0] == "once" {
			return nil
		}
		timer := time.NewTimer(5 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}
