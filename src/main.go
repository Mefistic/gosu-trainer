package main

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"  // background accent sampling
	_ "image/jpeg" // background accent sampling
	_ "image/png"  // background accent sampling
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/bmp"  // ui.DecodeBitmap decodes BMP backgrounds
	_ "golang.org/x/image/webp" // ui.DecodeBitmap decodes WebP backgrounds
)

// app is the state the window shows, in signals: the elements that show
// them change as they do. maps, bpmLo/bpmHi and bg are plain fields read
// only when the editor is (re)built on the main thread, i.e. whenever
// generation changes.
type app struct {
	ctx *ui.Context
	win *mygo.Window

	loaded     *ui.Signal[bool]
	generation *ui.Signal[int]
	hp         *ui.Signal[float64]
	cs         *ui.Signal[float64]
	ar         *ui.Signal[float64]
	od         *ui.Signal[float64]
	bpm        *ui.Signal[float64]
	hpText     *ui.Signal[string]
	csText     *ui.Signal[string]
	arText     *ui.Signal[string]
	odText     *ui.Signal[string]
	bpmText    *ui.Signal[string]
	factorText *ui.Signal[string]
	pitch      *ui.Signal[bool]
	status     *ui.Signal[string]
	statusErr  *ui.Signal[bool]

	maps  []Beatmap
	bpmLo float64
	bpmHi float64
	bg    *ui.Signal[ui.ImageSource]
	// theme is the window's own theme, captured in view(); accentHue /
	// hasAccent are the loaded background's main hue (accent.go).
	theme     *ui.Theme
	accentHue float64
	hasAccent bool
	// arScaled/odScaled: AR/OD follow the BPM rate (from the map's
	// original values, scale.go) until the user edits them by hand,
	// which stops the scaling for that attribute (funorange's
	// ScaleAR/ScaleOD). lastAuto* is the last value the scaling set.
	arScaled   bool
	odScaled   bool
	lastAutoAR float64
	lastAutoOD float64
	// titleFgText/titleFgBtn are the title bar's text/button colors
	// over the banner (black or white by its brightness, accent.go);
	// recomputed on every load. Over the plain starter background
	// titleColor falls back to the palette instead.
	titleFgText s.Color
	titleFgBtn  s.Color
}

func newApp() *app {
	return &app{
		loaded:      ui.NewSignal(false),
		generation:  ui.NewSignal(0),
		hp:          ui.NewSignal(5.0),
		cs:          ui.NewSignal(5.0),
		ar:          ui.NewSignal(5.0),
		od:          ui.NewSignal(5.0),
		bpm:         ui.NewSignal(120.0),
		hpText:      ui.NewSignal("5"),
		csText:      ui.NewSignal("5"),
		arText:      ui.NewSignal("5"),
		odText:      ui.NewSignal("5"),
		bpmText:     ui.NewSignal("120"),
		factorText:  ui.NewSignal("1.00\u00d7"),
		pitch:       ui.NewSignal(false),
		status:      ui.NewSignal(""),
		statusErr:   ui.NewSignal(false),
		bg:          ui.NewSignal[ui.ImageSource](nil),
		bpmLo:       60,
		bpmHi:       240,
		arScaled:    true,
		odScaled:    true,
		lastAutoAR:  5,
		lastAutoOD:  5,
		titleFgText: s.Palette.Text,
		titleFgBtn:  s.Palette.Text,
	}
}

var (
	muted = s.TextColor(s.Palette.TextMuted)
	big   = s.Of(s.FontSize(28))
)

