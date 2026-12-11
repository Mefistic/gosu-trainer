package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestAtempoChain(t *testing.T) {
	for _, tc := range []struct {
		rate float64
		want string
	}{
		{1.25, "atempo=1.25"},
		{4.0, "atempo=2.0,atempo=2"},
		{0.25, "atempo=0.5,atempo=0.5"},
		{2.5, "atempo=2.0,atempo=1.25"},
	} {
		if got := atempoChain(tc.rate); got != tc.want {
			t.Errorf("atempoChain(%v) = %q, want %q", tc.rate, got, tc.want)
		}
	}
}

func TestPitchChain(t *testing.T) {
	for _, tc := range []struct {
		rate float64
		in   int
		want string
	}{
		{2, 44100, "asetrate=88200,aresample=44100"},
		{0.5, 44100, "asetrate=22050,aresample=44100"},
		{1.25, 44100, "asetrate=55125,aresample=44100"},
		// 48 kHz input (the common case the 44100 assumption broke):
		// 48000 * 109/105 = 49828.57 -> 49829, back to 48000.
		{109.0 / 105, 48000, "asetrate=49829,aresample=48000"},
		{1.25, 0, "asetrate=55125,aresample=44100"}, // unknown rate falls back to 44100
	} {
		if got := pitchChain(tc.rate, tc.in); got != tc.want {
			t.Errorf("pitchChain(%v, %v) = %q, want %q", tc.rate, tc.in, got, tc.want)
		}
	}
}

func TestSpedAudioFilename(t *testing.T) {
	for _, tc := range []struct {
		in    string
		bpm   float64
		pitch bool
		dt    bool
		want  string
	}{
		{"audio.mp3", 240, false, false, "audio_240bpm.mp3"},
		{"my song.ogg", 182.5, false, false, "my song_182.5bpm.ogg"},
		// Pitched audio must not collide with the tempo-only file.
		{"audio.ogg", 109, true, false, "audio_109bpm_pitch.ogg"},
		{"audio.ogg", 190, true, true, "audio_190bpm_dt_pitch.ogg"},
		{"audio.ogg", 190, false, true, "audio_190bpm_dt.ogg"},
	} {
		if got := spedAudioFilename(tc.in, tc.bpm, tc.pitch, tc.dt); got != tc.want {
			t.Errorf("spedAudioFilename(%q, %v, %v, %v) = %q, want %q", tc.in, tc.bpm, tc.pitch, tc.dt, got, tc.want)
		}
	}
}

// toneGenBin picks an ffmpeg for generating test tones. The bundled
// ffmpeg is minimal (no lavfi sine source), so generation uses
// FFMPEG_PATH if set, else PATH; the conversion under test still goes
// through ffmpegBin (i.e. the bundled binary) via changeSpeed.
func toneGenBin() string {
	if p := os.Getenv("FFMPEG_PATH"); strings.TrimSpace(p) != "" {
		return p
	}
	return "ffmpeg"
}

// TestBundledFFmpegExtracts verifies the embedded ffmpeg lands in the
// temp dir runnable, which is what makes the portable build work
// without a second file next to the exe.
func TestBundledFFmpegExtracts(t *testing.T) {
	if len(bundledFFmpeg) == 0 {
		t.Skip("no bundled ffmpeg for this platform")
	}
	p := bundledFFmpegPath()
	if p == "" {
		t.Fatal("bundledFFmpegPath returned empty")
	}
	out, err := exec.Command(p, "-version").Output()
	if err != nil {
		t.Fatalf("extracted ffmpeg does not run: %v", err)
	}
	if !strings.Contains(string(out), "ffmpeg version") {
		t.Fatalf("unexpected -version output: %.80q", out)
	}
}

