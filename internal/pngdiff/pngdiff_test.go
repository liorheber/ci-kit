package pngdiff

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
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

// referencePad mirrors the unoptimized color.NRGBAModel.Convert padding logic for parity verification.
func referencePad(src image.Image, width, height int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	b := src.Bounds()
	for y := 0; y < b.Dy() && y < height; y++ {
		for x := 0; x < b.Dx() && x < width; x++ {
			c := color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			dst.SetNRGBA(x, y, c)
		}
	}
	return dst
}

// referenceDiffFiles mirrors the unoptimized DiffFiles logic for byte-for-byte parity verification.
func referenceDiffFiles(basePath, headPath, diffPath string, opt Options) (Result, error) {
	base, err := readPNG(basePath)
	if err != nil {
		return Result{}, err
	}
	head, err := readPNG(headPath)
	if err != nil {
		return Result{}, err
	}
	if opt.Threshold < 0 || (opt.Threshold == 0 && !opt.ThresholdSet) {
		opt.Threshold = 0.1
	}
	baseW, baseH := base.Bounds().Dx(), base.Bounds().Dy()
	headW, headH := head.Bounds().Dx(), head.Bounds().Dy()
	width := max(baseW, headW)
	height := max(baseH, headH)
	minW := min(baseW, headW)
	minH := min(baseH, headH)
	basePad := referencePad(base, width, height)
	headPad := referencePad(head, width, height)
	diff := image.NewNRGBA(image.Rect(0, 0, width, height))

	maxDelta := opt.Threshold * 35215.0 * opt.Threshold

	diffPixels := 0
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if y >= minH || x >= minW {
				diffPixels++
				diff.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 80, A: 255})
				continue
			}
			bc := basePad.NRGBAAt(x, y)
			hc := headPad.NRGBAAt(x, y)
			delta := colorDelta(bc.R, bc.G, bc.B, bc.A, hc.R, hc.G, hc.B, hc.A)
			if delta > maxDelta {
				aa := false
				if !opt.IncludeAA {
					aa = antialiased(basePad, headPad, x, y, width, height, opt.AATolerance) ||
						antialiased(headPad, basePad, x, y, width, height, opt.AATolerance)
				}
				if !aa {
					diffPixels++
					diff.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 80, A: 255})
					continue
				}
				diff.SetNRGBA(x, y, color.NRGBA{R: 255, G: 220, B: 0, A: 255})
				continue
			}
			gray := uint8((int(bc.R) + int(bc.G) + int(bc.B)) / 3)
			diff.SetNRGBA(x, y, color.NRGBA{R: gray, G: gray, B: gray, A: 80})
		}
	}

	if diffPath != "" {
		if err := writePNG(diffPath, diff); err != nil {
			return Result{}, err
		}
	}
	total := width * height
	ratio := 0.0
	if total > 0 {
		ratio = float64(diffPixels) / float64(total)
	}
	return Result{
		Width:         width,
		Height:        height,
		DiffPixels:    diffPixels,
		TotalPixels:   total,
		MismatchRatio: ratio,
	}, nil
}

func assertImagesEqual(t *testing.T, got, want *image.NRGBA) {
	t.Helper()
	if got.Rect != want.Rect {
		t.Fatalf("rect mismatch: got %v, want %v", got.Rect, want.Rect)
	}
	for y := want.Rect.Min.Y; y < want.Rect.Max.Y; y++ {
		for x := want.Rect.Min.X; x < want.Rect.Max.X; x++ {
			gc := got.NRGBAAt(x, y)
			wc := want.NRGBAAt(x, y)
			if gc != wc {
				t.Fatalf("pixel mismatch at (%d,%d): got %+v, want %+v", x, y, gc, wc)
			}
		}
	}
}