// view makes the window's interface. It runs once, as the window opens.
func (a *app) view() {
	a.ctx = ui.Current()
	// Captured once on purpose (the base for accentTheme clones).
	a.theme = ui.Untrack(func() *ui.Theme { return ui.Current().Theme() })
	if a.theme != nil {
		// Tooltips show at once instead of after the default 0.6s
		// rest (a negative delay means immediate in MyGo). The DT
		// warning badge is the only tooltip, and it should explain
		// itself the moment it is hovered.
		a.theme.TooltipDelay = -time.Second
		// No accent fade when the window is unfocused: a zero
		// InactiveAccent keeps the accent color as-is (accentTheme
		// does the same for its clones). The whole app, title bar
		// included, looks identical focused and unfocused.
		a.theme.InactiveAccent = s.Color{}
	}
	// Keep each slider's text field and value in step, both ways.
	a.watchField(a.hp, a.hpText, func() float64 { return 0 }, func() float64 { return 10 })
	a.watchField(a.cs, a.csText, func() float64 { return 0 }, func() float64 { return 10 })
	a.watchField(a.ar, a.arText, func() float64 { return 0 }, func() float64 { return 11 })
	a.watchField(a.od, a.odText, func() float64 { return 0 }, func() float64 { return 11 })
	// The BPM typed field (and the rate field) accept far more than
	// the slider's 0.5x-2x: 0.01x-1000x of the original BPM.
	a.watchField(a.bpm, a.bpmText, a.bpmInputLo, a.bpmInputHi)
	a.watchFactor()
	a.watchRateScaling()

	// The banner is the back layer of this Box, absolutely positioned
	// across the top (title bar included); the column in front of it
	// is transparent there, so the map background extends all the way
	// to the top of the window. The editor reserves the same space
	// with a spacer, keeping every control where it was.
	ui.Box().
		Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).
		OnFileDrop(func(files []string) { a.loadPaths(files) }).
		Children(func() {
			ui.Show(a.loaded, func() {
				ui.DynamicOn(func() int { return a.generation.Get() }, func(int) { a.banner(); a.titleFrost() })
			})
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				a.titleBar()
				ui.Show(a.loaded, a.editorView, a.starterView)
			})
		})
}

// titleColor is the title bar foreground: over the banner it is the
// black/white picked for that strip's brightness (titleBarFg); over
// the plain starter background it is the palette's text colors. The
// loaded/generation reads make the style rebuild on every load.
func (a *app) titleColor(buttons bool) s.Color {
	a.loaded.Get()
	a.generation.Get()
	if !a.loaded.Peek() {
		if buttons {
			return s.Palette.Text
		}
		return s.Palette.TextMuted
	}
	if buttons {
		return a.titleFgBtn
	}
	return a.titleFgText
}

// titleBar is the app-drawn bar of the integrated title bar (the window
// is frameless, so the view draws its own minimize/close buttons): a
// press on it drags the window. There is no maximize button — resizing
// is disabled. The buttons mimic a normal Windows title bar: 46x36,
// flush against the top-right corner, no visible box until hovered —
// a light wash for minimize, red with a white glyph for close.
func (a *app) titleBar() {
	ui.Row().DragWindow().
		Style(s.Height(titleBarH), s.Padding(0, 0, 0, 12), s.Align(s.Center), s.Gap(0)).
		Children(func() {
			ui.Text("gosu trainer").Style(s.FontSize(13), s.TextColor(func() s.Color { return a.titleColor(false) }), s.Grow(1))
			captionButton := func(extra ...s.Attr) []s.Attr {
				base := []s.Attr{
					s.Width(46), s.Height(36), s.Padding(0), s.Radius(0),
					s.Background(s.Transparent), s.BorderWidth(0),
					s.TextColor(func() s.Color { return a.titleColor(true) }),
				}
				return append(base, extra...)
			}
			ui.Button("—").
				Style(captionButton(s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)))...).
				OnClick(func() {
					if a.win != nil {
						a.win.Minimize()
					}
				})
			ui.Button("✕").
				Style(captionButton(s.Hover(s.Background(s.Hex("#e81123")), s.TextColor(s.Hex("#ffffff"))))...).
				OnClick(func() {
					if a.win != nil {
						a.win.Close()
					}
				})
		})
}

// watchField syncs a slider value and its typed field: typing a number
// sets the value (clamped), and moving the slider rewrites the field —
// except when the field already shows that value, so typing is never
// reformatted mid-edit.
func (a *app) watchField(v *ui.Signal[float64], text *ui.Signal[string], lo, hi func() float64) {
	ui.Watch(v.Get, func(nv, _ float64) {
		if cur, err := parseNum(text.Peek()); err == nil && cur == nv {
			return
		}
		text.Set(fmtNum(nv, 1))
	})
	ui.Watch(text.Get, func(s string, _ string) {
		if n, err := parseNum(s); err == nil {
			v.Set(clampf(n, lo(), hi()))
		}
	})
}

