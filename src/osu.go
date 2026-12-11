package main

// Parsing / rewriting of .osu beatmap files.
//
// The rewrite is line-oriented: anything we don't explicitly understand is
// emitted unchanged, so comments, colours, hit objects' curve data, etc.
// survive untouched.

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

// Beatmap is the metadata of one loaded .osu file.
type Beatmap struct {
	Path       string
	Content    string
	HP, CS     float64
	AR, OD     float64
	Audio      string // AudioFilename, "" if none
	Background string // background image filename, "" if none
	Version    string // Metadata Version (the difficulty name), "" if none
	// OriginalBPM is the first uninherited timing point's BPM
	// (60000 / beatLength); HasBPM is false when there is none.
	OriginalBPM float64
	HasBPM      bool
}

// fmtNum formats v with up to maxDecimals places, trimming trailing zeros:
// fmtNum(5, 2) == "5", fmtNum(182.5, 2) == "182.5".
func fmtNum(v float64, maxDecimals int) string {
	s := strconv.FormatFloat(v, 'f', maxDecimals, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-" {
		return "0"
	}
	return s
}

func firstQuoted(s string) (string, bool) {
	start := strings.Index(s, "\"")
	if start < 0 {
		return "", false
	}
	rest := s[start+1:]
	end := strings.Index(rest, "\"")
	if end < 0 {
		return "", false
	}
	return rest[:end], true
}

// scan extracts the metadata we need from loaded beatmap content.
func scan(content string) (hp, cs, ar, od float64, audio, bg, version string, bpm float64, hasBPM bool) {
	hp, cs, ar, od = 5, 5, 5, 5
	section := ""
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.Trim(line, "[]")
			continue
		}
		switch section {
		case "Difficulty":
			if k, v, ok := strings.Cut(line, ":"); ok {
				if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					switch strings.TrimSpace(k) {
					case "HPDrainRate":
						hp = n
					case "CircleSize":
						cs = n
					case "ApproachRate":
						ar = n
					case "OverallDifficulty":
						od = n
					}
				}
			}
		case "Metadata":
			if strings.HasPrefix(line, "Version:") {
				version = strings.TrimSpace(line[len("Version:"):])
			}
		case "General":
			if strings.HasPrefix(line, "AudioFilename:") {
				audio = strings.Trim(strings.TrimSpace(line[len("AudioFilename:"):]), "\"")
			}
		case "Events":
			// Background event: 0,0,"bg.jpg",0,0
			if bg == "" && strings.HasPrefix(line, "0,") {
				if q, ok := firstQuoted(line); ok {
					bg = q
				}
			}
		case "TimingPoints":
			if !hasBPM {
				f := strings.Split(line, ",")
				if len(f) >= 7 && strings.TrimSpace(f[6]) == "1" {
					if bl, err := strconv.ParseFloat(strings.TrimSpace(f[1]), 64); err == nil && bl > 0 {
						bpm, hasBPM = 60000/bl, true
					}
				}
			}
		}
	}
	// Fallback: first positive beatLength anywhere in TimingPoints.
	if !hasBPM {
		inTiming := false
		for _, raw := range lines {
			line := strings.TrimSpace(raw)
			if strings.HasPrefix(line, "[") {
				inTiming = strings.EqualFold(line, "[TimingPoints]")
				continue
			}
			if inTiming {
				f := strings.Split(line, ",")
				if len(f) >= 2 {
					if bl, err := strconv.ParseFloat(strings.TrimSpace(f[1]), 64); err == nil && bl > 0 {
						bpm, hasBPM = 60000/bl, true
						break
					}
				}
			}
		}
	}
	return hp, cs, ar, od, audio, bg, version, bpm, hasBPM
}

// loadBeatmap reads and scans one .osu file.
func loadBeatmap(path string) (Beatmap, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Beatmap{}, fmt.Errorf("could not read %s: %w", path, err)
	}
	m := Beatmap{Path: path, Content: string(data)}
	m.HP, m.CS, m.AR, m.OD, m.Audio, m.Background, m.Version, m.OriginalBPM, m.HasBPM = scan(m.Content)
	return m, nil
}

// loadBeatmaps loads every .osu in paths, collecting per-file errors.
func loadBeatmaps(paths []string) ([]Beatmap, []string) {
	var loaded []Beatmap
	var errs []string
	for _, p := range paths {
		if !strings.EqualFold(extOf(p), ".osu") {
			continue
		}
		m, err := loadBeatmap(p)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		loaded = append(loaded, m)
	}
	return loaded, errs
}

func extOf(path string) string {
	i := strings.LastIndex(path, ".")
	if i < 0 {
		return ""
	}
	return path[i:]
}

