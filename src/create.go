package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// createSets writes one modified .osu per input map, in the same folder as
// the original, with the changed settings in its difficulty name: the
// Metadata Version (and the filename's [brackets]) become e.g.
// "Mayday (285BPM, OD10)" — only attributes that differ from the original
// are listed; unchanged ones are omitted. The sped-up audio (when the tempo changed) is
// written next to it as well; everything else (background, hitsounds) is
// already in that folder and is referenced as before. Originals are never
// touched, and re-running with the same values overwrites the same file.
//
// Maps are grouped by folder so difficulties from one set share one tempo
// factor (and one sped-up audio file). It does file IO and runs ffmpeg, so
// call it from a goroutine. Returns the written .osu paths.
func createSets(maps []Beatmap, hp, cs, ar, od, bpm float64, pitch bool) ([]string, error) {
	// Group by parent directory, preserving order.
	var dirs []string
	groups := map[string][]int{}
	for i, m := range maps {
		dir := filepath.Dir(m.Path)
		if _, seen := groups[dir]; !seen {
			dirs = append(dirs, dir)
		}
		groups[dir] = append(groups[dir], i)
	}

	var outputs []string
	for _, dir := range dirs {
		outs, err := createGroup(dir, groups[dir], maps, hp, cs, ar, od, bpm, pitch)
		if err != nil {
			return outputs, err
		}
		outputs = append(outputs, outs...)
	}
	return outputs, nil
}

// diffPart matches one entry of a diff suffix this app appended earlier:
// "285BPM" or "OD10" / "HP5" / "CS4.5" / "AR9.3".
var diffPart = regexp.MustCompile(`^([0-9]+(\.[0-9]+)?BPM|(HP|CS|AR|OD)[0-9]+(\.[0-9]+)?)$`)

// stripDiffSuffix drops a trailing "(285BPM, OD10)"-style suffix left by a
// previous run of this app, so suffixes are replaced, not stacked. Any
// other trailing parenthetical in the mapper's name is kept.
func stripDiffSuffix(version string) string {
	base := strings.TrimSpace(version)
	if i := strings.LastIndex(base, " ("); i >= 0 && strings.HasSuffix(base, ")") {
		inner := base[i+2 : len(base)-1]
		parts := strings.Split(inner, ", ")
		all := len(parts) > 0
		for _, p := range parts {
			if !diffPart.MatchString(p) {
				all = false
				break
			}
		}
		if all {
			base = strings.TrimSpace(base[:i])
		}
	}
	return base
}

func changed(a, b float64) bool { return math.Abs(a-b) > 0.001 }

// newVersion is the difficulty name with the changed settings appended:
// a map originally at 235 BPM / OD8 set to 285 BPM / OD10 becomes
// "Mayday (285BPM, OD10)"; attributes left unchanged are omitted, and
// with no changes at all the name is the plain (stripped) base.
func newVersion(m Beatmap, hp, cs, ar, od, resultBPM float64) string {
	base := stripDiffSuffix(m.Version)
	if base == "" {
		base = "Unnamed"
	}
	var parts []string
	if m.HasBPM && changed(resultBPM, m.OriginalBPM) {
		parts = append(parts, fmtNum(resultBPM, 1)+"BPM")
	}
	if changed(hp, m.HP) {
		parts = append(parts, "HP"+fmtNum(hp, 1))
	}
	if changed(cs, m.CS) {
		parts = append(parts, "CS"+fmtNum(cs, 1))
	}
	// AR/OD exactly at the rate-scaled originals (scale.go: what the
	// map would effectively have at this rate, e.g. under DT) are not
	// a modification — the rate already accounts for them, so they
	// stay out of the diff name. Manually moving AR/OD off the scaled
	// values lists them again.
	factor := 1.0
	if m.HasBPM && m.OriginalBPM > 0 {
		factor = resultBPM / m.OriginalBPM
	}
	if changed(ar, m.AR) && changed(ar, scaledAR(m.AR, factor)) {
		parts = append(parts, "AR"+fmtNum(ar, 1))
	}
	if changed(od, m.OD) && changed(od, scaledOD(m.OD, factor)) {
		parts = append(parts, "OD"+fmtNum(od, 1))
	}
	if len(parts) == 0 {
		return base
	}
	return fmt.Sprintf("%s (%s)", base, strings.Join(parts, ", "))
}