func parseNum(s string) (float64, error) {
	return strconv.ParseFloat(strings.TrimSpace(s), 64)
}

// parseFactor parses the factor field: "1.25", "1.25×" and "1.25x" all work.
func parseFactor(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "\u00d7")
	s = strings.TrimSuffix(s, "x")
	s = strings.TrimSuffix(s, "X")
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return n, err == nil
}

func formatFactor(f float64) string {
	return fmt.Sprintf("%.2f\u00d7", f)
}

// watchFactor keeps the editable factor field ("1.25×") in step with the
// BPM both ways: moving the slider or typing a BPM rewrites it, and
// typing a factor sets the BPM to original × factor (clamped). The
// field is not reformatted while it already parses to the current
// factor, so typing more precise values (1.038) is not clobbered.
func (a *app) watchFactor() {
	ui.Watch(a.bpm.Get, func(_, _ float64) {
		if cur, ok := parseFactor(a.factorText.Peek()); ok && math.Abs(cur-a.factor()) < 0.0005 {
			return
		}
		a.factorText.Set(formatFactor(a.factor()))
	})
	ui.Watch(a.factorText.Get, func(s string, _ string) {
		f, ok := parseFactor(s)
		if !ok || len(a.maps) == 0 || !a.maps[0].HasBPM {
			return
		}
		// Not our own formatting coming back: the BPM watcher above
		// rewrites this field to the canonical 2dp factor, which can
		// differ from the exact factor (121 BPM at 120 orig formats
		// as 1.01x). Feeding that back would snap every BPM to the
		// 0.01x grid — the BPM wheel/typing must be able to land on
		// exact BPMs between grid points.
		if strings.TrimSpace(s) == formatFactor(a.factor()) || math.Abs(f-a.factor()) < 0.0005 {
			return
		}
		lo, hi := a.bpmInputRange()
		target := clampf(a.maps[0].OriginalBPM*f, lo, hi)
		if target != a.bpm.Peek() {
			a.bpm.Set(target)
		}
	})
}

func clampf(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(v, hi))
}

// formatField runs on Enter in a field: canonicalise its text to the
// (clamped) value, or restore the value if the text is not a number.
func formatField(v *ui.Signal[float64], text *ui.Signal[string], lo, hi float64) {
	if n, err := parseNum(text.Peek()); err == nil {
		n = clampf(n, lo, hi)
		v.Set(n)
		text.Set(fmtNum(n, 1))
		return
	}
	text.Set(fmtNum(v.Peek(), 1))
}

// wheelSteps turns accumulated wheel distance into whole steps: one
// notch (40 DIPs) is one step up, scrolling down steps down. It returns
// the signed step count and folds the consumed distance into acc.
func wheelSteps(acc *float32, dy float32) int {
	*acc += dy
	steps := 0
	for *acc <= -40 {
		steps++
		*acc += 40
	}
	for *acc >= 40 {
		steps--
		*acc -= 40
	}
	return steps
}

// scrollNotches turns a scroll event into whole steps: a precise
// (trackpad) stream is accumulated by wheelSteps, while a wheel's
// discrete notches are exactly one step whatever distance they
// report (some mice report two lines per notch). Zero means the
// event carries no vertical scroll.
func scrollNotches(acc *float32, ev ui.ScrollEvent) int {
	_, dy := ev.Distance()
	if dy == 0 {
		return 0
	}
	if ev.Precise {
		return wheelSteps(acc, dy)
	}
	if dy < 0 {
		return 1
	}
	return -1
}

// wheelHandler makes a slider respond to the wheel over it: one notch
// moves it by step. It takes the scroll, so the page does not scroll.
func wheelHandler(v *ui.Signal[float64], step float64, lo, hi func() float64) func(ui.ScrollEvent) bool {
	var acc float32
	return func(ev ui.ScrollEvent) bool {
		if _, dy := ev.Distance(); dy == 0 {
			return false
		}
		if n := scrollNotches(&acc, ev); n != 0 {
			moved := math.Round((v.Peek()+float64(n)*step)*10) / 10
			v.Set(clampf(moved, lo(), hi()))
		}
		return true
	}
}