// TestChangeSpeedReal runs ffmpeg for real when it is available: a 2s tone
// at 2x must come out at ~1s. Skipped where ffmpeg is absent.
func TestChangeSpeedReal(t *testing.T) {
	bin := toneGenBin()
	if _, err := exec.LookPath(bin); err != nil {
		t.Skipf("ffmpeg not found (%v), skipping real-ffmpeg test", err)
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "in.mp3")
	out := filepath.Join(dir, "out.mp3")
	gen := exec.Command(bin, "-y", "-v", "error", "-f", "lavfi",
		"-i", "sine=frequency=440:duration=2", in)
	if err := gen.Run(); err != nil {
		t.Skipf("could not generate test tone: %v", err)
	}
	if err := changeSpeed(in, out, 2, false); err != nil {
		t.Fatal(err)
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skipf("ffprobe not found, skipping duration check: %v", err)
	}
	probe := exec.Command(ffprobe, "-v", "error", "-show_entries", "format=duration",
		"-of", "csv=p=0", out)
	got, err := probe.Output()
	if err != nil {
		t.Fatal(err)
	}
	if d := string(got); d == "" || d[0] < '0' || d[0] > '2' {
		t.Errorf("unexpected duration %q", d)
	}
	if st, err := os.Stat(out); err != nil || st.Size() == 0 {
		t.Errorf("output missing or empty: %v", err)
	}
}

// TestChangeSpeedPitch48kReal is the regression test for the offsync
// bug: a 48 kHz file sped up with pitch mode must actually get shorter.
// Assuming 44100 Hz made a 109/105 rate on a 48 kHz file come out
// *slower* (duration grew by 48000/44100/1.038), desyncing the map.
func TestChangeSpeedPitch48kReal(t *testing.T) {
	bin := toneGenBin()
	if _, err := exec.LookPath(bin); err != nil {
		t.Skipf("ffmpeg not found, skipping: %v", err)
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skipf("ffprobe not found, skipping: %v", err)
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "in48.ogg")
	out := filepath.Join(dir, "out48.ogg")
	gen := exec.Command(bin, "-y", "-v", "error", "-f", "lavfi",
		"-i", "sine=frequency=440:duration=2:sample_rate=48000", in)
	if err := gen.Run(); err != nil {
		t.Skipf("could not generate test tone: %v", err)
	}
	if err := changeSpeed(in, out, 109.0/105, true); err != nil {
		t.Fatal(err)
	}
	got, err := exec.Command(ffprobe, "-v", "error", "-show_entries", "format=duration",
		"-of", "csv=p=0", out).Output()
	if err != nil {
		t.Fatal(err)
	}
	d, err := strconv.ParseFloat(strings.TrimSpace(string(got)), 64)
	if err != nil {
		t.Fatal(err)
	}
	if want := 2 * 105.0 / 109; d < want-0.15 || d > want+0.15 {
		t.Errorf("48k pitch-mode duration = %vs, want ~%vs (shorter than 2s)", d, want)
	}
}

// TestChangeSpeedPitchReal: pitch mode must also halve the duration.
func TestChangeSpeedPitchReal(t *testing.T) {
	bin := toneGenBin()
	if _, err := exec.LookPath(bin); err != nil {
		t.Skipf("ffmpeg not found, skipping: %v", err)
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skipf("ffprobe not found, skipping: %v", err)
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "in.mp3")
	out := filepath.Join(dir, "out.mp3")
	gen := exec.Command(bin, "-y", "-v", "error", "-f", "lavfi",
		"-i", "sine=frequency=440:duration=2", in)
	if err := gen.Run(); err != nil {
		t.Skipf("could not generate test tone: %v", err)
	}
	if err := changeSpeed(in, out, 2, true); err != nil {
		t.Fatal(err)
	}
	got, err := exec.Command(ffprobe, "-v", "error", "-show_entries", "format=duration",
		"-of", "csv=p=0", out).Output()
	if err != nil {
		t.Fatal(err)
	}
	d := string(got)
	if d == "" || d[0] < '0' || d[0] > '2' {
		t.Errorf("unexpected pitch-mode duration %q, want ~1s", d)
	}
}
