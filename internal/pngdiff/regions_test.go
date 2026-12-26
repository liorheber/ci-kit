package pngdiff

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

func TestRegionsUsePixelBoundsAndRankCounts(t *testing.T) {
	var g grid
	for i := 0; i < 6; i++ {
		g.add(i*24, 0, 144, 80)
	}
	g.add(95, 63, 144, 80)
	g.add(96, 64, 144, 80)
	got := g.summarize(144, 80, 3)
	if got.RegionCount != 7 || len(got.Regions) != 5 || got.IgnoredAAPixels != 3 {
		t.Fatalf("spatial=%+v", got)
	}
	want := Region{X: 95, Y: 63, Width: 2, Height: 2, Position: "bottom right", DiffPixels: 2}
	if got.Regions[0] != want {
		t.Fatalf("largest region=%+v", got.Regions[0])
	}
	for i, r := range got.Regions[1:] {
		if r.X != i*24 || r.Y != 0 || r.DiffPixels != 1 || r.Width != 1 || r.Height != 1 {
			t.Fatalf("tie order or bounds=%+v", got.Regions)
		}
	}
}

func TestSpatialPreservesDiffAndExcludesAA(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	for i, path := range []string{a, b} {
		img := image.NewGray(image.Rect(0, 0, 64, 64))
		for y := 0; y < 64; y++ {
			img.SetGray(8, y, color.Gray{Y: uint8(120 + i*60)})
			for x := 9; x < 64; x++ {
				img.SetGray(x, y, color.Gray{Y: 255})
			}
		}
		if i == 1 {
			img.SetGray(58, 56, color.Gray{Y: 0})
		}
		if err := writePNG(path, img); err != nil {
			t.Fatal(err)
		}
	}
	var s Spatial
	opts := DefaultOptions()
	original := assertDiffParity(t, a, b, opts)
	opts.Spatial = &s
	opts.FocusPath = filepath.Join(dir, "focus.png")
	if got := assertDiffParity(t, a, b, opts); got != original {
		t.Fatalf("diff changed %+v != %+v", got, original)
	}
	if s.IgnoredAAPixels == 0 || len(s.Regions) == 0 || s.Regions[len(s.Regions)-1].DiffPixels == 0 {
		t.Fatalf("spatial=%+v", s)
	}
	n := 0
	for _, r := range s.Regions {
		n += r.DiffPixels
	}
	opts.IncludeAA = true
	opts.FocusPath = ""
	withAA := assertDiffParity(t, a, b, opts)
	if n != original.DiffPixels || withAA.DiffPixels <= n || s.IgnoredAAPixels != 0 {
		t.Fatalf("spatial=%+v n=%d withAA=%+v", s, n, withAA)
	}
}

func TestFocusShowsBaseHeadAndDiff(t *testing.T) {
	dir := t.TempDir()
	a, b, focus := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png"), filepath.Join(dir, "focus.png")
	bg, fg := color.NRGBA{A: 255}, color.NRGBA{G: 255, A: 255}
	if err := WriteSolid(a, 32, 24, bg); err != nil {
		t.Fatal(err)
	}
	if err := WritePixel(b, 32, 24, bg, fg, 30, 0); err != nil {
		t.Fatal(err)
	}
	var s Spatial
	opt := Options{Spatial: &s, FocusPath: focus}
	if _, err := DiffFiles(a, a, "", opt); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(focus); !os.IsNotExist(err) || s.RegionCount != 0 {
		t.Fatal("unexpected focus for identical images")
	}
	if _, err := DiffFiles(a, b, "", opt); err != nil {
		t.Fatal(err)
	}
	img, err := readPNG(focus)
	if err != nil {
		t.Fatal(err)
	}
	// The context extends to the edges of this small image.
	if img.Bounds().Size() != image.Pt(32*3+12, 24) {
		t.Fatal(img.Bounds())
	}
	for i, want := range []color.NRGBA{bg, fg, {R: 255, B: 80, A: 255}} {
		if got := color.NRGBAModel.Convert(img.At(30+i*38, 0)); got != want {
			t.Fatalf("panel %d=%+v, want %+v", i, got, want)
		}
	}
}

func TestFocusDownsamplingKeepsThinChanges(t *testing.T) {
	dir := t.TempDir()
	a, b, focus := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png"), filepath.Join(dir, "focus.png")
	if err := WriteSolid(a, 1024, 16, color.NRGBA{A: 255}); err != nil {
		t.Fatal(err)
	}
	if err := WriteSolid(b, 1024, 17, color.NRGBA{A: 255}); err != nil {
		t.Fatal(err)
	}
	var s Spatial
	if _, err := DiffFiles(a, b, "", Options{Spatial: &s, FocusPath: focus, IncludeAA: true}); err != nil {
		t.Fatal(err)
	}
	if s.SizeChange == nil || s.SizeChange.HeadHeight != 17 || s.SizeChange.BaseHeight != 16 {
		t.Fatalf("spatial=%+v", s)
	}
	img, err := readPNG(focus)
	if err != nil {
		t.Fatal(err)
	}
	if got := color.NRGBAModel.Convert(img.At(img.Bounds().Dx()-1, img.Bounds().Dy()-1)); got != (color.NRGBA{R: 255, B: 80, A: 255}) {
		t.Fatalf("missed diff marker=%v", got)
	}
}

func TestShiftRequiresIdenticalIsolatedForeground(t *testing.T) {
	base, head := image.NewNRGBA(image.Rect(0, 0, 48, 48)), image.NewNRGBA(image.Rect(0, 0, 48, 48))
	fg := color.NRGBA{G: 100, A: 255}
	for y := 16; y < 24; y++ {
		for x := 16; x < 24; x++ {
			base.SetNRGBA(x, y, fg)
			head.SetNRGBA(x-4, y+2, fg)
		}
	}
	region := Region{X: 12, Y: 16, Width: 12, Height: 10}
	if shift := detectShift(region, base, head); shift == nil || *shift != (Shift{DX: -4, DY: 2}) {
		t.Fatalf("shift=%+v", shift)
	}
	head.SetNRGBA(16, 21, color.NRGBA{R: 100, A: 255})
	if shift := detectShift(region, base, head); shift != nil {
		t.Fatalf("repaint called a shift: %+v", shift)
	}
	head.SetNRGBA(16, 21, fg)
	head.SetNRGBA(10, 14, fg)
	if shift := detectShift(region, base, head); shift != nil {
		t.Fatalf("mixed content called a shift: %+v", shift)
	}
}

func TestZeroThresholdDistinguishedFromUnset(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	if err := WriteSolid(a, 1, 1, color.NRGBA{A: 255}); err != nil {
		t.Fatal(err)
	}
	if err := WriteSolid(b, 1, 1, color.NRGBA{R: 5, G: 5, B: 5, A: 255}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		opt  Options
		want int
	}{
		{Options{}, 0},
		{Options{ThresholdSet: true, IncludeAA: true}, 1},
		{Options{Threshold: 0.001, IncludeAA: true}, 1},
	} {
		r, err := DiffFiles(a, b, "", tc.opt)
		if err != nil || r.DiffPixels != tc.want {
			t.Fatalf("options=%+v got=%+v err=%v", tc.opt, r, err)
		}
	}
}