// bpmInputRange is the range the typed BPM/rate fields accept:
// 0.01x-1000x of the original BPM, far beyond the slider's 0.5x-2x
// (bpmLo/bpmHi). Before a map loads it falls back to the slider
// range.
func (a *app) bpmInputRange() (lo, hi float64) {
	if len(a.maps) > 0 && a.maps[0].HasBPM && a.maps[0].OriginalBPM > 0 {
		return a.maps[0].OriginalBPM * 0.01, a.maps[0].OriginalBPM * 1000
	}
	return a.bpmLo, a.bpmHi
}

func (a *app) bpmInputLo() float64 { lo, _ := a.bpmInputRange(); return lo }
func (a *app) bpmInputHi() float64 { _, hi := a.bpmInputRange(); return hi }

// rateWheelHandler is the wheel for the BPM slider and the factor
// (rate) field: one notch moves the rate by 0.01x, i.e. the BPM by
// 1% of the original BPM, clamped to [lo, hi] (the slider's range
// on the slider, the typed fields' wider range on the rate field).
// (The BPM's own typed field still steps by exactly 1 BPM.)
func (a *app) rateWheelHandler(lo, hi func() float64) func(ui.ScrollEvent) bool {
	var acc float32
	return func(ev ui.ScrollEvent) bool {
		if _, dy := ev.Distance(); dy == 0 {
			return false
		}
		n := scrollNotches(&acc, ev)
		if n == 0 || len(a.maps) == 0 || !a.maps[0].HasBPM || a.maps[0].OriginalBPM <= 0 {
			return true
		}
		orig := a.maps[0].OriginalBPM
		nf := math.Round((a.factor()+float64(n)*0.01)*100) / 100
		a.bpm.Set(clampf(orig*nf, lo(), hi()))
		return true
	}
}

// starterView is the page before any .osu is loaded.
func (a *app) starterView() {
	ui.Column().
		Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(16)).
		Children(func() {
			ui.Text("select .osu").Style(big)
			ui.Button("open").
				Style(s.Width(240), s.Height(56)).
				OnClick(a.openDialog)
			a.statusText()
		})
}