func assertDiffParity(t *testing.T, basePath, headPath string, opt Options) Result {
	t.Helper()
	dir := t.TempDir()
	gotDiff := filepath.Join(dir, "got.png")
	wantDiff := filepath.Join(dir, "want.png")

	gotRes, err := DiffFiles(basePath, headPath, gotDiff, opt)
	if err != nil {
		t.Fatalf("DiffFiles failed: %v", err)
	}
	wantRes, err := referenceDiffFiles(basePath, headPath, wantDiff, opt)
	if err != nil {
		t.Fatalf("referenceDiffFiles failed: %v", err)
	}
	if gotRes != wantRes {
		t.Fatalf("Result mismatch:\n got: %+v\nwant: %+v", gotRes, wantRes)
	}
	gotBytes, err := os.ReadFile(gotDiff)
	if err != nil {
		t.Fatalf("read got diff png: %v", err)
	}
	wantBytes, err := os.ReadFile(wantDiff)
	if err != nil {
		t.Fatalf("read want diff png: %v", err)
	}
	if !bytes.Equal(gotBytes, wantBytes) {
		t.Fatalf("diff PNG bytes differ (got %d bytes, want %d bytes)", len(gotBytes), len(wantBytes))
	}
	return gotRes
}

func TestPadParity(t *testing.T) {
	// 1. Opaque *image.RGBA matching bounds (must be zero-copy view over src.Pix)
	rgbaExact := image.NewRGBA(image.Rect(0, 0, 8, 6))
	for y := 0; y < 6; y++ {
		for x := 0; x < 8; x++ {
			rgbaExact.SetRGBA(x, y, color.RGBA{R: uint8(x * 30), G: uint8(y * 40), B: 120, A: 255})
		}
	}
	gotRGBAExact := pad(rgbaExact, 8, 6)
	if &gotRGBAExact.Pix[0] != &rgbaExact.Pix[0] {
		t.Fatalf("expected zero-copy view for exact-bounds *image.RGBA")
	}
	assertImagesEqual(t, gotRGBAExact, referencePad(rgbaExact, 8, 6))

	// 2. *image.RGBA needing padding and non-zero origin (sub-image with Stride > width*4)
	rgbaSub := rgbaExact.SubImage(image.Rect(2, 1, 6, 5)).(*image.RGBA)
	assertImagesEqual(t, pad(rgbaSub, 10, 8), referencePad(rgbaSub, 10, 8))
	assertImagesEqual(t, pad(rgbaSub, 4, 4), referencePad(rgbaSub, 4, 4))

	// 3. *image.RGBA with exact bounds (0,0)-(4,4) but Stride > width*4
	rgbaSubZeroOrigin := rgbaExact.SubImage(image.Rect(0, 0, 4, 4)).(*image.RGBA)
	assertImagesEqual(t, pad(rgbaSubZeroOrigin, 4, 4), referencePad(rgbaSubZeroOrigin, 4, 4))

	// 4. Opaque *image.NRGBA matching bounds (must return src directly)
	nrgbaOpaque := image.NewNRGBA(image.Rect(0, 0, 8, 6))
	for y := 0; y < 6; y++ {
		for x := 0; x < 8; x++ {
			nrgbaOpaque.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 25), G: uint8(y * 35), B: 90, A: 255})
		}
	}
	gotNRGBAOpaque := pad(nrgbaOpaque, 8, 6)
	if gotNRGBAOpaque != nrgbaOpaque {
		t.Fatalf("expected zero-copy return for opaque exact-bounds *image.NRGBA")
	}
	assertImagesEqual(t, gotNRGBAOpaque, referencePad(nrgbaOpaque, 8, 6))

	// 5. Semi-transparent *image.NRGBA: exhaustive 256x256 (channel, alpha) parity
	nrgbaAll := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for a := 0; a < 256; a++ {
		for c := 0; c < 256; c++ {
			nrgbaAll.SetNRGBA(c, a, color.NRGBA{R: uint8(c), G: uint8(255 - c), B: uint8((c + a) & 0xff), A: uint8(a)})
		}
	}
	assertImagesEqual(t, pad(nrgbaAll, 256, 256), referencePad(nrgbaAll, 256, 256))

	// 6. Semi-transparent *image.NRGBA with non-zero origin and padding
	nrgbaSub := nrgbaAll.SubImage(image.Rect(10, 20, 30, 35)).(*image.NRGBA)
	assertImagesEqual(t, pad(nrgbaSub, 25, 20), referencePad(nrgbaSub, 25, 20))

	// 7. *image.Paletted with non-zero origin and padding
	palette := color.Palette{
		color.NRGBA{R: 0, G: 0, B: 0, A: 0},
		color.NRGBA{R: 255, G: 100, B: 50, A: 128},
		color.NRGBA{R: 10, G: 200, B: 30, A: 255},
	}
	pal := image.NewPaletted(image.Rect(3, 4, 11, 10), palette)
	for y := 4; y < 10; y++ {
		for x := 3; x < 11; x++ {
			pal.SetColorIndex(x, y, uint8((x+y)%len(palette)))
		}
	}
	assertImagesEqual(t, pad(pal, 12, 10), referencePad(pal, 12, 10))
}

