package pngdiff

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"sort"
)

// Spatial describes the pixels counted by the existing comparison. Origin is
// the top left of the padded canvas. Counts exclude filtered antialiasing.
type Spatial struct {
	SizeChange      *SizeChange `json:"size_change,omitempty"`
	Width           int         `json:"width,omitempty"`
	Height          int         `json:"height,omitempty"`
	RegionCount     int         `json:"region_count"`
	Regions         []Region    `json:"regions,omitempty"`
	IgnoredAAPixels int         `json:"ignored_aa_pixels"`
}

type SizeChange struct {
	BaseWidth  int `json:"base_width"`
	BaseHeight int `json:"base_height"`
	HeadWidth  int `json:"head_width"`
	HeadHeight int `json:"head_height"`
}

type Shift struct {
	DX int `json:"dx"`
	DY int `json:"dy"`
}

type Region struct {
	Shift      *Shift `json:"shift,omitempty"`
	X          int    `json:"x"`
	Y          int    `json:"y"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	DiffPixels int    `json:"diff_pixels"`
	Position   string `json:"position"`
}

// Group neighboring occupied tiles, including diagonals, to keep glyphs
// together. Retain the actual pixel bounds so even a 1px shift is locatable.
const tileSize = 8

type tile struct {
	bounds image.Rectangle
	count  int
}

type grid struct {
	cols  int
	tiles []tile
}

func (g *grid) add(x, y, width, height int) {
	if g.tiles == nil {
		g.cols = (width + tileSize - 1) / tileSize
		g.tiles = make([]tile, g.cols*((height+tileSize-1)/tileSize))
	}
	t := &g.tiles[y/tileSize*g.cols+x/tileSize]
	t.count++
	t.bounds = t.bounds.Union(image.Rect(x, y, x+1, y+1))
}

func (g *grid) summarize(width, height, ignored int) Spatial {
	s := Spatial{Width: width, Height: height, IgnoredAAPixels: ignored}
	var stack []int
	for i, start := range g.tiles {
		if start.count == 0 {
			continue
		}
		s.RegionCount++
		stack = append(stack, i)
		g.tiles[i].count = 0
		group := start
		for len(stack) > 0 {
			idx := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			column := idx % g.cols
			for y := max(0, idx/g.cols-1); y <= min(len(g.tiles)/g.cols-1, idx/g.cols+1); y++ {
				for x := max(0, column-1); x <= min(g.cols-1, column+1); x++ {
					j := y*g.cols + x
					t := &g.tiles[j]
					if t.count == 0 {
						continue
					}
					group.count += t.count
					group.bounds = group.bounds.Union(t.bounds)
					stack = append(stack, j)
					t.count = 0
				}
			}
		}
		b := group.bounds
		r := Region{X: b.Min.X, Y: b.Min.Y, Width: b.Dx(), Height: b.Dy(), DiffPixels: group.count}
		// Keep only the largest five, breaking ties by tile scan order.
		pos := sort.Search(len(s.Regions), func(i int) bool { return s.Regions[i].DiffPixels < r.DiffPixels })
		if pos < 5 {
			if len(s.Regions) < 5 {
				s.Regions = append(s.Regions, Region{})
			}
			copy(s.Regions[pos+1:], s.Regions[pos:])
			s.Regions[pos] = r
		}
	}
	for i, r := range s.Regions {
		col := (2*r.X + r.Width) * 3 / (2 * width)
		row := (2*r.Y + r.Height) * 3 / (2 * height)
		s.Regions[i].Position = [3][3]string{
			{"top left", "top center", "top right"},
			{"middle left", "center", "middle right"},
			{"bottom left", "bottom center", "bottom right"},
		}[row][col]
	}
	return s
}

// focusImage puts the largest change in context. Sample large crops at a
// bounded size so a full-screen change never triples the image memory budget.
// Use the original images to preserve transparency and color.
func focusImage(r Region, base, head image.Image, diff *image.NRGBA) (*image.NRGBA, [3]image.Image) {
	crop := image.Rect(r.X, r.Y, r.X+r.Width, r.Y+r.Height).Inset(-40).Intersect(diff.Bounds())
	scale := max(1, max((crop.Dx()+511)/512, (crop.Dy()+383)/384))
	w, h := (crop.Dx()+scale-1)/scale, (crop.Dy()+scale-1)/scale
	const gap = 6
	out := image.NewNRGBA(image.Rect(0, 0, 3*w+2*gap, h))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.NRGBA{R: 32, G: 38, B: 46, A: 255}), image.Point{}, draw.Src)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			px, py := crop.Min.X+x*scale, crop.Min.Y+y*scale
			out.Set(x, y, base.At(px, py))
			out.Set(x+w+gap, y, head.At(px, py))
			// Pool diff markers so even a one-pixel line remains visible
			// when the preview is reduced. Full measurements stay unscaled.
			marker := diff.NRGBAAt(px, py)
			if scale > 1 {
				for sy := py; sy < min(py+scale, crop.Max.Y); sy++ {
					for sx := px; sx < min(px+scale, crop.Max.X); sx++ {
						c := diff.NRGBAAt(sx, sy)
						if c.A == 255 && c.G == 0 {
							marker = c
						}
					}
				}
			}
			out.SetNRGBA(x+2*(w+gap), y, marker)
		}
	}
	var panels [3]image.Image
	for i := range panels {
		x := i * (w + gap)
		panels[i] = out.SubImage(image.Rect(x, 0, x+w, h))
	}
	return out, panels
}

// detectShift reports only translations that reproduce the foreground exactly.
// A uniform border in both frames must isolate the content from its neighbors.
func detectShift(r Region, base, head *image.NRGBA) *Shift {
	area := image.Rect(r.X, r.Y, r.X+r.Width, r.Y+r.Height).Inset(-2)
	if !area.In(base.Bounds()) {
		return nil
	}
	background := base.NRGBAAt(area.Min.X, area.Min.Y)
	foreground := func(img *image.NRGBA) image.Rectangle {
		var b image.Rectangle
		for y := area.Min.Y; y < area.Max.Y; y++ {
			for x := area.Min.X; x < area.Max.X; x++ {
				if img.NRGBAAt(x, y) == background {
					continue
				}
				if x == area.Min.X || y == area.Min.Y || x == area.Max.X-1 || y == area.Max.Y-1 {
					return image.Rectangle{}
				}
				b = b.Union(image.Rect(x, y, x+1, y+1))
			}
		}
		return b
	}
	a, b := foreground(base), foreground(head)
	if a.Empty() || a.Size() != b.Size() || a.Min == b.Min {
		return nil
	}
	for y := 0; y < a.Dy(); y++ {
		i, j := base.PixOffset(a.Min.X, a.Min.Y+y), head.PixOffset(b.Min.X, b.Min.Y+y)
		if !bytes.Equal(base.Pix[i:i+4*a.Dx()], head.Pix[j:j+4*b.Dx()]) {
			return nil
		}
	}
	return &Shift{DX: b.Min.X - a.Min.X, DY: b.Min.Y - a.Min.Y}
}