// editorView rebuilds its contents whenever generation changes (a new set
// was loaded), because slider ranges and the background depend on the map.
func (a *app) editorView() {
	ui.DynamicOn(func() int { return a.generation.Get() }, func(int) {
		// Themed retints the accent (sliders, Create) to the loaded
		// background's main hue; transparent so the window background
		// behind shows through unchanged.
		ui.Themed(a.accentTheme).Style(s.Grow(1), s.Background(s.Transparent)).Children(func() {
			// Spacer where the banner sits (the banner itself is the
			// window's back layer now, extending behind the title bar).
			ui.Box().Style(s.Width(s.Fill), s.Height(bannerH))
			ui.Column().Style(s.Grow(1), s.Padding(16), s.Gap(10)).Children(func() {
				ui.Text(a.note()).Style(s.FontSize(12), muted)
				// The first map's originals drive the per-slider reset
				// icons: modified means away from the original (for
				// AR/OD: away from the rate-scaled original, so pure
				// rate scaling does not count as modified).
				var m Beatmap
				if len(a.maps) > 0 {
					m = a.maps[0]
				}
				rate := func() float64 {
					if m.HasBPM && m.OriginalBPM > 0 {
						return a.bpm.Get() / m.OriginalBPM
					}
					return 1
				}
				a.sliderRow("hp", a.hp, a.hpText, 0, 10,
					func() bool { return changed(a.hp.Get(), m.HP) },
					func() { a.hp.Set(m.HP) })
				a.sliderRow("cs", a.cs, a.csText, 0, 10,
					func() bool { return changed(a.cs.Get(), m.CS) },
					func() { a.cs.Set(m.CS) })
				a.sliderRow("ar", a.ar, a.arText, 0, 11,
					func() bool { return changed(a.ar.Get(), scaledAR(m.AR, rate())) },
					func() {
						a.arScaled, a.lastAutoAR = true, scaledAR(m.AR, rate())
						a.ar.Set(a.lastAutoAR)
					})
				a.sliderRow("od", a.od, a.odText, 0, 11,
					func() bool { return changed(a.od.Get(), scaledOD(m.OD, rate())) },
					func() {
						a.odScaled, a.lastAutoOD = true, scaledOD(m.OD, rate())
						a.od.Set(a.lastAutoOD)
					})

				ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.Text("bpm").Style(s.FontSize(16), s.Width(34))
					ui.StepSlider(a.bpm, a.bpmLo, a.bpmHi, 0.1).
						Label("bpm").
						Style(s.Grow(1)).
						OnScroll(a.rateWheelHandler(func() float64 { return a.bpmLo }, func() float64 { return a.bpmHi }))
					a.resetIcon("bpm",
						func() bool { return m.HasBPM && changed(a.bpm.Get(), m.OriginalBPM) },
						func() {
							if m.HasBPM {
								a.bpm.Set(m.OriginalBPM)
							}
						})
					ui.TextInput(a.bpmText).
						OnSubmit(func() {
							lo, hi := a.bpmInputRange()
							formatField(a.bpm, a.bpmText, lo, hi)
						}).
						OnScroll(wheelHandler(a.bpm, 1, a.bpmInputLo, a.bpmInputHi)).
						Label("bpm input").
						Style(s.Width(72))
					ui.TextInput(a.factorText).
						OnSubmit(func() { a.factorText.Set(formatFactor(a.factor())) }).
						OnScroll(a.rateWheelHandler(a.bpmInputLo, a.bpmInputHi)).
						Label("rate input").
						Style(s.Width(64))
					ui.Checkbox(a.pitch, "pitch")
				})

				ui.Row().Style(s.Gap(12)).Children(func() {
					ui.Button("reset").
						Style(s.Grow(1), s.Height(56)).
						OnClick(a.resetSliders)
					// The Box wraps Create so the DT warning badge can sit
					// at its top-right corner (AR or OD above 10: the
					// written map is DT-compensated, see createGroup).
					ui.Box().Style(s.Grow(2), s.Height(56)).Children(func() {
						ui.PrimaryButton("create").
							Style(s.Width(s.Fill), s.Height(56)).
							OnClick(a.create)
						ui.Show(func() bool { return a.ar.Get() > 10 || a.od.Get() > 10 }, func() {
							ui.Box().
								Style(s.Position(s.Absolute), s.Top(5), s.Right(8), s.Width(18), s.Height(18), s.Radius(9), s.Background(s.Palette.Warning), s.Align(s.Center), s.Justify(s.Center)).
								Tooltip(func() string {
									if a.pitch.Get() {
										return "this beatmap must be played with nc"
									}
									return "this beatmap must be played with dt"
								}).
								Children(func() {
									ui.Text("!").Style(s.FontSize(12), s.TextColor(s.Hex("#ffffff")))
								})
						})
					})
				})

				// statusText takes no space while empty. No spacer: the
				// window height is sized so this button's bottom gap equals
				// the side padding (16) and it sits directly below Create
				// (winH comment in main()).
				a.statusText()
				ui.Button("open another file").
					Style(s.Width(s.Fill), s.Height(56)).
					OnClick(a.openDialog)
			})
		})
	})
}

// bannerH is the banner's height below the title bar; the banner
// overlay itself spans titleBarH+bannerH, from the very top of the
// window down to where the editor content starts.
const (
	titleBarH = 36
	bannerH   = 150
)

func (a *app) banner() {
	overlay := []s.Attr{s.Position(s.Absolute), s.Top(0), s.Width(s.Fill), s.Height(titleBarH + bannerH)}
	if a.bg.Peek() != nil {
		ui.Image(a.bg).
			Fit(ui.Cover).
			Style(overlay...)
		return
	}
	// No background in the set: a gray placeholder, with the little
	// picture glyph drawn in light gray (the cut-outs take the
	// placeholder's own gray, #909090 — titleBarFg samples the same
	// color for the title bar).
	ui.Box().
		Style(append(overlay, s.Background(s.Hex("#909090")))...).
		Draw(func(p *ui.Painter, r ui.Rect) {
			gray := s.Hex("#e6e6e6")
			icon := ui.Rect{
				X: r.X + r.W/2 - 46, Y: r.Y + r.H/2 - 36, W: 92, H: 72,
			}
			p.Fill(icon, gray, 6)
			var sun ui.Path
			sun.Circle(icon.X+34, icon.Y+22, 7)
			p.FillPath(&sun, s.Hex("#909090"))
			bottom := icon.Y + icon.H
			var mtn ui.Path
			mtn.MoveTo(icon.X+14, bottom-12).
				LineTo(icon.X+40, bottom-38).
				LineTo(icon.X+56, bottom-24).
				LineTo(icon.X+68, bottom-32).
				LineTo(icon.X+icon.W-14, bottom-12).
				Close()
			p.FillPath(&mtn, s.Hex("#909090"))
		})
}

