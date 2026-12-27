package rich

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"image"
	"image/png"
	"strings"
)

type palette struct {
	bg, surface, line, ink, muted string
	accents                       [4]string
}

var light = palette{"#f6f8fc", "#ffffff", "#d6dfeb", "#102238", "#486078", [4]string{"#285cc4", "#087651", "#995300", "#b12e49"}}
var dark = palette{"#101824", "#182535", "#344459", "#f1f5ff", "#a9bed5", [4]string{"#8cbaff", "#62dca9", "#ffc472", "#ff8fa3"}}

func escape(s string) string { return html.EscapeString(clean(s)) }

func (v View) description() string {
	return v.Title + " · " + v.Status + " · " + strings.Join(v.Metrics[:], " · ")
}

func (v View) svg(night bool) string {
	p := light
	if night {
		p = dark
	}
	height := 106
	lines := make([][]string, len(v.Highlights))
	for i, h := range v.Highlights {
		lines[i] = wrapDetail(h.Detail)
		height += 64 + 19*(len(lines[i])-1)
	}
	if len(v.Rows) > 0 {
		height += 32 + len(v.Rows)*68
	}
	if v.Focus[0] != nil {
		height += 198
	}
	var b strings.Builder
	write := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	write(`<svg xmlns="http://www.w3.org/2000/svg" width="880" height="%d" viewBox="0 0 880 %d" role="img" aria-labelledby="title">
<title id="title">%s</title>
<style>
text{font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}
.mono{font-family:ui-monospace,"SFMono-Regular",Consolas,monospace}
@media(prefers-reduced-motion:no-preference){
.flow{animation:travel 1.8s linear 3}
@keyframes travel{to{stroke-dashoffset:-24}}
.frames{animation:show 4s ease-in-out 2}
@keyframes show{0%%,80%%{opacity:1}90%%,100%%{opacity:0}}
.wipe{animation:compare 4s ease-in-out 2}
@keyframes compare{0%%,100%%{transform:translateX(-270px)}35%%,85%%{transform:translateX(0)}}
}
</style>
<rect x=".5" y=".5" width="879" height="%d" rx="16" fill="%s" stroke="%s"/>
`, height, height, escape(v.description()), height-1, p.bg, p.line)
	// The geometric mark and metrics stay anchored across all commands.
	write(`<g transform="translate(22 15) scale(1.3)" fill="#101d37" shape-rendering="crispEdges">%s</g>
<text x="62" y="38" fill="%s" font-weight="700" font-size="21">%s</text>
<text x="856" y="37" text-anchor="end" font-weight="650" fill="%s" font-size="17">%s</text>
<path d="M24 56H856" stroke="%s"/>
`, icons[v.Name], p.ink, escape(v.Title), p.accents[v.Tone], escape(shorten(v.Status, 40)), p.line)
	for i, m := range v.Metrics {
		x := 24 + i*286
		write(`<text x="%d" y="86" fill="%s" font-weight="600" font-size="16">%s</text>`, x, p.ink, escape(shorten(m, 29)))
		if i > 0 {
			write(`<path d="M%d 70v18" stroke="%s"/>`, x-14, p.line)
		}
		if len(v.Rows) > 0 {
			write(`<text x="%d" y="119" fill="%s" font-size="12" font-weight="700" letter-spacing="1.5">%s</text>`, x, p.muted, escape(strings.ToUpper(v.Columns[i])))
		}
	}
	y := 100
	for j, h := range v.Highlights {
		size := 59 + 19*(len(lines[j])-1)
		accent := p.accents[h.Tone]
		write(`<svg x="22" y="%d" width="836" height="%d"><title>%s</title>
<rect x="1" y="1" width="834" height="%d" rx="9" fill="%s" stroke="%s"/>
<rect x="13" y="14" width="4" height="30" rx="2" fill="%s"/>
<text x="28" y="35" fill="%s" font-size="15" font-weight="650">%s</text>
<text x="151" y="24" fill="%s" font-size="17" font-weight="650">%s</text>
`, y, size, escape(h.Title+" · "+h.Detail), size-2, p.surface, p.line, accent, accent, escape(fit(h.Label, 14)), p.ink, escape(fit(h.Title, 70)))
		for i, line := range lines[j] {
			write(`<text x="151" y="%d" fill="%s" font-size="15">%s</text>`, 45+19*i, p.muted, escape(line))
		}
		b.WriteString("</svg>")
		y += size + 5
	}
	for j, row := range v.Rows {
		y := 130 + j*68
		for i, c := range row {
			x := 24 + i*286
			accent := p.accents[c.Tone]
			if v.Flow && i > 0 {
				write(`<path class="flow" d="M%d %dh26" stroke="%s" stroke-width="2" stroke-dasharray="4 4"/>`, x-26, y+29, p.accents[Info])
			}
			write(`<svg x="%d" y="%d" width="261" height="59"><title>%s</title><rect width="260" height="58" rx="9" fill="%s" stroke="%s"/>
<rect x="12" y="13" width="4" height="32" rx="2" fill="%s"/>
<text class="mono" x="25" y="24" font-size="14" font-weight="600" fill="%s">%s</text>
<text x="25" y="44" font-size="13" fill="%s">%s</text></svg>
`, x, y, escape(shorten(c.Label+" · "+c.Detail, 144)), p.surface, p.line, accent, p.ink, escape(fit(c.Label, 25)), p.muted, escape(fit(c.Detail, 27)))
		}
	}
	if v.Focus[0] != nil {
		drawFocus(&b, v.Focus, p, height-194)
	}
	b.WriteString("</svg>\n")
	return b.String()
}

