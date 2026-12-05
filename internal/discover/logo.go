package discover

import (
	"image"
	_ "image/png" // logo art is PNG
	"math"
	"os"
)

// Logo art stands in for a title's name on its page (v0.3.2), over the
// strong scrim. Logos come pale, dark or coloured, and a dark one on a
// dark ground can't be read, so each is looked at once: it is used only
// when nearly all of its ink is light enough to read there. Anything else
// keeps the text title.

// logoFloor is the least luminance a logo's ink needs for 4.5:1 against
// the strong scrim over white artwork, its lightest ground (about #363A39).
const logoFloor = 0.36

// logoShare is how much of the ink must be at least that light.
const logoShare = 0.85

// LogoReadable reports whether the PNG at path reads on a dark ground.
func LogoReadable(path string) bool {
	f, err := os.Open(path) //nolint:gosec // a file in the artwork cache
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	img, _, err := image.Decode(f)
	if err != nil {
		return false
	}
	b := img.Bounds()
	// Sample at most about 10,000 pixels.
	step := 1
	for (b.Dx()/step)*(b.Dy()/step) > 10000 {
		step++
	}
	ink, light := 0, 0
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			r, g, bl, a := img.At(x, y).RGBA()
			if a < 0x8000 {
				continue
			}
			ink++
			// Un-premultiply, then relative luminance (WCAG).
			lum := 0.2126*lin(r, a) + 0.7152*lin(g, a) + 0.0722*lin(bl, a)
			if lum >= logoFloor {
				light++
			}
		}
	}
	return ink > 0 && float64(light)/float64(ink) >= logoShare
}

func lin(c, a uint32) float64 {
	v := float64(c) / float64(a)
	if v <= 0.03928 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}