func TestDiffFilesParity(t *testing.T) {
	t.Run("identical_frames", func(t *testing.T) {
		dir := t.TempDir()
		a := filepath.Join(dir, "a.png")
		b := filepath.Join(dir, "b.png")
		img := image.NewRGBA(image.Rect(0, 0, 32, 24))
		for y := 0; y < 24; y++ {
			for x := 0; x < 32; x++ {
				img.SetRGBA(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 9), B: 140, A: 255})
			}
		}
		if err := writePNG(a, img); err != nil {
			t.Fatal(err)
		}
		if err := writePNG(b, img); err != nil {
			t.Fatal(err)
		}
		res := assertDiffParity(t, a, b, DefaultOptions())
		if res.DiffPixels != 0 {
			t.Fatalf("expected 0 diff pixels, got %d", res.DiffPixels)
		}
	})

	t.Run("single_pixel_diff", func(t *testing.T) {
		dir := t.TempDir()
		a := filepath.Join(dir, "a.png")
		b := filepath.Join(dir, "b.png")
		bg := color.NRGBA{R: 30, G: 60, B: 90, A: 255}
		fg := color.NRGBA{R: 255, G: 20, B: 10, A: 255}
		if err := WriteSolid(a, 20, 20, bg); err != nil {
			t.Fatal(err)
		}
		if err := WritePixel(b, 20, 20, bg, fg, 10, 10); err != nil {
			t.Fatal(err)
		}
		res := assertDiffParity(t, a, b, Options{Threshold: 0.1, IncludeAA: true})
		if res.DiffPixels != 1 {
			t.Fatalf("expected 1 diff pixel, got %d", res.DiffPixels)
		}
		assertDiffParity(t, a, b, DefaultOptions())
	})

	t.Run("antialiased_edge", func(t *testing.T) {
		dir := t.TempDir()
		a := filepath.Join(dir, "a.png")
		b := filepath.Join(dir, "b.png")

		// Construct a vertical high-contrast edge with an intermediate AA transition band.
		base := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		head := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				if x < 7 {
					base.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 255})
					head.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 255})
				} else if x == 7 {
					base.SetNRGBA(x, y, color.NRGBA{R: 120, G: 120, B: 120, A: 255})
					head.SetNRGBA(x, y, color.NRGBA{R: 180, G: 180, B: 180, A: 255})
				} else {
					base.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
					head.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
				}
			}
		}
		// Add a solid non-AA diff block as well.
		head.SetNRGBA(2, 2, color.NRGBA{R: 255, G: 0, B: 0, A: 255})

		if err := writePNG(a, base); err != nil {
			t.Fatal(err)
		}
		if err := writePNG(b, head); err != nil {
			t.Fatal(err)
		}
		resNoAA := assertDiffParity(t, a, b, DefaultOptions())
		resWithAA := assertDiffParity(t, a, b, Options{Threshold: 0.1, IncludeAA: true})
		if resNoAA.DiffPixels >= resWithAA.DiffPixels {
			t.Fatalf("expected AA filtering to exclude edge pixels: withoutAA=%d, withAA=%d", resNoAA.DiffPixels, resWithAA.DiffPixels)
		}
	})

	t.Run("mismatched_dimensions", func(t *testing.T) {
		dir := t.TempDir()
		a := filepath.Join(dir, "a.png")
		b := filepath.Join(dir, "b.png")
		if err := WriteSolid(a, 12, 8, color.NRGBA{R: 50, G: 100, B: 150, A: 255}); err != nil {
			t.Fatal(err)
		}
		if err := WriteSolid(b, 8, 14, color.NRGBA{R: 50, G: 100, B: 150, A: 255}); err != nil {
			t.Fatal(err)
		}
		res := assertDiffParity(t, a, b, DefaultOptions())
		if res.Width != 12 || res.Height != 14 {
			t.Fatalf("expected 12x14 output, got %dx%d", res.Width, res.Height)
		}
	})

	t.Run("semitransparent_nrgba", func(t *testing.T) {
		dir := t.TempDir()
		a := filepath.Join(dir, "a.png")
		b := filepath.Join(dir, "b.png")
		imgA := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		imgB := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				alpha := uint8((x * 16) % 256)
				imgA.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: alpha})
				imgB.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: alpha})
			}
		}
		imgB.SetNRGBA(5, 5, color.NRGBA{R: 10, G: 240, B: 200, A: 128})
		imgB.SetNRGBA(6, 6, color.NRGBA{R: 255, G: 255, B: 255, A: 0})
		if err := writePNG(a, imgA); err != nil {
			t.Fatal(err)
		}
		if err := writePNG(b, imgB); err != nil {
			t.Fatal(err)
		}
		assertDiffParity(t, a, b, DefaultOptions())
		assertDiffParity(t, a, b, Options{Threshold: 0.1, IncludeAA: true})
	})

	t.Run("paletted_png", func(t *testing.T) {
		dir := t.TempDir()
		a := filepath.Join(dir, "a.png")
		b := filepath.Join(dir, "b.png")
		palette := color.Palette{
			color.NRGBA{R: 10, G: 20, B: 30, A: 255},
			color.NRGBA{R: 200, G: 50, B: 80, A: 255},
			color.NRGBA{R: 40, G: 180, B: 220, A: 128},
		}
		imgA := image.NewPaletted(image.Rect(0, 0, 16, 16), palette)
		imgB := image.NewPaletted(image.Rect(0, 0, 16, 16), palette)
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				idx := uint8((x + y) % len(palette))
				imgA.SetColorIndex(x, y, idx)
				imgB.SetColorIndex(x, y, idx)
			}
		}
		imgB.SetColorIndex(4, 4, 1)
		imgB.SetColorIndex(7, 8, 2)
		if err := writePNG(a, imgA); err != nil {
			t.Fatal(err)
		}
		if err := writePNG(b, imgB); err != nil {
			t.Fatal(err)
		}
		// Verify PNG decoding actually produces *image.Paletted.
		decoded, err := readPNG(a)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := decoded.(*image.Paletted); !ok {
			t.Fatalf("expected *image.Paletted, got %T", decoded)
		}
		assertDiffParity(t, a, b, DefaultOptions())
		assertDiffParity(t, a, b, Options{Threshold: 0.1, IncludeAA: true})
	})
}