// Reserve two character widths for glyphs outside the ASCII monospace set.
func fit(s string, n int) string {
	for _, r := range s {
		if r >= 0x1100 && (r < 0x2000 || r >= 0x2e80) {
			n /= 2
			break
		}
	}
	return shorten(s, n)
}

// Reuse the measured focus crop. The two static panels remain visible while a
// third comparison wipes between frames and settles on the pixel mask.
func drawFocus(b *strings.Builder, panels [3]image.Image, p palette, y int) {
	for i, title := range []string{"Before", "After", "Pixel difference"} {
		x := 24 + i*286
		fmt.Fprintf(b, `<text x="%d" y="%d" fill="%s" font-size="14" font-weight="600">%s</text>`, x, y+16, p.muted, title)
		var buf bytes.Buffer
		if err := png.Encode(&buf, panels[i]); err != nil {
			return
		}
		fmt.Fprintf(b, `<image id="frame%d" x="%d" y="%d" width="260" height="146" href="data:image/png;base64,%s"/>`, i, x, y+26, base64.StdEncoding.EncodeToString(buf.Bytes()))
	}
	fmt.Fprintf(b, `<clipPath id="window"><rect x="596" y="%d" width="260" height="168"/></clipPath>
<g class="frames" opacity="0" clip-path="url(#window)"><rect x="596" y="%d" width="260" height="168" fill="%s"/>
<text x="596" y="%d" fill="%s" font-size="14" font-weight="600">Before → after</text>
<use href="#frame0" x="572"/>
<clipPath id="reveal"><rect class="wipe" x="596" y="%d" width="260" height="146"/></clipPath>
<g clip-path="url(#reveal)"><rect x="596" y="%d" width="260" height="146" fill="%s"/><use href="#frame1" x="286"/></g></g>`, y, y, p.bg, y+16, p.muted, y+26, y+26, p.bg)
}

// Wrap prose at word boundaries so a long instruction keeps its meaning.
// Full text is also available in the SVG title and the text report.
func wrapDetail(text string) []string {
	lines := []string{""}
	for _, word := range strings.Fields(clean(text)) {
		i := len(lines) - 1
		joined := strings.TrimSpace(lines[i] + " " + word)
		if fit(joined, 78) == joined {
			lines[i] = joined
			continue
		}
		if i == 2 {
			lines[i] += "…"
			break
		}
		if lines[i] == "" {
			lines[i] = fit(word, 78)
		} else {
			lines = append(lines, fit(word, 78))
		}
	}
	return lines
}
