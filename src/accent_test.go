package main

import (
	"image"
	"image/color"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func solidImage(c color.RGBA) image.Image {
	img := image.NewRGBA(image.Rectangle{Max: image.Point{X: 16, Y: 16}})
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

func TestDominantHue(t *testing.T) {
	if hue, ok := dominantHue(solidImage(color.RGBA{R: 0, G: 0, B: 255, A: 255})); !ok || hue < 230 || hue > 250 {
		t.Errorf("blue hue = %v (ok=%v), want ~240", hue, ok)
	}
	if hue, ok := dominantHue(solidImage(color.RGBA{R: 255, G: 92, B: 76, A: 255})); !ok || hue < 0 || hue > 20 {
		t.Errorf("red-orange hue = %v (ok=%v), want ~7", hue, ok)
	}
	if _, ok := dominantHue(solidImage(color.RGBA{R: 128, G: 128, B: 128, A: 255})); ok {
		t.Errorf("gray should have no dominant hue")
	}
	if _, ok := dominantHue(solidImage(color.RGBA{R: 10, G: 10, B: 12, A: 255})); ok {
		t.Errorf("near-black should have no dominant hue")
	}
}

func TestAccentThemeWhiteAndInactive(t *testing.T) { // white = the no-hue light gray accent
	a := newApp()
	a.theme = ui.LightTheme()
	// No accent hue (e.g. a map without a background): light gray
	// accent with black text on it.
	a.hasAccent = false
	th := a.accentTheme()
	if th.Accent != s.Hex("#d9d9d9") || th.AccentText != s.Hex("#000000") {
		t.Errorf("no-hue accent = %v / text %v, want light gray/black", th.Accent, th.AccentText)
	}
	// Unfocused keeps the accent: InactiveAccent stays zero (unset),
	// in both the white and the retinted clones.
	if th.InactiveAccent.IsSet() {
		t.Errorf("no-hue InactiveAccent = %v, want unset (keeps accent when unfocused)", th.InactiveAccent)
	}
	a.hasAccent = true
	a.accentHue = 210
	th = a.accentTheme()
	if th.InactiveAccent.IsSet() {
		t.Errorf("retinted InactiveAccent = %v, want unset (keeps accent when unfocused)", th.InactiveAccent)
	}
	if th.Accent == s.Hex("#d9d9d9") {
		t.Errorf("retinted Accent = light gray, want the hue color")
	}
}

func TestTitleBarFg(t *testing.T) {
	black, white := s.Hex("#000000"), s.Hex("#ffffff")
	// Bright strip -> black text, dark strip -> white text.
	if txt, btn := titleBarFg(solidImage(color.RGBA{255, 255, 255, 255})); txt != black || btn != black {
		t.Errorf("white bg fg = %v/%v, want black/black", txt, btn)
	}
	if txt, btn := titleBarFg(solidImage(color.RGBA{0, 0, 0, 255})); txt != white || btn != white {
		t.Errorf("black bg fg = %v/%v, want white/white", txt, btn)
	}
	// No image: the gray placeholder (#909090) takes black text.
	if txt, btn := titleBarFg(nil); txt != black || btn != black {
		t.Errorf("placeholder fg = %v/%v, want black/black", txt, btn)
	}
	// Cover crop: a 640x372 image (top half black, bottom half white)
	// displayed at 640x186 center-crops to source y 93..279, so the
	// title strip still samples the black top half.
	img := image.NewRGBA(image.Rectangle{Max: image.Point{X: 640, Y: 372}})
	for y := 0; y < 372; y++ {
		c := color.RGBA{0, 0, 0, 255}
		if y >= 186 {
			c = color.RGBA{255, 255, 255, 255}
		}
		for x := 0; x < 640; x++ {
			img.Set(x, y, c)
		}
	}
	if txt, btn := titleBarFg(img); txt != white || btn != white {
		t.Errorf("cropped-top fg = %v/%v, want white/white", txt, btn)
	}
	if b := stripBrightness(img, 8, 0, 240, titleBarH); b > 0.01 {
		t.Errorf("stripBrightness over black top = %v, want ~0", b)
	}
}

func TestParseFactor(t *testing.T) {
	for in, want := range map[string]float64{"1.25": 1.25, "1.25×": 1.25, "1.25x": 1.25, " 0.5 ": 0.5} {
		if got, ok := parseFactor(in); !ok || got != want {
			t.Errorf("parseFactor(%q) = %v,%v want %v,true", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "abc", "×"} {
		if _, ok := parseFactor(bad); ok {
			t.Errorf("parseFactor(%q) unexpectedly ok", bad)
		}
	}
}
