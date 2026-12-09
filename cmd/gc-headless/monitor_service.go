// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	local "github.com/GoreeCloud/headless/sdk/go/client"
	"io"
	"net/http"
	"strconv"
)

func parseScheduleRequest(w http.ResponseWriter, r *http.Request) (local.ScheduleRequest, error) {
	var q local.ScheduleRequest
	if r.Header.Get("Content-Type") != "application/json" {
		return q, errors.New("JSON required")
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF || !stepID.MatchString(q.Name) {
		return q, errors.New("invalid schedule request")
	}
	switch q.Action {
	case "configure":
		if !validLibraryKey("baseline", q.Baseline) || q.IntervalSeconds < 60 || q.IntervalSeconds > 86400 || q.MaxChangedBps < 0 || q.MaxChangedBps > 10000 {
			return q, errors.New("invalid configuration")
		}
	case "interval":
		if q.Baseline != "" || q.IntervalSeconds < 60 || q.IntervalSeconds > 86400 || q.MaxChangedBps != 0 {
			return q, errors.New("invalid interval")
		}
	case "pause", "resume":
		if q.Baseline != "" || q.IntervalSeconds != 0 || q.MaxChangedBps != 0 {
			return q, errors.New("unexpected fields")
		}
	default:
		return q, errors.New("unsupported schedule action")
	}
	return q, nil
}
func listSchedules(w http.ResponseWriter, r *http.Request) {
	var b bytes.Buffer
	if e := monitorRun(r.Context(), []string{"list"}, &b); e != nil {
		reject(w, 409, "monitor_unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	_, _ = w.Write(b.Bytes())
}
func scheduleAction(w http.ResponseWriter, r *http.Request) {
	q, e := parseScheduleRequest(w, r)
	if e != nil {
		reject(w, 400, "invalid_schedule_request")
		return
	}
	args := []string{q.Action}
	switch q.Action {
	case "configure":
		args = append(args, q.Baseline, strconv.Itoa(q.IntervalSeconds), strconv.Itoa(q.MaxChangedBps))
	case "interval":
		args = append(args, strconv.Itoa(q.IntervalSeconds))
	}
	var b bytes.Buffer
	if e = monitorRunNamed(r.Context(), args, &b, q.Name); e != nil {
		reject(w, 409, "schedule_operation_rejected")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	_, _ = w.Write(b.Bytes())
}
