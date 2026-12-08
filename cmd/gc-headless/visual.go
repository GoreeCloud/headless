// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"syscall"
)

const visualMaxPixels = 4_000_000

type visualReceipt struct {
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
	Bounds          *visualBounds `json:"bounds,omitempty"`
}
type visualBounds struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

func readVisual(path string) ([]byte, error) {
	fd, e := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if e != nil {
		return nil, errors.New("cannot open PNG input")
	}
	f := os.NewFile(uintptr(fd), "png input")
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > maxOutput {
		return nil, errors.New("PNG input must be regular and at most 4 MiB")
	}
	b, e := io.ReadAll(io.LimitReader(f, maxOutput+1))
	if e != nil || len(b) > maxOutput {
		return nil, errors.New("PNG input limit exceeded")
	}
	return b, nil
}
func visualDecode(b []byte) (image.Image, error) {
	if len(b) > maxOutput {
		return nil, errors.New("PNG input limit exceeded")
	}
	c, e := png.DecodeConfig(bytes.NewReader(b))
	if e != nil || c.Width <= 0 || c.Height <= 0 || c.Width > visualMaxPixels || c.Height > visualMaxPixels/c.Width {
		return nil, errors.New("invalid PNG or pixel limit exceeded")
	}
	m, e := png.Decode(bytes.NewReader(b))
	if e != nil {
		return nil, errors.New("invalid PNG data")
	}
	return m, nil
}
func compareVisual(ctx context.Context, a, b []byte, maxBps int) (visualReceipt, error) {
	r := visualReceipt{Version: 1, MaxChangedBps: maxBps}
	if maxBps < 0 || maxBps > 10000 {
		return r, errors.New("threshold must be 0–10000 basis points")
	}
	x, e := visualDecode(a)
	if e != nil {
		return r, e
	}
	y, e := visualDecode(b)
	if e != nil {
		return r, e
	}
	if x.Bounds().Size() != y.Bounds().Size() {
		return r, errors.New("PNG dimensions differ; no automatic resize")
	}
	r.Width = x.Bounds().Dx()
	r.Height = x.Bounds().Dy()
	r.Pixels = r.Width * r.Height
	h := sha256.Sum256(a)
	r.BaselineSHA256 = hex.EncodeToString(h[:])
	h = sha256.Sum256(b)
	r.CandidateSHA256 = hex.EncodeToString(h[:])
	minX, minY, maxX, maxY := r.Width, r.Height, -1, -1
	for j := 0; j < r.Height; j++ {
		if e = ctx.Err(); e != nil {
			return r, e
		}
		for i := 0; i < r.Width; i++ {
			// Compare canonical premultiplied 16-bit RGBA values; invisible RGB is ignored.
			ar, ag, ab, aa := x.At(i+x.Bounds().Min.X, j+x.Bounds().Min.Y).RGBA()
			br, bg, bb, ba := y.At(i+y.Bounds().Min.X, j+y.Bounds().Min.Y).RGBA()
			if ar == br && ag == bg && ab == bb && aa == ba {
				continue
			}
			r.ChangedPixels++
			if i < minX {
				minX = i
			}
			if i > maxX {
				maxX = i
			}
			if j < minY {
				minY = j
			}
			if j > maxY {
				maxY = j
			}
		}
	}
	if r.ChangedPixels > 0 {
		r.Bounds = &visualBounds{minX, minY, maxX - minX + 1, maxY - minY + 1}
	}
	r.ChangedPercent = 100 * float64(r.ChangedPixels) / float64(r.Pixels)
	r.Status = "passed"
	if int64(r.ChangedPixels)*10000 > int64(maxBps)*int64(r.Pixels) {
		r.Status = "changed"
	}
	return r, nil
}
func visualDiff(ctx context.Context, a, b []byte) ([]byte, error) {
	x, e := visualDecode(a)
	if e != nil {
		return nil, e
	}
	y, e := visualDecode(b)
	if e != nil {
		return nil, e
	}
	if x.Bounds().Size() != y.Bounds().Size() {
		return nil, errors.New("PNG dimensions differ")
	}
	out := image.NewNRGBA(image.Rect(0, 0, x.Bounds().Dx(), x.Bounds().Dy()))
	for j := 0; j < out.Bounds().Dy(); j++ {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		for i := 0; i < out.Bounds().Dx(); i++ {
			ar, ag, ab, aa := x.At(i+x.Bounds().Min.X, j+x.Bounds().Min.Y).RGBA()
			br, bg, bb, ba := y.At(i+y.Bounds().Min.X, j+y.Bounds().Min.Y).RGBA()
			c := color.NRGBA{R: 225, G: 229, B: 235, A: 255}
			if ar != br || ag != bg || ab != bb || aa != ba {
				c = color.NRGBA{R: 196, G: 33, B: 92, A: 255}
			}
			out.SetNRGBA(i, j, c)
		}
	}
	var buf bytes.Buffer
	if e = png.Encode(&buf, out); e != nil {
		return nil, e
	}
	return buf.Bytes(), nil
}
func visualRun(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "compare" {
		return errors.New("usage: gc-headless visual compare --baseline FILE --candidate FILE [--max-changed-bps N] [--diff FILE]")
	}
	f := flag.NewFlagSet("visual compare", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	baseline := f.String("baseline", "", "")
	candidate := f.String("candidate", "", "")
	limit := f.Int("max-changed-bps", 0, "")
	diff := f.String("diff", "", "")
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	if *baseline == "" || *candidate == "" || f.NArg() != 0 || *limit < 0 || *limit > 10000 {
		return errors.New("invalid visual comparison arguments")
	}
	a, e := readVisual(*baseline)
	if e != nil {
		return e
	}
	b, e := readVisual(*candidate)
	if e != nil {
		return e
	}
	r, e := compareVisual(ctx, a, b, *limit)
	if e != nil {
		return e
	}
	if *diff != "" {
		raw, e := visualDiff(ctx, a, b)
		if e != nil {
			return e
		}
		if e = publishArtifact(*diff, raw); e != nil {
			return e
		}
	}
	if e = json.NewEncoder(out).Encode(r); e != nil {
		return e
	}
	if r.Status != "passed" {
		return errors.New("visual regression exceeds threshold")
	}
	return nil
}
