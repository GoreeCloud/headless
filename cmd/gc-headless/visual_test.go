// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func tinyPNG(t *testing.T, w, h int, change bool) []byte {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	if change {
		m.SetNRGBA(1, 1, color.NRGBA{R: 255, A: 255})
	}
	var b bytes.Buffer
	if e := png.Encode(&b, m); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func TestVisualComparison(t *testing.T) {
	a, b := tinyPNG(t, 2, 2, false), tinyPNG(t, 2, 2, true)
	r, e := compareVisual(context.Background(), a, a, 0)
	if e != nil || r.Status != "passed" || r.ChangedPixels != 0 || r.Bounds != nil {
		t.Fatal(r, e)
	}
	r, e = compareVisual(context.Background(), a, b, 2499)
	if e != nil || r.Status != "changed" || r.ChangedPixels != 1 || r.ChangedPercent != 25 || r.Bounds == nil || *r.Bounds != (visualBounds{1, 1, 1, 1}) {
		t.Fatal(r, e)
	}
	r, e = compareVisual(context.Background(), a, b, 2500)
	if e != nil || r.Status != "passed" {
		t.Fatal(r, e)
	}
	if _, e = compareVisual(context.Background(), a, tinyPNG(t, 3, 2, false), 0); e == nil {
		t.Fatal("dimension mismatch accepted")
	}
	if _, e = compareVisual(context.Background(), a, []byte("bad"), 0); e == nil {
		t.Fatal("invalid PNG accepted")
	}
	if _, e = compareVisual(context.Background(), a, b, -1); e == nil {
		t.Fatal("invalid threshold accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = compareVisual(ctx, a, b, 0); e == nil {
		t.Fatal("cancellation ignored")
	}
	d, e := visualDiff(context.Background(), a, b)
	if e != nil {
		t.Fatal(e)
	}
	m, e := visualDecode(d)
	if e != nil || color.NRGBAModel.Convert(m.At(1, 1)) != (color.NRGBA{R: 196, G: 33, B: 92, A: 255}) {
		t.Fatal(e)
	}
}
func TestAtomicArtifactAndInput(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.png")
	a := tinyPNG(t, 2, 2, false)
	if e := publishArtifact(p, a); e != nil {
		t.Fatal(e)
	}
	if e := publishArtifact(p, []byte("replace")); e == nil {
		t.Fatal("overwrite accepted")
	}
	st, e := os.Stat(p)
	if e != nil || st.Mode().Perm() != 0600 {
		t.Fatal(st, e)
	}
	b, e := readVisual(p)
	if e != nil || !bytes.Equal(a, b) {
		t.Fatal(e)
	}
	link := filepath.Join(dir, "link")
	if e = os.Symlink(p, link); e != nil {
		t.Fatal(e)
	}
	if _, e = readVisual(link); e == nil {
		t.Fatal("symlink accepted")
	}
	if e = publishArtifact(link, a); e == nil {
		t.Fatal("symlink overwritten")
	}
	if entries, e := os.ReadDir(dir); e != nil || len(entries) != 2 {
		t.Fatal(entries, e)
	}
}