func TestPadSemiTransparentPreservesNRGBA(t *testing.T) {
	// Semi-transparent NRGBA pixels must not be darkened by premultiplication.
	src := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	src.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
	src.SetNRGBA(1, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 0})
	src.SetNRGBA(2, 0, color.NRGBA{R: 10, G: 20, B: 30, A: 255})

	padded := pad(src, 4, 2)
	if got := padded.NRGBAAt(0, 0); got != (color.NRGBA{R: 200, G: 100, B: 50, A: 128}) {
		t.Fatalf("semi-transparent NRGBA pixel corrupted: got %+v", got)
	}
	if got := padded.NRGBAAt(1, 0); got != (color.NRGBA{R: 255, G: 255, B: 255, A: 0}) {
		t.Fatalf("alpha=0 NRGBA pixel mismatch: got %+v", got)
	}
	if got := padded.NRGBAAt(3, 1); got != (color.NRGBA{R: 0, G: 0, B: 0, A: 0}) {
		t.Fatalf("padded margin pixel mismatch: got %+v", got)
	}

	// Premultiplied *image.RGBA must be un-premultiplied when converted to NRGBA,
	// and alpha=0 must produce {0,0,0,0} cleanly without dividing by zero.
	rgba := image.NewRGBA(image.Rect(0, 0, 2, 1))
	rgba.SetRGBA(0, 0, color.RGBA{R: 100, G: 50, B: 25, A: 128})
	rgba.SetRGBA(1, 0, color.RGBA{R: 0, G: 0, B: 0, A: 0})
	rgbaPadded := pad(rgba, 2, 1)
	want0 := color.NRGBAModel.Convert(color.RGBA{R: 100, G: 50, B: 25, A: 128}).(color.NRGBA)
	if got := rgbaPadded.NRGBAAt(0, 0); got != want0 {
		t.Fatalf("semi-transparent RGBA un-premultiply mismatch: got %+v, want %+v", got, want0)
	}
	if got := rgbaPadded.NRGBAAt(1, 0); got != (color.NRGBA{R: 0, G: 0, B: 0, A: 0}) {
		t.Fatalf("alpha=0 RGBA pixel mismatch: got %+v", got)
	}

	// Semi-transparent diff: two semi-transparent images with distinct colors must diff accurately.
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	b := filepath.Join(dir, "b.png")
	if err := WriteSolid(a, 4, 4, color.NRGBA{R: 255, G: 0, B: 0, A: 20}); err != nil {
		t.Fatal(err)
	}
	if err := WriteSolid(b, 4, 4, color.NRGBA{R: 0, G: 0, B: 255, A: 20}); err != nil {
		t.Fatal(err)
	}
	res, err := DiffFiles(a, b, "", Options{Threshold: 0.1, IncludeAA: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.DiffPixels != 16 {
		t.Fatalf("expected all 16 semi-transparent pixels to differ, got %d", res.DiffPixels)
	}
}

func TestThresholdZeroAndSmallValues(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	b := filepath.Join(dir, "b.png")
	bg := color.NRGBA{R: 100, G: 100, B: 100, A: 255}
	slightlyDifferent := color.NRGBA{R: 101, G: 100, B: 100, A: 255}
	if err := WriteSolid(a, 8, 8, bg); err != nil {
		t.Fatal(err)
	}
	if err := WritePixel(b, 8, 8, bg, slightlyDifferent, 4, 4); err != nil {
		t.Fatal(err)
	}

	// Default 0.1 ignores a 1-unit channel delta.
	resDefault, err := DiffFiles(a, b, "", DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if resDefault.DiffPixels != 0 {
		t.Fatalf("threshold 0.1 expected 0 diff pixels, got %d", resDefault.DiffPixels)
	}

	// Negative threshold falls back to 0.1.
	resNeg, err := DiffFiles(a, b, "", Options{Threshold: -0.5, IncludeAA: true})
	if err != nil {
		t.Fatal(err)
	}
	if resNeg.DiffPixels != 0 {
		t.Fatalf("negative threshold expected fallback 0.1 (0 diffs), got %d", resNeg.DiffPixels)
	}

	// Threshold 0 must detect a 1-unit channel delta.
	resZero, err := DiffFiles(a, b, "", Options{Threshold: 0, ThresholdSet: true, IncludeAA: true})
	if err != nil {
		t.Fatal(err)
	}
	if resZero.DiffPixels != 1 {
		t.Fatalf("threshold 0 expected 1 diff pixel, got %d", resZero.DiffPixels)
	}

	// Threshold 0.001 (below 0.00533 where maxDelta < 1) must also detect a 1-unit delta.
	resSmall, err := DiffFiles(a, b, "", Options{Threshold: 0.001, IncludeAA: true})
	if err != nil {
		t.Fatal(err)
	}
	if resSmall.DiffPixels != 1 {
		t.Fatalf("threshold 0.001 expected 1 diff pixel, got %d", resSmall.DiffPixels)
	}
}

func TestTransparentPaddedSizeMismatchCountsDiffs(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	b := filepath.Join(dir, "b.png")
	transparent := color.NRGBA{R: 0, G: 0, B: 0, A: 0}
	if err := WriteSolid(a, 10, 10, transparent); err != nil {
		t.Fatal(err)
	}
	if err := WriteSolid(b, 12, 10, transparent); err != nil {
		t.Fatal(err)
	}
	res, err := DiffFiles(a, b, "", DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if res.Width != 12 || res.Height != 10 {
		t.Fatalf("expected 12x10, got %dx%d", res.Width, res.Height)
	}
	if res.DiffPixels != 20 {
		t.Fatalf("expected 20 out-of-bounds diff pixels for 10x10 vs 12x10 transparent PNGs, got %d", res.DiffPixels)
	}

	// Cross-mismatched dimensions (12x8 vs 8x14): overlap is 8x8=64, total is 12x14=168 -> 104 diffs.
	c := filepath.Join(dir, "c.png")
	d := filepath.Join(dir, "d.png")
	if err := WriteSolid(c, 12, 8, transparent); err != nil {
		t.Fatal(err)
	}
	if err := WriteSolid(d, 8, 14, transparent); err != nil {
		t.Fatal(err)
	}
	resCross, err := DiffFiles(c, d, "", DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if resCross.DiffPixels != 12*14-8*8 {
		t.Fatalf("expected %d diff pixels, got %d", 12*14-8*8, resCross.DiffPixels)
	}
}

func TestAntialiasedSignedLuminanceAndTwoImages(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	b := filepath.Join(dir, "b.png")

	// A 1px black vertical line on white background shifted right by 1px is a real change,
	// NOT anti-aliasing (every neighbor of the line is brighter, none are darker).
	base := image.NewNRGBA(image.Rect(0, 0, 12, 12))
	head := image.NewNRGBA(image.Rect(0, 0, 12, 12))
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	black := color.NRGBA{R: 0, G: 0, B: 0, A: 255}
	for y := 0; y < 12; y++ {
		for x := 0; x < 12; x++ {
			base.SetNRGBA(x, y, white)
			head.SetNRGBA(x, y, white)
		}
		base.SetNRGBA(5, y, black)
		head.SetNRGBA(6, y, black)
	}
	if err := writePNG(a, base); err != nil {
		t.Fatal(err)
	}
	if err := writePNG(b, head); err != nil {
		t.Fatal(err)
	}
	res, err := DiffFiles(a, b, "", DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if res.DiffPixels != 24 {
		t.Fatalf("expected 1px shifted line to report 24 non-AA diff pixels, got %d", res.DiffPixels)
	}
}

func writeBenchmarkPNG(b *testing.B, path string, img image.Image) {
	b.Helper()
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		b.Fatal(err)
	}
	if err := f.Close(); err != nil {
		b.Fatal(err)
	}
}

func BenchmarkDiffFiles(b *testing.B) {
	sizes := []struct {
		name string
		w, h int
	}{
		{name: "Identical_1280x720", w: 1280, h: 720},
		{name: "Identical_1920x1080", w: 1920, h: 1080},
	}

	for _, tc := range sizes {
		b.Run(tc.name, func(b *testing.B) {
			dir := b.TempDir()
			basePath := filepath.Join(dir, "base.png")
			headPath := filepath.Join(dir, "head.png")
			diffPath := filepath.Join(dir, "diff.png")

			img := image.NewRGBA(image.Rect(0, 0, tc.w, tc.h))
			for y := 0; y < tc.h; y++ {
				for x := 0; x < tc.w; x++ {
					img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
				}
			}
			writeBenchmarkPNG(b, basePath, img)
			writeBenchmarkPNG(b, headPath, img)

			opt := DefaultOptions()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := DiffFiles(basePath, headPath, diffPath, opt); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