// titleFrost is the frosted-glass strip over the banner's top,
// behind the title bar: a second copy of the banner, blurred and
// clipped to the title bar's height, slightly darkened, so the
// banner visibly continues behind the title bar as frosted glass
// while the title text and caption buttons above it stay sharp.
// (A backdrop-blur material on the title bar itself showed nothing
// on this machine, so the blur is baked into this copy instead;
// titleBarFg in accent.go samples with the same 0.85 darkening.
// The blur is solid across the strip (no fade toward its top edge).)
func (a *app) titleFrost() {
	strip := []s.Attr{s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0),
		s.Height(titleBarH), s.Overflow(s.Clip)}
	if a.bg.Peek() != nil {
		ui.Box().Style(strip...).IgnoreInput(true).Children(func() {
			// The blurred layer extends 40px above the strip and
			// carries a second copy of the banner there (under the
			// aligned copy, which covers it from y=0 down): a blur
			// fades out within ~3 sigma of its content's edge, and
			// the banner's top edge is the window's top, so without
			// content above the strip the frost would fade toward
			// the top instead of covering the strip solidly. The
			// pad copy is only ever seen through the blur.
			ui.Box().
				Style(s.Position(s.Absolute), s.Top(-40), s.Left(0), s.Right(0),
					s.Height(titleBarH+bannerH+40)).
				Blur(10.0).
				Children(func() {
					ui.Image(a.bg).Fit(ui.Cover).
						Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0),
							s.Height(titleBarH+bannerH))
					ui.Image(a.bg).Fit(ui.Cover).
						Style(s.Position(s.Absolute), s.Top(40), s.Left(0), s.Right(0),
							s.Height(titleBarH+bannerH))
				})
			ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0),
				s.Height(titleBarH), s.Background(s.RGBA(0, 0, 0, 0.15)))
		})
		return
	}
	// The placeholder is a flat color already; the strip just needs
	// to match it (no tint, so no seam).
	ui.Box().Style(append(strip, s.Background(s.Hex("#909090")))...).IgnoreInput(true)
}

// resetIcon is a slider's reset-to-original button: bright while
// the value counts as modified (modified()), dimmed otherwise.
// The label ("reset hp", ...) is the accessible name.
func (a *app) resetIcon(name string, modified func() bool, reset func()) {
	ui.Button("\u21ba").
		Style(s.Width(28), s.Height(28), s.Padding(0), s.Radius(0),
			s.Background(s.Transparent), s.BorderWidth(0), s.FontSize(17),
			s.TextColor(func() s.Color {
				if modified() {
					return s.Palette.Text
				}
				return s.Palette.TextMuted
			})).
		OnClick(reset).
		Label("reset " + name)
}

func (a *app) sliderRow(name string, value *ui.Signal[float64], text *ui.Signal[string], lo, hi float64, modified func() bool, reset func()) {
	ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Text(name).Style(s.FontSize(16), s.Width(34))
		ui.TextInput(text).
			OnSubmit(func() { formatField(value, text, lo, hi) }).
			OnScroll(wheelHandler(value, 0.1, func() float64 { return lo }, func() float64 { return hi })).
			Label(name + " input").
			Style(s.Width(64))
		// The reset icon sits immediately left of the slider track.
		a.resetIcon(name, modified, reset)
		ui.StepSlider(value, lo, hi, 0.1).
			Label(name).
			Style(s.Grow(1)).
			OnScroll(wheelHandler(value, 0.1, func() float64 { return lo }, func() float64 { return hi }))
	})
}

