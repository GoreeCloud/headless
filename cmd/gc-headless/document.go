// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const documentMax = 32 << 10

type renderDocument struct {
	Version    int      `json:"version"`
	Title      string   `json:"title"`
	Paragraphs []string `json:"paragraphs"`
}
type documentReceipt struct {
	InputSHA256    string `json:"inputSha256"`
	TextSHA256     string `json:"textSha256"`
	Paragraphs     int    `json:"paragraphs"`
	ScriptDisabled bool   `json:"scriptDisabled"`
	NetworkDenied  bool   `json:"networkDenied"`
}

func validDocument(d renderDocument) bool {
	if d.Version != 1 || len(d.Title) == 0 || len(d.Title) > 256 || len(d.Paragraphs) < 1 || len(d.Paragraphs) > 12 {
		return false
	}
	for _, s := range append([]string{d.Title}, d.Paragraphs...) {
		if !utf8.ValidString(s) || len(s) > 2048 || strings.TrimSpace(s) == "" {
			return false
		}
		for _, r := range s {
			if r < 32 && r != '\n' && r != '\t' || r == 127 || r == 0xfffd {
				return false
			}
		}
	}
	return true
}
func decodeDocument(raw []byte) (renderDocument, error) {
	var d renderDocument
	if len(raw) > documentMax || !utf8.Valid(raw) {
		return d, errors.New("invalid document encoding or size")
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	t, e := dec.Token()
	if e != nil || t != json.Delim('{') {
		return d, errors.New("document object required")
	}
	seen := map[string]bool{}
	for dec.More() {
		t, e = dec.Token()
		k, ok := t.(string)
		if e != nil || !ok || seen[k] {
			return d, errors.New("invalid or duplicate document field")
		}
		seen[k] = true
		switch k {
		case "version":
			e = dec.Decode(&d.Version)
		case "title":
			e = dec.Decode(&d.Title)
		case "paragraphs":
			e = dec.Decode(&d.Paragraphs)
		default:
			return d, errors.New("unknown document field")
		}
		if e != nil {
			return d, errors.New("invalid document field")
		}
	}
	if t, e = dec.Token(); e != nil || t != json.Delim('}') || dec.Decode(new(any)) != io.EOF || len(seen) != 3 || !validDocument(d) {
		return d, errors.New("invalid structured document")
	}
	return d, nil
}
func readDocument(path string) (renderDocument, error) {
	fd, e := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if e != nil {
		return renderDocument{}, e
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > documentMax {
		return renderDocument{}, errors.New("document must be a bounded regular file")
	}
	raw, e := io.ReadAll(io.LimitReader(f, documentMax+1))
	if e != nil {
		return renderDocument{}, e
	}
	return decodeDocument(raw)
}
func documentText(d renderDocument) string { return d.Title + "\n" + strings.Join(d.Paragraphs, "\n") }
func documentRun(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("document", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	input := f.String("input", "", "")
	format := f.String("format", "pdf", "")
	output := f.String("output", "", "")
	timeout := f.Duration("timeout", maxTimeout, "")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 || *input == "" || *output == "" || (*format != "png" && *format != "pdf") || *timeout < 250*time.Millisecond || *timeout > maxTimeout {
		return errors.New("usage: document --input FILE --format png|pdf --output FILE [--timeout DURATION]")
	}
	if _, e := os.Lstat(*output); !errors.Is(e, os.ErrNotExist) {
		return errors.New("document output must not exist")
	}
	d, e := readDocument(*input)
	if e != nil {
		return e
	}
	r, e := worker(ctx, options{mode: "document", engine: "chromium", format: *format, isolated: true, timeout: *timeout, document: &d})
	if e != nil {
		return errors.New("isolated document execution failed: " + safeSessionFailure(e))
	}
	if !validDocumentReceipt(d, r.Document) {
		return errors.New("document receipt not verified")
	}
	n, digest, e := saveArtifact(*output, *format, r.Artifact)
	if e != nil {
		return e
	}
	r.Artifact = ""
	r.Output = *output
	r.Bytes = n
	r.SHA256 = digest
	return json.NewEncoder(out).Encode(r)
}

func validDocumentReceipt(d renderDocument, r *documentReceipt) bool {
	raw, e := json.Marshal(d)
	return e == nil && r != nil && r.InputSHA256 == libraryDigest(raw) && r.TextSHA256 == libraryDigest([]byte(documentText(d))) && r.Paragraphs == len(d.Paragraphs) && r.ScriptDisabled && r.NetworkDenied
}