// outFilename is the .osu filename carrying the new difficulty name:
// "Artist - Title (Creator) [Mayday].osu" -> "... [Mayday (285BPM, OD10)].osu".
func outFilename(path, version string) string {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if i := strings.LastIndex(stem, " ["); i >= 0 {
		stem = stem[:i]
	}
	name := fmt.Sprintf("%s [%s].osu", stem, sanitizeFilename(version))
	return name
}

func sanitizeFilename(s string) string {
	return strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?",
		"_", "\"", "_", "<", "_", ">", "_", "|", "_").Replace(s)
}

func createGroup(dir string, idxs []int, maps []Beatmap, hp, cs, ar, od, bpm float64, pitch bool) ([]string, error) {
	first := maps[idxs[0]]
	origBPM := first.OriginalBPM
	if !first.HasBPM || origBPM <= 0 {
		origBPM = bpm
	}
	factor := 1.0
	if origBPM > 0 {
		factor = bpm / origBPM
	}
	// DT compensation (funorange's osu-trainer): AR/OD above 10 cannot
	// be written to the map, so when the intended AR or OD exceeds 10
	// the written map is slowed by DT's 1.5x — BPM and AR/OD divided
	// back by applying the scale formulas at rate 1/1.5 — and playing
	// it with DT/NC restores the intended BPM and attributes. The
	// difficulty name still shows the intended values.
	compensateDT := ar > 10 || od > 10
	exportRate := factor
	exportAR, exportOD := ar, od
	if compensateDT {
		exportRate = factor / 1.5
		exportAR = scaledAR(ar, 1.0/1.5)
		exportOD = scaledOD(od, 1.0/1.5)
	}
	tempoChanged := exportRate < 0.999 || exportRate > 1.001

	// Sped-up audio: once per unique audio filename in this folder, next
	// to the .osu files. At 1.00x the original audio is referenced as-is.
	audioMap := map[string]string{}
	if tempoChanged {
		for _, i := range idxs {
			m := maps[i]
			if m.Audio == "" {
				continue
			}
			if _, done := audioMap[m.Audio]; done {
				continue
			}
			newName := spedAudioFilename(m.Audio, origBPM*exportRate, pitch, compensateDT)
			src := filepath.Join(dir, m.Audio)
			dst := filepath.Join(dir, newName)
			if _, err := os.Stat(src); err != nil {
				return nil, fmt.Errorf("audio file not found next to the .osu: %s", src)
			}
			if err := changeSpeed(src, dst, exportRate, pitch); err != nil {
				return nil, err
			}
			audioMap[m.Audio] = newName
		}
	}

	var outputs []string
	for _, i := range idxs {
		m := maps[i]
		// This map's resulting BPM (its own timing scaled by the group factor).
		resultBPM := bpm
		if m.HasBPM {
			resultBPM = m.OriginalBPM * factor
		}
		version := newVersion(m, hp, cs, ar, od, resultBPM)
		newAudio := audioMap[m.Audio] // "" at 1.00x: keep the original reference
		rewritten := rewriteBeatmap(m.Content, exportRate, hp, cs, exportAR, exportOD, newAudio, version)
		dst := filepath.Join(dir, outFilename(m.Path, version))
		if filepath.Clean(dst) == filepath.Clean(m.Path) {
			// Nothing changed (no diff suffix): writing would overwrite
			// the original file with itself. Skip it.
			continue
		}
		if err := os.WriteFile(dst, []byte(rewritten), 0o644); err != nil {
			return nil, fmt.Errorf("could not write %s: %w", dst, err)
		}
		outputs = append(outputs, dst)
	}
	return outputs, nil
}