func (a *app) statusText() {
	// Renders nothing while there is no message, so an empty status
	// takes no height (and leaves no gap) in the layout.
	ui.Show(func() bool { return a.status.Get() != "" }, func() {
		ui.Text(a.status).Style(
			s.FontSize(12),
			s.TextColor(func() s.Color {
				if a.statusErr.Get() {
					return s.Palette.Danger
				}
				return s.Palette.Success
			}),
		)
	})
}

func (a *app) note() string {
	if len(a.maps) == 0 {
		return ""
	}
	if len(a.maps) > 1 {
		return fmt.Sprintf("%d difficulties loaded — sliders apply to all of them", len(a.maps))
	}
	return filepath.Base(a.maps[0].Path)
}

func (a *app) factor() float64 {
	if len(a.maps) == 0 || !a.maps[0].HasBPM || a.maps[0].OriginalBPM <= 0 {
		return 1
	}
	return a.bpm.Peek() / a.maps[0].OriginalBPM
}

// watchRateScaling makes AR/OD follow the BPM rate: whenever the BPM
// changes, still-scaled attributes are recomputed from the first map's
// original values at the new rate (scale.go). Editing AR or OD by hand
// (a value other than the one the scaling last set) stops its scaling;
// loading a map or Reset turns it back on.
func (a *app) watchRateScaling() {
	ui.Watch(a.bpm.Get, func(_, _ float64) { a.applyRateScaling() })
	ui.Watch(a.ar.Get, func(nv, _ float64) {
		if a.arScaled && nv != a.lastAutoAR {
			a.arScaled = false
		}
	})
	ui.Watch(a.od.Get, func(nv, _ float64) {
		if a.odScaled && nv != a.lastAutoOD {
			a.odScaled = false
		}
	})
}

func (a *app) applyRateScaling() {
	if len(a.maps) == 0 || !a.maps[0].HasBPM {
		return
	}
	rate := a.factor()
	if rate <= 0 {
		return
	}
	if a.arScaled {
		a.lastAutoAR = scaledAR(a.maps[0].AR, rate)
		a.ar.Set(a.lastAutoAR)
	}
	if a.odScaled {
		a.lastAutoOD = scaledOD(a.maps[0].OD, rate)
		a.od.Set(a.lastAutoOD)
	}
}

// --- loading ---------------------------------------------------------------

// loadPaths loads .osu files dropped on the window (main thread).
func (a *app) loadPaths(paths []string) {
	loaded, errs := loadBeatmaps(paths)
	a.applyLoaded(loaded, errs)
}

// openDialog shows the system file picker. Dialogs block, so it runs on its
// own goroutine and posts the result back to the main thread.
func (a *app) openDialog() {
	c := a.ctx
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   win,
			Title:    "select .osu file(s)",
			Filters:  []mygo.FileFilter{{Name: "osu beatmaps", Extensions: []string{"osu"}}},
			Multiple: true,
		})
		if err != nil || len(paths) == 0 {
			return // canceled
		}
		loaded, errs := loadBeatmaps(paths)
		post := func() { a.applyLoaded(loaded, errs) }
		if c != nil {
			c.Post(post)
		} else {
			post()
		}
	}()
}

// applyLoaded installs loaded maps as the current set and resets the
// sliders to the first map's values. Runs on the main thread.
func (a *app) applyLoaded(loaded []Beatmap, errs []string) {
	if len(loaded) == 0 {
		if len(errs) > 0 {
			a.status.Set(strings.Join(errs, "\n"))
			a.statusErr.Set(true)
		}
		return
	}
	a.maps = loaded
	a.bg.Set(nil)
	a.hasAccent = false
	a.titleFgText, a.titleFgBtn = titleBarFg(nil) // placeholder until a real background says otherwise
	if bg := loaded[0].Background; bg != "" {
		dir := filepath.Dir(loaded[0].Path)
		if data, err := os.ReadFile(filepath.Join(dir, bg)); err == nil {
			if bmp, err := ui.DecodeBitmap(data); err == nil {
				a.bg.Set(bmp)
			}
			// The accent hue comes from the raw bytes (the Bitmap keeps
			// no accessible pixels).
			if img, _, err := image.Decode(bytes.NewReader(data)); err == nil {
				if hue, ok := dominantHue(img); ok {
					a.accentHue, a.hasAccent = hue, true
				}
				a.titleFgText, a.titleFgBtn = titleBarFg(img)
			}
		}
	}
	a.resetSliders()
	a.generation.Update(func(n int) int { return n + 1 })
	a.loaded.Set(true)
	if len(errs) > 0 {
		a.status.Set(strings.Join(errs, "\n"))
		a.statusErr.Set(true)
	} else {
		a.status.Set("")
		a.statusErr.Set(false)
	}
}

