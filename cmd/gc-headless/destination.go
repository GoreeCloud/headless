// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/GoreeCloud/headless/internal/destination"
	"io"
	"os"
	"syscall"
	"unicode/utf8"
)

const destinationInputMax = 16 << 10

// Reject duplicate and case-variant keys at every object depth. Strict decoding
// below rejects unknown fields; this scanner bounds nesting before decoding.
func scanDestinationJSON(dec *json.Decoder, depth int) error {
	if depth > 8 {
		return errors.New("JSON depth exceeded")
	}
	t, e := dec.Token()
	if e != nil {
		return e
	}
	switch t {
	case json.Delim('{'):
		seen := map[string]bool{}
		for dec.More() {
			k, e := dec.Token()
			s, ok := k.(string)
			if e != nil || !ok || seen[s] {
				return errors.New("duplicate or invalid key")
			}
			seen[s] = true
			switch s {
			case "version", "destinations", "hops", "url", "answers", "peer":
			default:
				return errors.New("unknown or noncanonical key")
			}
			if e = scanDestinationJSON(dec, depth+1); e != nil {
				return e
			}
		}
		t, e = dec.Token()
		if e != nil || t != json.Delim('}') {
			return errors.New("invalid object")
		}
	case json.Delim('['):
		for dec.More() {
			if e = scanDestinationJSON(dec, depth+1); e != nil {
				return e
			}
		}
		t, e = dec.Token()
		if e != nil || t != json.Delim(']') {
			return errors.New("invalid array")
		}
	case json.Delim('}'), json.Delim(']'):
		return errors.New("unexpected delimiter")
	}
	return nil
}
func readDestinationJSON(path string, v any) error {
	fd, e := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if e != nil {
		return e
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > destinationInputMax {
		return errors.New("bounded regular JSON required")
	}
	raw, e := io.ReadAll(io.LimitReader(f, destinationInputMax+1))
	if e != nil || len(raw) > destinationInputMax || !utf8.Valid(raw) {
		return errors.New("invalid JSON size or encoding")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if e = scanDestinationJSON(dec, 0); e != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("invalid policy JSON")
	}
	dec = json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("invalid policy shape")
	}
	return nil
}
func destinationRun(args []string, out io.Writer) error {
	if len(args) != 3 || args[0] != "evaluate" {
		return errors.New("usage: destination evaluate POLICY.json SCENARIO.json (offline only)")
	}
	var p destination.Policy
	var s destination.Scenario
	if e := readDestinationJSON(args[1], &p); e != nil {
		return errors.New("invalid policy file")
	}
	if e := readDestinationJSON(args[2], &s); e != nil {
		return errors.New("invalid scenario file")
	}
	r := destination.Evaluate(p, s)
	if e := json.NewEncoder(out).Encode(r); e != nil {
		return e
	}
	if r.Status != "simulation_passed" {
		return errors.New("destination simulation denied")
	}
	return nil
}
