// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const goodWorkflow = `{"version":1,"policy":"mixed","steps":[{"id":"first","engine":"chromium","profile":"standard","timeoutMs":1000},{"id":"second","engine":"firefox","profile":"standard","timeoutMs":1000}]}`

func TestWorkflowValidation(t *testing.T) {
	if _, e := decodeWorkflow(strings.NewReader(goodWorkflow)); e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{
		strings.Replace(goodWorkflow, `"mixed"`, `"isolated-only"`, 1),
		strings.Replace(goodWorkflow, `"second"`, `"first"`, 1),
		strings.Replace(goodWorkflow, `"standard"`, `"unknown"`, 1),
		strings.Replace(goodWorkflow, `"timeoutMs":1000`, `"timeoutMs":46000`, 1),
		strings.Replace(goodWorkflow, `"id":"first"`, `"id":"first","url":"https://example.com"`, 1),
		goodWorkflow + "{}",
		strings.Repeat(" ", workflowMaxBytes+1),
	} {
		if _, e := decodeWorkflow(strings.NewReader(s)); e == nil {
			t.Fatal("invalid workflow accepted")
		}
	}
}
func TestWorkflowStopsOnFailure(t *testing.T) {
	p, e := decodeWorkflow(strings.NewReader(goodWorkflow))
	if e != nil {
		t.Fatal(e)
	}
	calls := 0
	r, e := workflowExecute(context.Background(), p, func(context.Context, options) (result, error) {
		calls++
		return result{}, errors.New("private failure")
	})
	if e == nil || calls != 1 || r.Completed != 0 || r.Status != "failed" || r.Steps[0].Error != "fixture_failed" {
		t.Fatal(r, e, calls)
	}
}
