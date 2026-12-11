package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// writeTestSet creates a minimal beatmap set (2s worth of metadata, a tiny
// real JPEG background and dummy audio bytes) in dir and returns the .osu
// path.
func writeTestSet(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	osuPath := filepath.Join(dir, "test.osu")
	if err := os.WriteFile(osuPath, []byte(sampleOSU), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "audio.mp3"), []byte("fake audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rectangle{Max: image.Point{X: 8, Y: 8}})
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 92, B: 76, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bg.jpg"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return osuPath
}

// The view runs without a window in tests, which click and read texts as a
// user would.
func TestView(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, winW, winH)

	// Starter page.
	if !tt.HasText("select .osu") || !tt.HasText("open") {
		t.Fatalf("starter texts %q, want select .osu / Open", tt.Texts())
	}

	// Load a set; the editor replaces the starter page.
	setDir := filepath.Join(t.TempDir(), "set")
	osuPath := writeTestSet(t, setDir)
	a.loadPaths([]string{osuPath})
	tt.Frame() // layout the editor the load built
	if !a.loaded.Peek() {
		t.Fatal("not loaded after loadPaths")
	}
	// (Typed field contents are not text nodes; they are asserted via the
	// signals below.)
	for _, want := range []string{"hp", "cs", "ar", "od", "bpm", "pitch", "reset", "create", "open another file"} {
		if !tt.HasText(want) {
			t.Errorf("editor texts %q, want %q", tt.Texts(), want)
		}
	}
	// The accent follows the test background's hue (solid #ff5c4c).
	if !a.hasAccent || a.accentHue < 0 || a.accentHue > 20 {
		t.Errorf("accent hue = %v (ok=%v), want ~7 (red-orange)", a.accentHue, a.hasAccent)
	}
	// The test background is solid #ff5c4c (bright): the title bar
	// over it takes black text/buttons.
	if a.titleFgText != s.Hex("#000000") || a.titleFgBtn != s.Hex("#000000") {
		t.Errorf("title bar fg = %v/%v, want black/black over the bright test bg", a.titleFgText, a.titleFgBtn)
	}
	if th := a.accentTheme(); th == nil || th.Accent == a.theme.Accent {
		t.Errorf("accentTheme did not retint the accent")
	}
	// "open another file" sits directly below the Create row (gap =
	// column gap 10) with its bottom gap equal to the side padding (16)
	// — the window is sized to fit the content exactly.
	btn, btnOK := tt.Find("open another file")
	create, createOK := tt.Find("create")
	if !btnOK || !createOK {
		t.Fatalf("buttons not found (open another=%v create=%v)", btnOK, createOK)
	}
	if gap := btn.Y - (create.Y + create.H); gap < 8.5 || gap > 11.5 {
		t.Errorf("gap below Create = %v, want the column gap 10", gap)
	}
	if btn.Y+btn.H > winH {
		t.Errorf("open another file button clipped: bottom %v > window height %v", btn.Y+btn.H, winH)
	}
	if bottomGap := winH - (btn.Y + btn.H); bottomGap < 14.5 || bottomGap > 17.5 {
		t.Errorf("bottom gap = %v, want the side padding 16", bottomGap)
	}
	if a.bg.Peek() == nil {
		t.Error("background bitmap not decoded")
	}

	// Typing in a field sets the slider value; moving the slider rewrites
	// the field. (Watches flush on Frame.)
	a.hpText.Set("7.5")
	tt.Frame()
	if a.hp.Peek() != 7.5 {
		t.Errorf("hp = %v after typing 7.5, want 7.5", a.hp.Peek())
	}
	a.hp.Set(2.5)
	tt.Frame()
	if got := a.hpText.Peek(); got != "2.5" {
		t.Errorf("hpText = %q after slider set to 2.5, want 2.5", got)
	}
	a.bpmText.Set("99999")
	tt.Frame()
	if a.bpm.Peek() != 99999 {
		t.Errorf("bpm = %v after typing 99999, want 99999 (within the 1000x input limit, beyond the slider)", a.bpm.Peek())
	}
	// The factor field follows the BPM, and typing a factor sets the BPM
	// (original is 120 in the test map).
	a.bpm.Set(150)
	tt.Frame()
	if got := a.factorText.Peek(); got != "1.25×" {
		t.Errorf("factorText = %q after bpm=150, want 1.25×", got)
	}
	a.factorText.Set("0.5×")
	tt.Frame()
	if a.bpm.Peek() != 60 {
		t.Errorf("bpm = %v after typing factor 0.5, want 60", a.bpm.Peek())
	}
	a.factorText.Set("1.038")
	tt.Frame()
	// (The BPM slider's 0.1 step snaps the result to 124.6.)
	if d := a.bpm.Peek() - 124.6; d < -0.01 || d > 0.01 {
		t.Errorf("bpm = %v after typing factor 1.038, want ~124.6", a.bpm.Peek())
	}
	if got := a.factorText.Peek(); got != "1.038" {
		t.Errorf("factorText = %q, want the precise typed value kept", got)
	}

	// AR/OD scale with the rate from the map's originals (AR 9.3, OD 8
	// in the test map) at 1.5x: AR 10.5, OD 9.8 — and the DT warning
	// badge appears on Create.
	a.bpm.Set(180)
	tt.Frame()
	if got := a.ar.Peek(); got != 10.5 {
		t.Errorf("ar = %v at 1.5x, want 10.5", got)
	}
	if got := a.od.Peek(); got != 9.8 {
		t.Errorf("od = %v at 1.5x, want 9.8", got)
	}
	if !tt.HasText("!") {
		t.Errorf("DT warning badge missing with AR 10.5")
	}
	// The badge's tooltip shows at once on hover (no rest delay; the
	// test clock never advances here).
	if err := tt.Hover("!"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("this beatmap must be played with dt") {
		t.Errorf("DT tooltip not shown immediately on hover; texts %q", tt.Texts())
	}
	// With pitch on, the badge asks for NC instead.
	a.pitch.Set(true)
	tt.Frame()
	if !tt.HasText("this beatmap must be played with nc") {
		t.Errorf("NC tooltip not shown with pitch on; texts %q", tt.Texts())
	}
	a.pitch.Set(false)
	tt.Frame()
	// Editing OD by hand stops its scaling; AR keeps following.
	a.od.Set(5)
	tt.Frame()
	a.bpm.Set(120)
	tt.Frame()
	if got := a.ar.Peek(); got != 9.3 {
		t.Errorf("ar = %v back at 1x, want 9.3", got)
	}
	if got := a.od.Peek(); got != 5 {
		t.Errorf("od = %v after manual edit + rate change, want 5 (scaling stopped)", got)
	}
	if tt.HasText("!") {
		t.Errorf("DT warning badge shown with AR 9.3 / OD 5")
	}

	// The wheel works over the typed fields too, not just the sliders:
	// one notch up over hp's field steps it by 0.1. The field sits
	// right of its label (16 padding + 34 label + 12 gap + half of
	// the 64-wide field = x 94); the label's rect gives the row's Y.
	labelRect, ok := tt.Find("hp")
	if !ok {
		t.Fatal("hp label not found")
	}
	before := a.hp.Peek()
	tt.Scroll(ui.Point{X: 94, Y: labelRect.Y + labelRect.H/2}, 0, -40)
	if got := a.hp.Peek(); got != before+0.1 {
		t.Errorf("hp = %v after wheel-up over its field, want %v", got, before+0.1)
	}
	// The BPM slider's wheel moves the rate by 0.01x per notch: at
	// the original 120 BPM that is +1.2 BPM. (x=200 is safely on the
	// slider; the bpm label's rect gives the row's Y.)
	bpmRect, ok := tt.Find("bpm")
	if !ok {
		t.Fatal("bpm label/slider not found")
	}
	rowY := bpmRect.Y + bpmRect.H/2
	tt.Scroll(ui.Point{X: 200, Y: rowY}, 0, -40)
	if d := a.bpm.Peek() - 121.2; d < -0.01 || d > 0.01 {
		t.Errorf("bpm = %v after wheel-up on slider, want ~121.2 (rate +0.01)", a.bpm.Peek())
	}
	tt.Scroll(ui.Point{X: 200, Y: rowY}, 0, 40)
	if d := a.bpm.Peek() - 120; d < -0.01 || d > 0.01 {
		t.Errorf("bpm = %v after wheel-down on slider, want ~120", a.bpm.Peek())
	}
	// The BPM typed field's wheel is different: exactly +/-1 BPM per
	// notch, not the rate handler's 0.01x.
	bpmInput, ok := tt.Find("bpm input")
	if !ok {
		t.Fatal("bpm input field not found")
	}
	inputPt := ui.Point{X: bpmInput.X + bpmInput.W/2, Y: bpmInput.Y + bpmInput.H/2}
	tt.Scroll(inputPt, 0, -40)
	if d := a.bpm.Peek() - 121; d < -0.01 || d > 0.01 {
		t.Errorf("bpm = %v after wheel-up on bpm field, want exactly +1 (121)", a.bpm.Peek())
	}
	tt.Scroll(inputPt, 0, 40)
	if d := a.bpm.Peek() - 120; d < -0.01 || d > 0.01 {
		t.Errorf("bpm = %v after wheel-down on bpm field, want exactly -1 (120)", a.bpm.Peek())
	}
	// Regression: an off-grid BPM (123 at 120 orig = 1.025x, which
	// the factor field displays rounded as 1.02x/1.03x) must not be
	// snapped back to the 0.01x grid by the factor field's watcher
	// feeding its own formatted text back.
	a.bpm.Set(123)
	tt.Frame()
	if d := a.bpm.Peek() - 123; d < -0.01 || d > 0.01 {
		t.Errorf("bpm = %v after setting 123, want exactly 123 (factor feedback snapped it)", a.bpm.Peek())
	}
	a.bpm.Set(120)
	tt.Frame()

	// Per-slider reset icons: hp back to the original; ar/od back to
	// the rate-scaled originals (which also re-enables their rate
	// scaling); bpm back to the original.
	a.hp.Set(9)
	tt.Frame()
	if err := tt.Click("reset hp"); err != nil {
		t.Fatal(err)
	}
	if got := a.hp.Peek(); got != 5 {
		t.Errorf("hp = %v after reset icon, want original 5", got)
	}
	// od was manually set to 5 in the scaling test above (scaling
	// stopped); its reset icon restores the scaled value (8 at 1x)
	// and re-enables scaling, as does ar's.
	if err := tt.Click("reset od"); err != nil {
		t.Fatal(err)
	}
	if got := a.od.Peek(); got != 8 {
		t.Errorf("od = %v after reset icon, want rate-scaled 8", got)
	}
	a.ar.Set(4) // manual: stops ar scaling
	tt.Frame()
	if err := tt.Click("reset ar"); err != nil {
		t.Fatal(err)
	}
	if got := a.ar.Peek(); got != 9.3 {
		t.Errorf("ar = %v after reset icon, want rate-scaled 9.3", got)
	}
	a.bpm.Set(180)
	tt.Frame()
	if got := a.ar.Peek(); got != 10.5 {
		t.Errorf("ar = %v at 1.5x after reset, want 10.5 (scaling re-enabled)", got)
	}
	if got := a.od.Peek(); got != 9.8 {
		t.Errorf("od = %v at 1.5x after reset, want 9.8 (scaling re-enabled)", got)
	}
	if err := tt.Click("reset bpm"); err != nil {
		t.Fatal(err)
	}
	if got := a.bpm.Peek(); got != 120 {
		t.Errorf("bpm = %v after reset icon, want original 120", got)
	}

	// The typed fields go far beyond the slider's 0.5x-2x: up to
	// 0.01x-1000x of the original (120 BPM here: 1.2 to 120000).
	a.bpmText.Set("30000")
	tt.Frame()
	if got := a.bpm.Peek(); got != 30000 {
		t.Errorf("bpm = %v after typing 30000, want 30000 (250x, beyond slider hi)", got)
	}
	a.bpmText.Set("1")
	tt.Frame()
	if d := a.bpm.Peek() - 1.2; d < -0.01 || d > 0.01 {
		t.Errorf("bpm = %v after typing 1, want clamped to 1.2 (0.01x)", a.bpm.Peek())
	}
	a.factorText.Set("3")
	tt.Frame()
	if got := a.bpm.Peek(); got != 360 {
		t.Errorf("bpm = %v after typing rate 3, want 360 (3x, beyond slider hi)", got)
	}
	a.factorText.Set("2000")
	tt.Frame()
	if got := a.bpm.Peek(); got != 120000 {
		t.Errorf("bpm = %v after typing rate 2000, want clamped to 120000 (1000x)", got)
	}
	a.bpm.Set(120)
	tt.Frame()

	// Reset restores the map's values.
	a.hp.Set(9)
	if err := tt.Click("reset"); err != nil {
		t.Fatal(err)
	}
	if a.hp.Peek() != 5 {
		t.Errorf("hp = %v after Reset, want 5", a.hp.Peek())
	}
}

func TestWheelSteps(t *testing.T) {
	var acc float32
	if n := wheelSteps(&acc, -40); n != 1 {
		t.Errorf("one notch up = %d steps, want 1", n)
	}
	if n := wheelSteps(&acc, -20); n != 0 {
		t.Errorf("half notch = %d steps, want 0", n)
	}
	if n := wheelSteps(&acc, -20); n != 1 {
		t.Errorf("two half notches = %d steps, want 1", n)
	}
	if n := wheelSteps(&acc, 80); n != -2 {
		t.Errorf("two notches down = %d steps, want -2", n)
	}
}

// TestCreateSetsDoublesBPM is the full export at 2x with a real ffmpeg:
// a 2s tone must come out at ~1s, with beatLength halved. Everything
// happens in a temp dir; no window is opened. Skipped without ffmpeg.
func TestCreateSetsDoublesBPM(t *testing.T) {
	ffmpeg, err := exec.LookPath(ffmpegBin())
	if err != nil {
		t.Skipf("ffmpeg not found, skipping: %v", err)
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skipf("ffprobe not found, skipping: %v", err)
	}
	setDir := filepath.Join(t.TempDir(), "set")
	osuPath := writeTestSet(t, setDir)
	// Replace the dummy audio with a real 2-second tone.
	tone := filepath.Join(setDir, "audio.mp3")
	gen := exec.Command(ffmpeg, "-y", "-v", "error", "-f", "lavfi",
		"-i", "sine=frequency=440:duration=2", tone)
	if err := gen.Run(); err != nil {
		t.Skipf("could not generate test tone: %v", err)
	}
	m, err := loadBeatmap(osuPath)
	if err != nil {
		t.Fatal(err)
	}

	outs, err := createSets([]Beatmap{m}, 5, 4, 9.3, 8, 240, false) // 120 -> 240 BPM
	if err != nil {
		t.Fatal(err)
	}
	// The modified .osu sits next to the original, settings in its diff name.
	// Only BPM changed (HP/CS/AR/OD are the map's own values), so only it
	// appears in the name.
	outPath := filepath.Join(setDir, "test [Hard (240BPM)].osu")
	if len(outs) != 1 || outs[0] != outPath {
		t.Fatalf("outs = %v, want [%s]", outs, outPath)
	}
	rewritten, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Version:Hard (240BPM)",
		"AudioFilename: audio_240bpm.mp3",
		"500,250,4,1,0,100,1,0", // beatLength halved: 500 -> 250
		"256,192,500,1,0",       // first hit object at half time
	} {
		if !strings.Contains(string(rewritten), want) {
			t.Errorf("rewritten map missing %q:\n%s", want, rewritten)
		}
	}
	probe := exec.Command(ffprobe, "-v", "error", "-show_entries", "format=duration",
		"-of", "csv=p=0", filepath.Join(setDir, "audio_240bpm.mp3"))
	got, err := probe.Output()
	if err != nil {
		t.Fatal(err)
	}
	dur, err := strconv.ParseFloat(strings.TrimSpace(string(got)), 64)
	if err != nil {
		t.Fatalf("duration %q: %v", got, err)
	}
	if dur < 0.9 || dur > 1.1 {
		t.Errorf("sped-up audio duration = %vs, want ~1.0s (half of 2s)", dur)
	}
}

