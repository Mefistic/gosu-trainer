package main

import (
	"fmt"
	"image"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// dominantHue finds the background image's main hue: sampled pixels vote
// into 15° hue bins weighted by saturation (dull, near-black and
// near-white pixels abstain), and the winning bin's saturation-weighted
// circular mean hue wins. ok is false for effectively grayscale images,
// where no hue dominates.
func dominantHue(img image.Image) (hue float64, ok bool) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0, false
	}
	stepX := maxInt(1, w/128)
	stepY := maxInt(1, h/128)
	var votes [24]float64
	type sample struct {
		hue, weight float64
	}
	var samples []sample
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r, g, bl, _ := img.At(x, y).RGBA()
			r8, g8, b8 := float64(r>>8)/255, float64(g>>8)/255, float64(bl>>8)/255
			hueDeg, sat, li := rgbToHSL(r8, g8, b8)
			if sat < 0.25 || li < 0.06 || li > 0.94 {
				continue
			}
			weight := sat * sat
			bin := int(hueDeg/15) % 24
			votes[bin] += weight
			samples = append(samples, sample{hueDeg, weight})
		}
	}
	best, bestVote := -1, 0.0
	for i, v := range votes {
		if v > bestVote {
			best, bestVote = i, v
		}
	}
	if best < 0 || bestVote <= 0 {
		return 0, false
	}
	// Circular mean of the samples in the winning bin (and its neighbours,
	// so a hue straddling a bin edge still averages correctly).
	var sumSin, sumCos, total float64
	for _, smp := range samples {
		bin := int(smp.hue/15) % 24
		d := (bin - best + 24) % 24
		if d > 1 && d < 23 {
			continue
		}
		rad := smp.hue * math.Pi / 180
		sumSin += smp.weight * math.Sin(rad)
		sumCos += smp.weight * math.Cos(rad)
		total += smp.weight
	}
	if total <= 0 {
		return 0, false
	}
	hue = math.Atan2(sumSin, sumCos) * 180 / math.Pi
	if hue < 0 {
		hue += 360
	}
	return hue, true
}

func rgbToHSL(r, g, b float64) (h, s, l float64) {
	max := math.Max(r, math.Max(g, b))
	min := math.Min(r, math.Min(g, b))
	l = (max + min) / 2
	if max == min {
		return 0, 0, l
	}
	d := max - min
	if l > 0.5 {
		s = d / (2 - max - min)
	} else {
		s = d / (max + min)
	}
	switch max {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h * 60, s, l
}

func hslToRGB(h, s, l float64) (r, g, b uint8) {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var fr, fg, fb float64
	switch {
	case h < 60:
		fr, fg, fb = c, x, 0
	case h < 120:
		fr, fg, fb = x, c, 0
	case h < 180:
		fr, fg, fb = 0, c, x
	case h < 240:
		fr, fg, fb = 0, x, c
	case h < 300:
		fr, fg, fb = x, 0, c
	default:
		fr, fg, fb = c, 0, x
	}
	return uint8(math.Round((fr + m) * 255)), uint8(math.Round((fg + m) * 255)), uint8(math.Round((fb + m) * 255))
}

func hexColor(hue, sat, li float64) s.Color {
	r, g, b := hslToRGB(hue, sat, li)
	return s.Hex(fmt.Sprintf("#%02x%02x%02x", r, g, b))
}

// brightnessOf is the perceived brightness (0..1) of an sRGB color.
func brightnessOf(r, g, b uint8) float64 {
	return (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)) / 255
}

// fgForBrightness picks black or white text for the given background
// brightness, for the title bar drawn over the banner.
func fgForBrightness(b float64) s.Color {
	if b >= 0.45 {
		return s.Hex("#000000")
	}
	return s.Hex("#ffffff")
}

// stripBrightness samples a rectangle of the banner as displayed
// (Fit Cover in a winW x (titleBarH+bannerH) box, center-cropped) and
// returns its average brightness. Display coordinates in, source
// pixels sampled through the cover mapping.
func stripBrightness(img image.Image, x0, y0, x1, y1 float64) float64 {
	bounds := img.Bounds()
	w, h := float64(bounds.Dx()), float64(bounds.Dy())
	if w == 0 || h == 0 {
		return 0
	}
	dispW, dispH := float64(winW), float64(titleBarH+bannerH)
	scale := math.Max(dispW/w, dispH/h)
	ox := (w*scale - dispW) / 2
	oy := (h*scale - dispH) / 2
	var sum float64
	count := 0
	for iy := 0; iy < 4; iy++ {
		for ix := 0; ix < 16; ix++ {
			dx := x0 + (x1-x0)*float64(ix)/15
			dy := y0 + (y1-y0)*float64(iy)/3
			sx := bounds.Min.X + int((dx+ox)/scale)
			sy := bounds.Min.Y + int((dy+oy)/scale)
			if sx < bounds.Min.X || sx >= bounds.Max.X || sy < bounds.Min.Y || sy >= bounds.Max.Y {
				continue
			}
			r, g, b, _ := img.At(sx, sy).RGBA()
			sum += brightnessOf(uint8(r>>8), uint8(g>>8), uint8(b>>8))
			count++
		}
	}
	if count == 0 {
		return 0
	}
	return sum / float64(count)
}

// titleBarFg returns the title text and caption button colors for a
// background image: black or white, whichever reads better over the
// part of the banner strip behind each. A nil image means the gray
// placeholder is showing.
func titleBarFg(img image.Image) (text, buttons s.Color) {
	if img == nil {
		fg := fgForBrightness(brightnessOf(0x90, 0x90, 0x90)) // placeholder gray (banner())
		return fg, fg
	}
	// The strip the title bar sits on is the banner blurred and
	// darkened by 15% (titleFrost in main.go): sample accordingly.
	text = fgForBrightness(stripBrightness(img, 8, 0, 240, titleBarH) * 0.85)
	buttons = fgForBrightness(stripBrightness(img, winW-100, 0, winW, titleBarH) * 0.85)
	return text, buttons
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// accentTheme is the window theme with its accent (sliders, Create
// button, focus rings) retinted to the loaded background's main hue.
// With no saturated hue in the background (including maps with no
// background at all) the accent is light gray with black text on it.
//
// InactiveAccent is left zero in every clone: MyGo fades accents to
// InactiveAccent when the window is unfocused, and a zero
// InactiveAccent means "keep the accent", so the app looks the same
// focused and unfocused.
func (a *app) accentTheme() *ui.Theme {
	base := a.theme
	if base == nil {
		return base
	}
	th := *base
	th.InactiveAccent = s.Color{}
	if !a.hasAccent {
		th.Accent = s.Hex("#d9d9d9")
		th.AccentHover = s.Hex("#c6c6c6")
		th.AccentPressed = s.Hex("#b3b3b3")
		th.AccentText = s.Hex("#000000")
		return &th
	}
	var accent, hover, pressed float64 // lightnesses
	if base.Dark {
		accent, hover, pressed = 0.55, 0.47, 0.39
	} else {
		accent, hover, pressed = 0.45, 0.38, 0.31
	}
	th.Accent = hexColor(a.accentHue, 0.65, accent)
	th.AccentHover = hexColor(a.accentHue, 0.65, hover)
	th.AccentPressed = hexColor(a.accentHue, 0.65, pressed)
	return &th
}
