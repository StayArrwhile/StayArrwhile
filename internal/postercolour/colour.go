// Package postercolour works out the Overview's accent from the latest
// arrival's poster (field notes F3, v0.2.2): the poster's dominant colour,
// clamped so it keeps the token palette's 4.5:1 contrast. Status colours
// are never touched; this only stands in for the accent (--brass).
package postercolour

import (
	"fmt"
	"image"
	"image/color"
	"math"
)

// The surfaces the accent is read on (tokens.css), and the ink on the
// primary button. Kept in step with web/src/styles/tokens.css.
var (
	Surfaces = map[string]color.RGBA{
		"--bg":           {0x0a, 0x0f, 0x0e, 255},
		"--panel":        {0x11, 0x18, 0x15, 255},
		"--panel-active": {0x18, 0x21, 0x1d, 255},
		"--sidebar":      {0x07, 0x0b, 0x0a, 255},
	}
	BrassInk = color.RGBA{0x1a, 0x12, 0x04, 255}
)

// Dominant returns the poster's main colour: the hue with the most
// colourful pixels, averaged. Greys, near-blacks and near-whites don't
// count; a poster with little colour returns false.
func Dominant(img image.Image) (color.RGBA, bool) {
	const bins = 24
	var hist [bins]bin
	bounds := img.Bounds()
	step := max(1, max(bounds.Dx(), bounds.Dy())/120)
	var total, colourful float64
	for y := bounds.Min.Y; y < bounds.Max.Y; y += step {
		for x := bounds.Min.X; x < bounds.Max.X; x += step {
			r16, g16, b16, a16 := img.At(x, y).RGBA()
			if a16 < 0x8000 {
				continue
			}
			r, g, b := float64(r16>>8), float64(g16>>8), float64(b16>>8)
			total++
			h, s, v := hsv(r, g, b)
			if s < 0.25 || v < 0.15 || v > 0.97 {
				continue
			}
			w := s * v
			colourful += w
			i := int(h/360*bins) % bins
			hist[i].w += w
			hist[i].r += r * w
			hist[i].g += g * w
			hist[i].b += b * w
		}
	}
	if total == 0 || colourful/total < 0.04 {
		return color.RGBA{}, false
	}
	best := 0
	for i := range hist {
		if sum3(hist[:], i) > sum3(hist[:], best) {
			best = i
		}
	}
	h := hist[best]
	if h.w == 0 {
		return color.RGBA{}, false
	}
	return color.RGBA{uint8(h.r / h.w), uint8(h.g / h.w), uint8(h.b / h.w), 255}, true
}

type bin struct{ w, r, g, b float64 }

// sum3 weighs a hue with half of each neighbour, so a gradient across two
// bins isn't split in two.
func sum3(h []bin, i int) float64 {
	n := len(h)
	return h[(i-1+n)%n].w*0.5 + h[i].w + h[(i+1)%n].w*0.5
}

// Clamp keeps the colour's hue and brings its saturation and lightness into
// the palette's range: it reads at 4.5:1 or more on every dark surface, and
// the button ink reads at 4.5:1 on it. It returns the accent and a lighter
// companion (for --brass-light).
func Clamp(c color.RGBA) (accent, light color.RGBA) {
	h, s, l := hsl(float64(c.R), float64(c.G), float64(c.B))
	s = math.Min(math.Max(s, 0.35), 0.8)
	l = math.Min(math.Max(l, 0.55), 0.78)
	for ; l < 0.95; l += 0.01 {
		if readable(fromHSL(h, s, l)) {
			break
		}
	}
	accent = fromHSL(h, s, l)
	light = fromHSL(h, s*0.9, math.Min(l+0.12, 0.9))
	if !readable(light) {
		light = accent
	}
	return accent, light
}

func readable(c color.RGBA) bool {
	for _, bg := range Surfaces {
		if Contrast(c, bg) < 4.6 { // a little headroom over 4.5 for rounding
			return false
		}
	}
	return Contrast(BrassInk, c) >= 4.6
}

// Contrast is the WCAG contrast ratio of two opaque colours.
func Contrast(a, b color.RGBA) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func luminance(c color.RGBA) float64 {
	ch := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

// Hex formats a colour as #rrggbb.
func Hex(c color.RGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func hsv(r, g, b float64) (h, s, v float64) {
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	v = mx / 255
	if mx == 0 {
		return 0, 0, v
	}
	s = (mx - mn) / mx
	return hue(r, g, b, mx, mn), s, v
}

func hue(r, g, b, mx, mn float64) float64 {
	d := mx - mn
	if d == 0 {
		return 0
	}
	var h float64
	switch mx {
	case r:
		h = math.Mod((g-b)/d, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return h
}

func hsl(r, g, b float64) (h, s, l float64) {
	mx, mn := math.Max(r, math.Max(g, b))/255, math.Min(r, math.Min(g, b))/255
	l = (mx + mn) / 2
	if mx == mn {
		return 0, 0, l
	}
	d := mx - mn
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	return hue(r, g, b, mx*255, mn*255), s, l
}

func fromHSL(h, s, l float64) color.RGBA {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	to := func(v float64) uint8 { return uint8(math.Round(math.Min(math.Max(v+m, 0), 1) * 255)) }
	return color.RGBA{to(r), to(g), to(b), 255}
}
