package pngdiff

import (
	"image/color"
	"path/filepath"
	"testing"
)

func TestIdenticalPNGsHaveZeroDiff(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	b := filepath.Join(dir, "b.png")
	d := filepath.Join(dir, "d.png")
	bg := color.NRGBA{R: 20, G: 40, B: 80, A: 255}
	if err := WriteSolid(a, 16, 16, bg); err != nil {
		t.Fatal(err)
	}
	if err := WriteSolid(b, 16, 16, bg); err != nil {
		t.Fatal(err)
	}
	res, err := DiffFiles(a, b, d, Options{Threshold: 0.1})
	if err != nil {
		t.Fatal(err)
	}
	if res.DiffPixels != 0 {
		t.Fatalf("identical images reported %d diff pixels", res.DiffPixels)
	}
}

func TestOnePixelChangeIsDetected(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	b := filepath.Join(dir, "b.png")
	d := filepath.Join(dir, "d.png")
	bg := color.NRGBA{R: 20, G: 40, B: 80, A: 255}
	fg := color.NRGBA{R: 255, G: 0, B: 0, A: 255}
	if err := WriteSolid(a, 16, 16, bg); err != nil {
		t.Fatal(err)
	}
	if err := WritePixel(b, 16, 16, bg, fg, 3, 4); err != nil {
		t.Fatal(err)
	}
	res, err := DiffFiles(a, b, d, Options{Threshold: 0.1, IncludeAA: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.DiffPixels < 1 {
		t.Fatalf("expected at least 1 diff pixel, got %d", res.DiffPixels)
	}
}