// resetSliders restores the first map's values. Runs on the main thread.
func (a *app) resetSliders() {
	if len(a.maps) == 0 {
		return
	}
	m := a.maps[0]
	// Set the BPM range before the value, so the typed-field clamp in
	// watchField never fights the new range.
	if m.HasBPM {
		// Allow anything from half to double the original BPM.
		a.bpmLo = maxFloat(1, floor(m.OriginalBPM*0.5))
		a.bpmHi = ceil(m.OriginalBPM * 2)
	} else {
		a.bpmLo, a.bpmHi = 60, 240
	}
	a.hp.Set(m.HP)
	a.cs.Set(m.CS)
	// AR/OD scaling back on, seeded with the originals so the restore
	// below is not mistaken for a manual edit.
	a.arScaled, a.lastAutoAR = true, m.AR
	a.odScaled, a.lastAutoOD = true, m.OD
	a.ar.Set(m.AR)
	a.od.Set(m.OD)
	if m.HasBPM {
		a.bpm.Set(m.OriginalBPM)
	} else {
		a.bpm.Set(120)
	}
	a.factorText.Set(formatFactor(a.factor()))
	a.status.Set("")
	a.statusErr.Set(false)
}

func floor(v float64) float64 { return float64(int64(v)) }
func ceil(v float64) float64 {
	i := int64(v)
	if float64(i) == v {
		return v
	}
	return float64(i + 1)
}
func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// --- creating ---------------------------------------------------------------

// create runs the export on a goroutine (file IO + ffmpeg) and posts the
// outcome back to the main thread.
func (a *app) create() {
	c := a.ctx
	maps := a.maps
	hp, cs, ar, od, bpm := a.hp.Peek(), a.cs.Peek(), a.ar.Peek(), a.od.Peek(), a.bpm.Peek()
	pitch := a.pitch.Peek()
	go func() {
		_, err := createSets(maps, hp, cs, ar, od, bpm, pitch)
		post := func() {
			if err != nil {
				a.status.Set(err.Error())
				a.statusErr.Set(true)
				return
			}
			a.status.Set("")
			a.statusErr.Set(false)
		}
		if c != nil {
			c.Post(post)
		} else {
			post()
		}
	}()
}

// winW and winH are the window's fixed size in DIPs. Shared with the
// view tester (main_test.go) so the tested size is the shipped size.
const (
	winW = 640
	// winH fits the editor exactly: content bottom (titlebar + banner +
	// rows + buttons) plus the 16px bottom padding, so "open another
	// file" sits the same distance from the bottom edge as from the
	// sides, directly below the Create row. Measured with the view
	// tester (button bottom at 547.07 in a 600-tall window with the
	// old 40px-tall button; +16 for the current 56px one).
	winH = 579
)

func main() {
	a := newApp()
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:  "gosu trainer",
			Width:  winW,
			Height: winH,
			// Fixed size: no resizing (and no maximize button in titleBar).
			DisableResize: true,
			// Frameless with square corners (no Transparent/CornerRadius
			// corner-cutting: on Windows 10 those only produced wedge
			// artifacts). The view draws its own title bar and window
			// buttons. No StateKey either: saved window state from older
			// builds (the old 720x560 size) would override this fixed
			// size and clip the bottom of the editor.
			Frameless: true,
			// Matches the root element's background (Palette.Background:
			// #ffffff light / #18181b dark) so there is no flash of a
			// different color before the first frame.
			BackgroundColor: "light-dark(#ffffff, #18181b)",
			// The window shows the interface MyGo draws, not a web page.
			Content: ui.View(a.view),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
