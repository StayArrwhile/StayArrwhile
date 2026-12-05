package postercolour

import (
	"image"
	"image/color"
	"testing"
)

func solid(w, h int, fill func(x, y int) color.RGBA) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, fill(x, y))
		}
	}
	return img
}

func TestDominantPicksTheMainHue(t *testing.T) {
	// Mostly a deep red poster with a blue strip and dark edges.
	img := solid(100, 150, func(x, y int) color.RGBA {
		switch {
		case y < 10 || y > 140:
			return color.RGBA{5, 5, 5, 255}
		case x < 20:
			return color.RGBA{30, 60, 200, 255}
		default:
			return color.RGBA{180, 30, 40, 255}
		}
	})
	c, ok := Dominant(img)
	if !ok {
		t.Fatal("no colour found")
	}
	if c.R < 150 || c.G > 60 || c.B > 70 {
		t.Errorf("dominant = %v, want the red", c)
	}
}

func TestDominantGreyHasNoColour(t *testing.T) {
	img := solid(60, 90, func(x, y int) color.RGBA {
		v := uint8((x * 4) % 256)
		return color.RGBA{v, v, v, 255}
	})
	if c, ok := Dominant(img); ok {
		t.Errorf("a grey poster gave %v", c)
	}
}

// Every clamped colour keeps the token palette's contrast: 4.5:1 or more
// as text on --bg, --panel and --panel-active, and --brass-ink on it (the
// primary button), whatever the poster's colour (DESIGN-SYSTEM §5).
func TestClampKeepsContrast(t *testing.T) {
	inputs := []color.RGBA{
		{180, 30, 40, 255}, {20, 10, 90, 255}, {0, 0, 255, 255}, {255, 255, 0, 255},
		{250, 240, 230, 255}, {40, 90, 20, 255}, {120, 0, 120, 255}, {0, 200, 200, 255},
		{90, 60, 30, 255}, {255, 0, 0, 255}, {10, 12, 14, 255}, {230, 120, 160, 255},
	}
	for r := 0; r < 256; r += 51 {
		for g := 0; g < 256; g += 51 {
			for b := 0; b < 256; b += 51 {
				inputs = append(inputs, color.RGBA{uint8(r), uint8(g), uint8(b), 255})
			}
		}
	}
	for _, in := range inputs {
		acc, light := Clamp(in)
		for _, c := range []color.RGBA{acc, light} {
			for name, bg := range Surfaces {
				if got := Contrast(c, bg); got < 4.5 {
					t.Errorf("%v → %v on %s: %.2f:1", in, c, name, got)
				}
			}
			if got := Contrast(BrassInk, c); got < 4.5 {
				t.Errorf("%v → %v under brass ink: %.2f:1", in, c, got)
			}
		}
	}
}

func TestClampKeepsTheHue(t *testing.T) {
	acc, _ := Clamp(color.RGBA{120, 20, 30, 255}) // a dark red
	if acc.R <= acc.G || acc.R <= acc.B {
		t.Errorf("dark red became %v", acc)
	}
	acc, _ = Clamp(color.RGBA{20, 40, 160, 255}) // a deep blue
	if acc.B <= acc.R || acc.B <= acc.G {
		t.Errorf("deep blue became %v", acc)
	}
}

func TestHex(t *testing.T) {
	if got := Hex(color.RGBA{232, 176, 75, 255}); got != "#e8b04b" {
		t.Errorf("Hex = %s", got)
	}
}