// TestCreateSetsScaledARODNotInDiffName: at 1.25x with AR/OD exactly
// at the rate-scaled originals, only the BPM shows up as a change in
// the diff name — the map already "has" those AR/OD at this rate.
func TestCreateSetsScaledARODNotInDiffName(t *testing.T) {
	ffmpeg, err := exec.LookPath(ffmpegBin())
	if err != nil {
		t.Skipf("ffmpeg not found, skipping: %v", err)
	}
	setDir := filepath.Join(t.TempDir(), "set")
	osuPath := writeTestSet(t, setDir)
	tone := filepath.Join(setDir, "audio.mp3")
	gen := exec.Command(ffmpeg, "-y", "-v", "error", "-f", "lavfi",
		"-i", "sine=frequency=440:duration=2", tone)
	if err := gen.Run(); err != nil {
		t.Skipf("could not generate test tone: %v", err)
	}
	m, err := loadBeatmap(osuPath)
	if err != nil {
		t.Fatal(err)
	}
	// Fixture originals: AR 9.3, OD 8 at 120 BPM; 150 BPM is 1.25x.
	ar, od := scaledAR(m.AR, 1.25), scaledOD(m.OD, 1.25)
	outs, err := createSets([]Beatmap{m}, 5, 4, ar, od, 150, false)
	if err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(setDir, "test [Hard (150BPM)].osu")
	if len(outs) != 1 || outs[0] != outPath {
		t.Fatalf("outs = %v, want [%s]", outs, outPath)
	}
	rewritten, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Version:Hard (150BPM)",
		"ApproachRate:" + fmtNum(ar, 1),
		"OverallDifficulty:" + fmtNum(od, 1),
		"AudioFilename: audio_150bpm.mp3",
	} {
		if !strings.Contains(string(rewritten), want) {
			t.Errorf("rewritten map missing %q:\n%s", want, rewritten)
		}
	}
}

