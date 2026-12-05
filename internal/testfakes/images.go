package testfakes

import (
	"bytes"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
)

// Images serves artwork for any poster or backdrop path: a small PNG in a
// colour picked from the path, darker towards the bottom, so the
// Overview's poster tint (F3) and the heroes have colours to show in
// tests and the dev fakes. No image ever comes from TMDB.
func Images(addr ...string) *httptest.Server {
	return newServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(artwork(r.URL.Path))
	}), addr)
}

// BrightBackdrops are two fixture backdrops that are nearly white (Kestrel
// and Fathom), so a hero's words are tested on bright artwork and
// not only on the dark colours every other path gets (F25, v0.3.0: text on
// a picture may only sit on a scrim).
var BrightBackdrops = []string{"/b812003.jpg", "/b812008.jpg"}

func artwork(path string) []byte {
	// Logo art (v0.3.2): letters on nothing. One pale, one nearly black.
	if strings.HasSuffix(path, LightLogo) {
		return logoArtwork(color.RGBA{244, 240, 228, 255})
	}
	if strings.HasSuffix(path, DarkLogo) {
		return logoArtwork(color.RGBA{14, 16, 18, 255})
	}
	for _, b := range BrightBackdrops {
		if strings.HasSuffix(path, b) {
			return brightArtwork()
		}
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(path))
	hue := float64(h.Sum32()%360) / 60
	img := image.NewRGBA(image.Rect(0, 0, 32, 48))
	for y := 0; y < 48; y++ {
		v := 0.75 - 0.5*float64(y)/48
		c := hsv(hue, 0.65, v)
		for x := 0; x < 32; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// brightArtwork is white with pale yellow bands: about the worst a real
// backdrop does to text laid over it.
func brightArtwork() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 32, 48))
	for y := 0; y < 48; y++ {
		c := color.RGBA{255, 255, 255, 255}
		if (y/6)%2 == 1 {
			c = color.RGBA{255, 247, 194, 255}
		}
		for x := 0; x < 32; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// logoArtwork is a wordmark-shaped PNG: blocks of one colour on a
// transparent ground, three times as wide as it is tall.
func logoArtwork(ink color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 120, 40))
	for y := 8; y < 32; y++ {
		for x := 4; x < 116; x++ {
			// Seven "letters" with gaps between them.
			if (x-4)%16 < 12 {
				img.SetRGBA(x, y, ink)
			}
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// hsv turns a hue (0–6), saturation and value into a colour.
func hsv(h, s, v float64) color.RGBA {
	c := v * s
	x := c * (1 - math.Abs(math.Mod(h, 2)-1))
	var r, g, b float64
	switch int(h) {
	case 0:
		r, g = c, x
	case 1:
		r, g = x, c
	case 2:
		g, b = c, x
	case 3:
		g, b = x, c
	case 4:
		r, b = x, c
	default:
		r, b = c, x
	}
	m := v - c
	to := func(f float64) uint8 { return uint8(math.Round((f + m) * 255)) }
	return color.RGBA{to(r), to(g), to(b), 255}
}