func scaleTime(field string, factor float64) string {
	v, err := strconv.ParseFloat(strings.TrimSpace(field), 64)
	if err != nil {
		return field
	}
	return strconv.FormatInt(int64(math.Round(v/factor)), 10)
}

// rewriteBeatmap applies factor speed (= newBPM / oldBPM) to every timestamp
// and uninherited beatLength, plus the given difficulty values. When
// newAudio is non-empty, AudioFilename is replaced with it.
func rewriteBeatmap(content string, factor, hp, cs, ar, od float64, newAudio, newVersion string) string {
	crlf := strings.Contains(content, "\r\n")
	sep := "\n"
	if crlf {
		sep = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	// Split leaves a trailing "" element when content ends with a newline;
	// drop it and re-add the terminator at the end.
	trailing := len(lines) > 0 && lines[len(lines)-1] == ""
	if trailing {
		lines = lines[:len(lines)-1]
	}

	out := make([]string, 0, len(lines))
	section := ""

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			section = strings.Trim(trimmed, "[]")
			out = append(out, line)
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			out = append(out, line)
			continue
		}

		newLine := line
		switch section {
		case "Difficulty":
			if k, _, ok := strings.Cut(trimmed, ":"); ok {
				var val float64
				var known bool
				switch strings.TrimSpace(k) {
				case "HPDrainRate":
					val, known = hp, true
				case "CircleSize":
					val, known = cs, true
				case "ApproachRate":
					val, known = ar, true
				case "OverallDifficulty":
					val, known = od, true
				}
				if known {
					newLine = fmt.Sprintf("%s:%s", strings.TrimSpace(k), fmtNum(val, 2))
				}
			}

		case "Metadata":
			if newVersion != "" && strings.HasPrefix(trimmed, "Version:") {
				newLine = "Version:" + newVersion
			}

		case "General":
			if k, v, ok := strings.Cut(trimmed, ":"); ok {
				switch strings.TrimSpace(k) {
				case "AudioFilename":
					if newAudio != "" {
						newLine = "AudioFilename: " + newAudio
					}
				case "PreviewTime":
					// Only scale real preview points (>= 0).
					if t, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && t >= 0 {
						newLine = "PreviewTime:" + scaleTime(v, factor)
					}
				}
			}

		case "Editor":
			if rest, ok := strings.CutPrefix(trimmed, "Bookmarks:"); ok {
				parts := strings.Split(rest, ",")
				for i, p := range parts {
					parts[i] = scaleTime(p, factor)
				}
				newLine = "Bookmarks: " + strings.Join(parts, ",")
			}

		case "TimingPoints":
			f := strings.Split(trimmed, ",")
			if len(f) >= 2 {
				f[0] = scaleTime(f[0], factor)
				// Positive beatLength = uninherited (red line) -> scale.
				// Negative = inherited % slider velocity -> keep, it is
				// relative to the (now shorter) base beat already.
				if bl, err := strconv.ParseFloat(strings.TrimSpace(f[1]), 64); err == nil && bl > 0 {
					f[1] = fmtNum(bl/factor, 6)
				}
				newLine = strings.Join(f, ",")
			}

		case "HitObjects":
			f := strings.Split(trimmed, ",")
			if len(f) >= 3 {
				f[2] = scaleTime(f[2], factor)
				// Spinners (type bit 3) and mania holds (type bit 7)
				// carry an explicit endTime in field 5. Sliders don't
				// (their duration derives from beatLength x repeats).
				if len(f) >= 6 {
					if typ, err := strconv.ParseInt(strings.TrimSpace(f[3]), 10, 64); err == nil {
						if typ&8 != 0 || typ&128 != 0 {
							// Spinner endTime is plain; a mania hold is
							// `endTime:sampleSet:sampleIndex:...` so keep
							// everything after the first ':' untouched.
							if t, rest, ok := strings.Cut(f[5], ":"); ok {
								f[5] = scaleTime(t, factor) + ":" + rest
							} else {
								f[5] = scaleTime(f[5], factor)
							}
						}
					}
				}
				newLine = strings.Join(f, ",")
			}

		case "Events":
			if rest, ok := strings.CutPrefix(trimmed, "Break,"); ok {
				f := strings.Split(rest, ",")
				if len(f) >= 2 {
					f[0] = scaleTime(f[0], factor)
					f[1] = scaleTime(f[1], factor)
					newLine = "Break," + strings.Join(f, ",")
				}
			}
		}
		out = append(out, newLine)
	}

	result := strings.Join(out, sep)
	if strings.HasSuffix(content, "\n") {
		result += sep
	}
	return result
}