// TestCreateSetsDTCompensated: intended AR/OD above 10 are written
// DT-compensated (funorange): export rate = intended rate / 1.5, AR/OD
// inverse-scaled at 1/1.5, so DT in game restores the intended values.
// The difficulty name still shows the intended BPM/AR/OD.
func TestCreateSetsDTCompensated(t *testing.T) {
	ffmpeg, err := exec.LookPath(ffmpegBin())
	if err != nil {
		t.Skipf("ffmpeg not found, skipping: %v", err)
	}
	setDir := filepath.Join(t.TempDir(), "set")
	osuPath := writeTestSet(t, setDir)
	// Replace the dummy audio with a real 2-second tone (ffmpeg runs).
	tone := filepath.Join(setDir, "audio.mp3")
	gen := exec.Command(ffmpeg, "-y", "-v", "error", "-f", "lavfi",
		"-i", "sine=frequency=440:duration=2", tone)
	if err := gen.Run(); err != nil {
		t.Skipf("could not generate test tone: %v", err)
	}
	m, err := loadBeatmap(osuPath)
	if err != nil {
		t.Fatal(err)
	}
	// Intended: 240 BPM (2x of the 120 BPM fixture), AR 10.5, OD 10.6,
	// pitch on, HP/CS unchanged. Export rate 2/1.5 -> 160 BPM written,
	// AR scaledAR(10.5, 1/1.5) = 9.2, OD scaledOD(10.6, 1/1.5) = 9.3.
	outs, err := createSets([]Beatmap{m}, 5, 4, 10.5, 10.6, 240, true)
	if err != nil {
		t.Fatal(err)
	}
	// OD 10.6 is exactly scaledOD(8, 2x), so it is not listed; AR 10.5
	// is off the scaled value (11), so it is.
	outPath := filepath.Join(setDir, "test [Hard (240BPM, AR10.5)].osu")
	if len(outs) != 1 || outs[0] != outPath {
		t.Fatalf("outs = %v, want [%s]", outs, outPath)
	}
	rewritten, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"ApproachRate:9.2",
		"OverallDifficulty:9.3",
		"AudioFilename: audio_160bpm_dt_pitch.mp3",
	} {
		if !strings.Contains(string(rewritten), want) {
			t.Errorf("rewritten map missing %q:\n%s", want, rewritten)
		}
	}
	// The DT-compensated sped audio was generated next to the .osu.
	if _, err := os.Stat(filepath.Join(setDir, "audio_160bpm_dt_pitch.mp3")); err != nil {
		t.Errorf("expected DT-compensated audio: %v", err)
	}
}

