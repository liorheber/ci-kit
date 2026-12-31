package pngdiff

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
)

type Result struct {
	Width         int     `json:"width"`
	Height        int     `json:"height"`
	DiffPixels    int     `json:"diff_pixels"`
	TotalPixels   int     `json:"total_pixels"`
	MismatchRatio float64 `json:"mismatch_ratio"`
}

type Options struct {
	Focus        *[3]image.Image // optional return of base, head and mask panels from FocusPath
	Spatial      *Spatial        // optional output for spatial review
	FocusPath    string          // optional base/head/diff crop, only written for changes
	Threshold    float64         // 0..1 color distance threshold, default 0.1
	ThresholdSet bool            // distinguishes an explicit zero from the default
	IncludeAA    bool            // if false, anti-aliased pixels are ignored
	AATolerance  int             // extra neighbor slack, default 1
}

func DefaultOptions() Options {
	return Options{Threshold: 0.1, IncludeAA: false, AATolerance: 1}
}

func DiffFiles(basePath, headPath, diffPath string, opt Options) (Result, error) {
	base, err := readPNG(basePath)
	if err != nil {
		return Result{}, fmt.Errorf("read base png: %w", err)
	}
	head, err := readPNG(headPath)
	if err != nil {
		return Result{}, fmt.Errorf("read head png: %w", err)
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
	basePad := pad(base, width, height)
	headPad := pad(head, width, height)
	diff := image.NewNRGBA(image.Rect(0, 0, width, height))

	maxDelta := opt.Threshold * 35215.0 * opt.Threshold // pixelmatch-style YIQ max

	diffPixels, ignored := 0, 0
	var changes grid
	for y := 0; y < height; y++ {
		baseRow := basePad.Pix[y*basePad.Stride : y*basePad.Stride+width*4]
		headRow := headPad.Pix[y*headPad.Stride : y*headPad.Stride+width*4]
		diffRow := diff.Pix[y*diff.Stride : y*diff.Stride+width*4]
		yOut := y >= minH
		for x, off := 0, 0; x < width; x, off = x+1, off+4 {
			if yOut || x >= minW {
				diffPixels++
				if opt.Spatial != nil || opt.FocusPath != "" {
					changes.add(x, y, width, height)
				}
				diffRow[off] = 255
				diffRow[off+1] = 0
				diffRow[off+2] = 80
				diffRow[off+3] = 255
				continue
			}
			br, bg, bb, ba := baseRow[off], baseRow[off+1], baseRow[off+2], baseRow[off+3]
			hr, hg, hb, ha := headRow[off], headRow[off+1], headRow[off+2], headRow[off+3]
			if br == hr && bg == hg && bb == hb && ba == ha {
				gray := uint8((int(br) + int(bg) + int(bb)) / 3)
				diffRow[off] = gray
				diffRow[off+1] = gray
				diffRow[off+2] = gray
				diffRow[off+3] = 80
				continue
			}
			delta := colorDelta(br, bg, bb, ba, hr, hg, hb, ha)
			if delta > maxDelta {
				aa := false
				if !opt.IncludeAA {
					aa = antialiased(basePad, headPad, x, y, width, height, opt.AATolerance) ||
						antialiased(headPad, basePad, x, y, width, height, opt.AATolerance)
				}
				if !aa {
					diffPixels++
					if opt.Spatial != nil || opt.FocusPath != "" {
						changes.add(x, y, width, height)
					}
					diffRow[off] = 255
					diffRow[off+1] = 0
					diffRow[off+2] = 80
					diffRow[off+3] = 255
					continue
				}
				diffRow[off] = 255
				ignored++
				diffRow[off+1] = 220
				diffRow[off+2] = 0
				diffRow[off+3] = 255
				continue
			}
			// faded grayscale of the base image
			gray := uint8((int(br) + int(bg) + int(bb)) / 3)
			diffRow[off] = gray
			diffRow[off+1] = gray
			diffRow[off+2] = gray
			diffRow[off+3] = 80
		}
	}

	if diffPath != "" {
		if err := writePNG(diffPath, diff); err != nil {
			return Result{}, err
		}
	}
	if opt.Spatial != nil || opt.FocusPath != "" {
		s := changes.summarize(width, height, ignored)
		if base.Bounds().Size() != head.Bounds().Size() {
			s.SizeChange = &SizeChange{BaseWidth: base.Bounds().Dx(), BaseHeight: base.Bounds().Dy(), HeadWidth: head.Bounds().Dx(), HeadHeight: head.Bounds().Dy()}
		}
		if s.SizeChange == nil {
			for i, r := range s.Regions {
				s.Regions[i].Shift = detectShift(r, basePad, headPad)
			}
		}
		if opt.FocusPath != "" && len(s.Regions) > 0 {
			focus, panels := focusImage(s.Regions[0], base, head, diff)
			if err := writePNG(opt.FocusPath, focus); err != nil {
				return Result{}, fmt.Errorf("write focus PNG: %w", err)
			}
			if opt.Focus != nil {
				*opt.Focus = panels
			}
		}
		if opt.Spatial != nil {
			*opt.Spatial = s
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

func WriteSolid(path string, width, height int, c color.NRGBA) error {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	return writePNG(path, img)
}

func WritePixel(path string, width, height int, bg, fg color.NRGBA, fx, fy int) error {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetNRGBA(x, y, bg)
		}
	}
	if fx >= 0 && fy >= 0 && fx < width && fy < height {
		img.SetNRGBA(fx, fy, fg)
	}
	return writePNG(path, img)
}

func readPNG(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	return img, nil
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func pad(src image.Image, width, height int) *image.NRGBA {
	target := image.Rect(0, 0, width, height)
	switch img := src.(type) {
	case *image.NRGBA:
		if img.Rect == target {
			return img
		}
		dst := image.NewNRGBA(target)
		copyW := min(img.Rect.Dx(), width)
		copyH := min(img.Rect.Dy(), height)
		if copyW <= 0 || copyH <= 0 {
			return dst
		}
		rowBytes := copyW * 4
		for y := 0; y < copyH; y++ {
			srcOff := y * img.Stride
			dstOff := y * dst.Stride
			copy(dst.Pix[dstOff:dstOff+rowBytes], img.Pix[srcOff:srcOff+rowBytes])
		}
		return dst
	case *image.RGBA:
		if img.Rect == target && isOpaqueRGBA(img, width, height) {
			return &image.NRGBA{Pix: img.Pix, Stride: img.Stride, Rect: img.Rect}
		}
		dst := image.NewNRGBA(target)
		copyW := min(img.Rect.Dx(), width)
		copyH := min(img.Rect.Dy(), height)
		if copyW <= 0 || copyH <= 0 {
			return dst
		}
		rowBytes := copyW * 4
		for y := 0; y < copyH; y++ {
			srcRow := img.Pix[y*img.Stride : y*img.Stride+rowBytes]
			dstRow := dst.Pix[y*dst.Stride : y*dst.Stride+rowBytes]
			for i := 0; i < rowBytes; i += 4 {
				a := srcRow[i+3]
				switch a {
				case 0xff:
					dstRow[i] = srcRow[i]
					dstRow[i+1] = srcRow[i+1]
					dstRow[i+2] = srcRow[i+2]
					dstRow[i+3] = 0xff
				case 0:
					// dstRow is already zero-initialized.
				default:
					c := color.NRGBAModel.Convert(color.RGBA{
						R: srcRow[i],
						G: srcRow[i+1],
						B: srcRow[i+2],
						A: a,
					}).(color.NRGBA)
					dstRow[i] = c.R
					dstRow[i+1] = c.G
					dstRow[i+2] = c.B
					dstRow[i+3] = c.A
				}
			}
		}
		return dst
	default:
		dst := image.NewNRGBA(target)
		b := src.Bounds()
		copyW := min(b.Dx(), width)
		copyH := min(b.Dy(), height)
		if copyW <= 0 || copyH <= 0 {
			return dst
		}
		for y := 0; y < copyH; y++ {
			dstRow := dst.Pix[y*dst.Stride : y*dst.Stride+copyW*4]
			for x := 0; x < copyW; x++ {
				c := color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
				off := x * 4
				dstRow[off] = c.R
				dstRow[off+1] = c.G
				dstRow[off+2] = c.B
				dstRow[off+3] = c.A
			}
		}
		return dst
	}
}

func isOpaqueRGBA(img *image.RGBA, width, height int) bool {
	rowBytes := width * 4
	for y := 0; y < height; y++ {
		row := img.Pix[y*img.Stride : y*img.Stride+rowBytes]
		for i := 3; i < rowBytes; i += 4 {
			if row[i] != 0xff {
				return false
			}
		}
	}
	return true
}

func rgbaAt(img *image.NRGBA, x, y int) (uint8, uint8, uint8, uint8) {
	off := y*img.Stride + x*4
	return img.Pix[off], img.Pix[off+1], img.Pix[off+2], img.Pix[off+3]
}

func colorDelta(r1, g1, b1, a1, r2, g2, b2, a2 uint8) float64 {
	dr := float64(r1) - float64(r2)
	dg := float64(g1) - float64(g2)
	db := float64(b1) - float64(b2)
	da := float64(a1) - float64(a2)
	if a1 == 0 && a2 == 0 {
		return 0
	}
	// YIQ-ish perceptual distance used by pixelmatch
	y := dr*0.29889531 + dg*0.58662247 + db*0.11448223
	i := dr*0.59597799 - dg*0.27417610 - db*0.32180189
	q := dr*0.21147017 - dg*0.52261711 + db*0.31114694
	delta := 0.5053*y*y + 0.299*i*i + 0.1957*q*q
	if da != 0 {
		delta += da * da * 0.2
	}
	return delta
}

func luminanceDelta(r1, g1, b1, a1, r2, g2, b2, a2 uint8) float64 {
	if a1 == 0 && a2 == 0 {
		return 0
	}
	var dr, dg, db float64
	if a1 == 255 && a2 == 255 {
		dr = float64(r1) - float64(r2)
		dg = float64(g1) - float64(g2)
		db = float64(b1) - float64(b2)
	} else {
		fa1 := float64(a1) / 255.0
		fa2 := float64(a2) / 255.0
		dr = float64(r1)*fa1 - float64(r2)*fa2
		dg = float64(g1)*fa1 - float64(g2)*fa2
		db = float64(b1)*fa1 - float64(b2)*fa2
	}
	return dr*0.29889531 + dg*0.58662247 + db*0.11448223
}

func antialiased(img, img2 *image.NRGBA, x, y, width, height, tolerance int) bool {
	if tolerance < 0 {
		tolerance = 0
	}
	r0, g0, b0, a0 := rgbaAt(img, x, y)
	var zeroes int
	var minX, minY, maxX, maxY int
	var minDelta, maxDelta float64
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx == 0 && dy == 0 {
				continue
			}
			nx, ny := x+dx, y+dy
			if nx < 0 || ny < 0 || nx >= width || ny >= height {
				continue
			}
			r1, g1, b1, a1 := rgbaAt(img, nx, ny)
			delta := luminanceDelta(r0, g0, b0, a0, r1, g1, b1, a1)
			if delta == 0 {
				zeroes++
				if zeroes > 2+tolerance {
					return false
				}
			} else if delta < minDelta {
				minDelta = delta
				minX, minY = nx, ny
			} else if delta > maxDelta {
				maxDelta = delta
				maxX, maxY = nx, ny
			}
		}
	}
	if minDelta == 0 || maxDelta == 0 {
		return false
	}
	return (hasManySiblings(img, minX, minY, width, height) && hasManySiblings(img2, minX, minY, width, height)) ||
		(hasManySiblings(img, maxX, maxY, width, height) && hasManySiblings(img2, maxX, maxY, width, height))
}

func hasManySiblings(img *image.NRGBA, x, y, width, height int) bool {
	r0, g0, b0, a0 := rgbaAt(img, x, y)
	zeroes := 0
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx == 0 && dy == 0 {
				continue
			}
			nx, ny := x+dx, y+dy
			if nx < 0 || ny < 0 || nx >= width || ny >= height {
				continue
			}
			r1, g1, b1, a1 := rgbaAt(img, nx, ny)
			if r0 == r1 && g0 == g1 && b0 == b1 && a0 == a1 {
				zeroes++
			}
			if zeroes > 2 {
				return true
			}
		}
	}
	return false
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
