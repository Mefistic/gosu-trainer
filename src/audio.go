package main

// Audio speed-change via ffmpeg (`atempo`, pitch-preserving).
//
// `atempo` accepts 0.5..=100 in modern ffmpeg, but we chain factors of
// <= 2 / >= 0.5 anyway so older builds work too.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// ffmpegBin resolves ffmpeg: FFMPEG_PATH override, then the ffmpeg
// embedded in this binary (extracted to a temp dir, so the portable
// build is a single file), then one sitting next to the executable,
// then PATH.
func ffmpegBin() string {
	if p := os.Getenv("FFMPEG_PATH"); strings.TrimSpace(p) != "" {
		return p
	}
	if p := bundledFFmpegPath(); p != "" {
		return p
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		name := "ffmpeg"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		candidate := filepath.Join(dir, name)
		if _, err := os.Stat(candidate); err == nil {
			// Packagers built on Windows may ship it without the
			// executable bit; best-effort fix so exec works.
			_ = os.Chmod(candidate, 0o755)
			return candidate
		}
	}
	return "ffmpeg"
}

var bundledOnce sync.Once
var bundledPath string

// bundledFFmpegPath extracts the embedded ffmpeg (bundledFFmpeg) into
// os.TempDir()/gosu-trainer-<size>/ on first use and returns its path,
// or "" when this build has no embedded ffmpeg or extraction fails.
// The size in the dir name keeps stale copies from older builds out
// of the way. Extraction goes through a pid-unique temp file plus a
// rename so concurrent instances don't see a half-written binary.
func bundledFFmpegPath() string {
	bundledOnce.Do(func() {
		if len(bundledFFmpeg) == 0 {
			return
		}
		name := "ffmpeg"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		dir := filepath.Join(os.TempDir(), fmt.Sprintf("gosu-trainer-%d", len(bundledFFmpeg)))
		path := filepath.Join(dir, name)
		fits := func() bool {
			st, err := os.Stat(path)
			return err == nil && st.Size() == int64(len(bundledFFmpeg))
		}
		if fits() {
			_ = os.Chmod(path, 0o755)
			bundledPath = path
			return
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return
		}
		tmp := filepath.Join(dir, fmt.Sprintf("%s.tmp-%d", name, os.Getpid()))
		if err := os.WriteFile(tmp, bundledFFmpeg, 0o755); err != nil {
			return
		}
		if err := os.Rename(tmp, path); err != nil {
			// Another instance may have landed it first (or, on
			// Windows, the target is running).
			_ = os.Remove(tmp)
			if !fits() {
				return
			}
		}
		_ = os.Chmod(path, 0o755)
		bundledPath = path
	})
	return bundledPath
}

func atempoChain(rate float64) string {
	var parts []string
	r := rate
	for r > 2.0 {
		parts = append(parts, "atempo=2.0")
		r /= 2.0
	}
	for r < 0.5 {
		parts = append(parts, "atempo=0.5")
		r /= 0.5
	}
	parts = append(parts, "atempo="+fmtNum(r, 6))
	return strings.Join(parts, ",")
}

// pitchChain changes tempo the tape way: raising the sample rate speeds
// playback up and shifts the pitch up by the same factor (and vice versa).
// The base must be the input's actual sample rate: files are often
// 48 kHz, and assuming 44100 makes the effective rate
// inRate/(44100*rate) — for a 48 kHz file at rate 1.04 the audio comes
// out slower instead of faster (and out of sync with the map).
func pitchChain(rate float64, inRate int) string {
	if inRate <= 0 {
		inRate = 44100
	}
	return fmt.Sprintf("asetrate=%s,aresample=%d", strconv.FormatFloat(float64(inRate)*rate, 'f', 0, 64), inRate)
}

var sampleRateRe = regexp.MustCompile(`, (\d+) Hz,`)

// probeSampleRate returns the input's sample rate in Hz: ffprobe if
// available, else parsed from ffmpeg's -i banner, else 0 (caller falls
// back to 44100).
func probeSampleRate(input string) int {
	if ffprobe, err := exec.LookPath("ffprobe"); err == nil {
		out, err := exec.Command(ffprobe, "-v", "error", "-select_streams", "a:0",
			"-show_entries", "stream=sample_rate", "-of", "csv=p=0", input).Output()
		if err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil && n > 0 {
				return n
			}
		}
	}
	out, _ := exec.Command(ffmpegBin(), "-i", input).CombinedOutput()
	if m := sampleRateRe.FindSubmatch(out); m != nil {
		if n, err := strconv.Atoi(string(m[1])); err == nil {
			return n
		}
	}
	return 0
}

// changeSpeed speeds input up/down by rate (1.25 = 25% faster), writing
// output. With pitch false the pitch is preserved (atempo); with pitch
// true it shifts with the tempo. A rate of ~1.0 just copies the file
// (no quality loss).
func changeSpeed(input, output string, rate float64, pitch bool) error {
	if rate > 0.999 && rate < 1.001 {
		data, err := os.ReadFile(input)
		if err != nil {
			return fmt.Errorf("could not copy audio %s: %w", input, err)
		}
		if err := os.WriteFile(output, data, 0o644); err != nil {
			return fmt.Errorf("could not copy audio %s: %w", input, err)
		}
		return nil
	}
	filter := atempoChain(rate)
	if pitch {
		filter = pitchChain(rate, probeSampleRate(input))
	}
	cmd := exec.Command(ffmpegBin(),
		"-y", "-v", "error",
		"-i", input,
		"-filter:a", filter,
		"-vn", output)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		tail := strings.TrimSpace(stderr.String())
		if lines := strings.Split(tail, "\n"); len(lines) > 3 {
			tail = strings.Join(lines[len(lines)-3:], " ")
		}
		if tail == "" {
			tail = err.Error()
		}
		return fmt.Errorf("ffmpeg failed to process %s: %s (install ffmpeg and make sure it is on your PATH, or set FFMPEG_PATH)", input, tail)
	}
	if _, err := os.Stat(output); err != nil {
		return fmt.Errorf("ffmpeg produced no output for %s", input)
	}
	return nil
}

// spedAudioFilename: "audio.mp3" at 240 BPM -> "audio_240bpm.mp3".
// Pitch-shifted audio gets a "_pitch" suffix (and DT-compensated audio
// a "_dt" one): the tempo-only and pitched files sound different, so
// they must not share a name and overwrite each other.
func spedAudioFilename(original string, newBPM float64, pitch, dt bool) string {
	stem := strings.TrimSuffix(filepath.Base(original), filepath.Ext(original))
	ext := strings.TrimPrefix(filepath.Ext(original), ".")
	if ext == "" {
		ext = "mp3"
	}
	suffix := fmtNum(newBPM, 1) + "bpm"
	if dt {
		suffix += "_dt"
	}
	if pitch {
		suffix += "_pitch"
	}
	return fmt.Sprintf("%s_%s.%s", stem, suffix, ext)
}
