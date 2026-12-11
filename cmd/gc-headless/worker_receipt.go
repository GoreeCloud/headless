// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"
)

var errWorkerReceipt = errors.New("ambiguous or invalid worker receipt")

// Validate against the fixed result schema before decoding into typed evidence.
// Go's normal JSON decoder accepts duplicate fields, case aliases and null
// primitive fields; none of those constitute unambiguous worker evidence.
func decodeWorkerReceipt(raw []byte, out *result) error {
	if out == nil || len(raw) == 0 || len(raw) > maxOutput || !utf8.Valid(raw) {
		return errWorkerReceipt
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	budget := 512
	if err := receiptValue(dec, reflect.TypeOf(result{}), 0, &budget); err != nil {
		return errWorkerReceipt
	}
	if _, err := dec.Token(); err != io.EOF {
		return errWorkerReceipt
	}
	var candidate result
	if err := json.Unmarshal(raw, &candidate); err != nil {
		return errWorkerReceipt
	}
	*out = candidate
	return nil
}

// Walk only the closed, nonrecursive schema of result and its evidence types.
// Required nested fields must be present even when their value is false or 0.
// Never include attacker-controlled keys or values in errors.
func receiptValue(dec *json.Decoder, schema reflect.Type, depth int, budget *int) error {
	if depth > 8 || *budget <= 0 {
		return errWorkerReceipt
	}
	*budget = *budget - 1
	for schema.Kind() == reflect.Pointer {
		schema = schema.Elem()
	}
	tok, err := dec.Token()
	if err != nil || tok == nil {
		return errWorkerReceipt
	}
	switch schema.Kind() {
	case reflect.Struct:
		if tok != json.Delim('{') {
			return errWorkerReceipt
		}
		type field struct {
			typ      reflect.Type
			required bool
		}
		fields := map[string]field{}
		for i := 0; i < schema.NumField(); i++ {
			f := schema.Field(i)
			parts := strings.Split(f.Tag.Get("json"), ",")
			if len(parts) == 0 || parts[0] == "" || parts[0] == "-" || f.Anonymous || !f.IsExported() {
				return errWorkerReceipt
			}
			required := true
			for _, option := range parts[1:] {
				if option == "omitempty" {
					required = false
				} else {
					return errWorkerReceipt
				}
			}
			if _, exists := fields[parts[0]]; exists {
				return errWorkerReceipt
			}
			fields[parts[0]] = field{f.Type, required}
		}
		seen := map[string]bool{}
		for dec.More() {
			key, e := dec.Token()
			name, ok := key.(string)
			f, exists := fields[name]
			if e != nil || !ok || !exists || seen[name] {
				return errWorkerReceipt
			}
			seen[name] = true
			if e = receiptValue(dec, f.typ, depth+1, budget); e != nil {
				return e
			}
		}
		for name, f := range fields {
			if f.required && !seen[name] {
				return errWorkerReceipt
			}
		}
		if end, e := dec.Token(); e != nil || end != json.Delim('}') {
			return errWorkerReceipt
		}
	case reflect.Slice:
		if tok != json.Delim('[') {
			return errWorkerReceipt
		}
		for dec.More() {
			if e := receiptValue(dec, schema.Elem(), depth+1, budget); e != nil {
				return e
			}
		}
		if end, e := dec.Token(); e != nil || end != json.Delim(']') {
			return errWorkerReceipt
		}
	case reflect.String:
		if _, ok := tok.(string); !ok {
			return errWorkerReceipt
		}
	case reflect.Bool:
		if _, ok := tok.(bool); !ok {
			return errWorkerReceipt
		}
	case reflect.Int, reflect.Int64:
		n, ok := tok.(json.Number)
		if !ok {
			return errWorkerReceipt
		}
		v, e := n.Int64()
		if e != nil || reflect.Zero(schema).OverflowInt(v) {
			return errWorkerReceipt
		}
	default:
		return errWorkerReceipt
	}
	return nil
}