// TestCreateSetsAtSameBPM exercises the export path at 1.00x: the original
// audio is referenced as-is (no copy), so it needs no ffmpeg.
func TestCreateSetsAtSameBPM(t *testing.T) {
	setDir := filepath.Join(t.TempDir(), "set")
	osuPath := writeTestSet(t, setDir)
	m, err := loadBeatmap(osuPath)
	if err != nil {
		t.Fatal(err)
	}

	outs, err := createSets([]Beatmap{m}, 7, 5, 5, 5, 120, false)
	if err != nil {
		t.Fatal(err)
	}
	// BPM unchanged (omitted); every attribute changed (all listed).
	outPath := filepath.Join(setDir, "test [Hard (HP7, CS5, AR5, OD5)].osu")
	if len(outs) != 1 || outs[0] != outPath {
		t.Fatalf("outs = %v, want [%s]", outs, outPath)
	}

	rewritten, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rewritten), "HPDrainRate:7") {
		t.Errorf("rewritten map missing HPDrainRate:7:\n%s", rewritten)
	}
	if !strings.Contains(string(rewritten), "Version:Hard (HP7, CS5, AR5, OD5)") {
		t.Errorf("rewritten map missing new version:\n%s", rewritten)
	}
	if !strings.Contains(string(rewritten), "AudioFilename: audio.mp3") {
		t.Errorf("rewritten map should reference the original audio:\n%s", rewritten)
	}
	if _, err := os.Stat(filepath.Join(setDir, "audio_120bpm.mp3")); !os.IsNotExist(err) {
		t.Errorf("no sped audio should be written at 1.00x, stat err = %v", err)
	}
	// Original untouched.
	orig, _ := os.ReadFile(osuPath)
	if !strings.Contains(string(orig), "HPDrainRate:5") {
		t.Error("original .osu was modified")
	}
}
