package pngdiff

import (
	"image/color"
	"path/filepath"
	"testing"
)

func TestDefaultOptionsAndAntialiasPath(t *testing.T) {
	opt := DefaultOptions()
	if opt.Threshold != 0.1 || opt.IncludeAA {
		t.Fatalf("%#v", opt)
	}
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	b := filepath.Join(dir, "b.png")
	d := filepath.Join(dir, "d.png")
	bg := color.NRGBA{R: 10, G: 10, B: 10, A: 255}
	fg := color.NRGBA{R: 200, G: 200, B: 200, A: 255}
	if err := WriteSolid(a, 10, 10, bg); err != nil {
		t.Fatal(err)
	}
	if err := WritePixel(b, 10, 10, bg, fg, 5, 5); err != nil {
		t.Fatal(err)
	}
	res, err := DiffFiles(a, b, d, opt)
	if err != nil {
		t.Fatal(err)
	}
	if res.TotalPixels != 100 {
		t.Fatalf("%#v", res)
	}
}
