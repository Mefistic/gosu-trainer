package main

import (
	"strings"
	"testing"
)

const sampleOSU = "osu file format v14\r\n" +
	"\r\n" +
	"[General]\r\n" +
	"AudioFilename: audio.mp3\r\n" +
	"PreviewTime: 1000\r\n" +
	"\r\n" +
	"[Editor]\r\n" +
	"Bookmarks: 500,1500\r\n" +
	"\r\n" +
	"[Metadata]\r\n" +
	"Title:Test Song\r\n" +
	"Version:Hard\r\n" +
	"\r\n" +
	"[Difficulty]\r\n" +
	"HPDrainRate:5\r\n" +
	"CircleSize:4\r\n" +
	"OverallDifficulty:8\r\n" +
	"ApproachRate:9.3\r\n" +
	"\r\n" +
	"[Events]\r\n" +
	"//Background and Video events\r\n" +
	"0,0,\"bg.jpg\",0,0\r\n" +
	"Break,2000,4000\r\n" +
	"\r\n" +
	"[TimingPoints]\r\n" +
	"1000,500,4,1,0,100,1,0\r\n" +
	"2000,-50,4,1,0,100,0,0\r\n" +
	"\r\n" +
	"[HitObjects]\r\n" +
	"256,192,1000,1,0\r\n" +
	"256,192,2000,8,0,4000\r\n" +
	"128,192,3000,128,0,5000:0:0:0:0:\r\n"

func TestScan(t *testing.T) {
	hp, cs, ar, od, audio, bg, version, bpm, hasBPM := scan(sampleOSU)
	if hp != 5 || cs != 4 || ar != 9.3 || od != 8 {
		t.Errorf("difficulty = %v,%v,%v,%v, want 5,4,9.3,8", hp, cs, ar, od)
	}
	if audio != "audio.mp3" {
		t.Errorf("audio = %q, want audio.mp3", audio)
	}
	if bg != "bg.jpg" {
		t.Errorf("bg = %q, want bg.jpg", bg)
	}
	if version != "Hard" {
		t.Errorf("version = %q, want Hard", version)
	}
	if !hasBPM || bpm != 120 {
		t.Errorf("bpm = %v,%v, want 120,true", bpm, hasBPM)
	}
}

func TestRewriteDoublesSpeed(t *testing.T) {
	// factor 2 = 120 -> 240 BPM, audio twice as fast
	out := rewriteBeatmap(sampleOSU, 2, 7, 5.5, 9, 6, "audio_240bpm.mp3", "Hard (240BPM, OD6)")
	for _, want := range []string{
		"AudioFilename: audio_240bpm.mp3",
		"PreviewTime:500",
		"Bookmarks: 250,750",
		"HPDrainRate:7",
		"CircleSize:5.5",
		"ApproachRate:9",
		"OverallDifficulty:6",
		"Break,1000,2000",
		"500,250,4,1,0,100,1,0",            // uninherited beatLength halved
		"1000,-50,4,1,0,100,0,0",           // inherited % untouched
		"256,192,500,1,0",                  // circle time halved
		"256,192,1000,8,0,2000",            // spinner endTime halved
		"128,192,1500,128,0,2500:0:0:0:0:", // mania hold endTime halved, sample data kept
		"Title:Test Song",                  // untouched lines survive
		"Version:Hard (240BPM, OD6)",       // difficulty name carries the settings
		"0,0,\"bg.jpg\",0,0",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rewritten map missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "\r\n") {
		t.Error("CRLF line endings not preserved")
	}
}

func TestNewVersionAndFilename(t *testing.T) {
	// Only changed attributes appear: BPM and OD changed, HP/CS/AR did not.
	mayday := Beatmap{Version: "Mayday", HP: 5, CS: 4, AR: 9, OD: 8, OriginalBPM: 235, HasBPM: true}
	if got := newVersion(mayday, 5, 4, 9, 10, 285); got != "Mayday (285BPM, OD10)" {
		t.Errorf("newVersion = %q, want %q", got, "Mayday (285BPM, OD10)")
	}
	// A suffix from a previous run is replaced, not stacked.
	rerun := mayday
	rerun.Version, rerun.OriginalBPM, rerun.OD = "Mayday (200BPM, OD9)", 200, 9
	if got := newVersion(rerun, 5, 4, 9, 10, 285); got != "Mayday (285BPM, OD10)" {
		t.Errorf("newVersion(re-run) = %q, want %q", got, "Mayday (285BPM, OD10)")
	}
	// A BPM-less suffix from a previous run is replaced too.
	odOnly := mayday
	odOnly.Version, odOnly.OD = "Mayday (OD10)", 10
	if got := newVersion(odOnly, 6, 4, 9, 10, 235); got != "Mayday (HP6)" {
		t.Errorf("newVersion(od-only re-run) = %q, want %q", got, "Mayday (HP6)")
	}
	// Every changed attribute appears.
	if got := newVersion(mayday, 6, 4.5, 10, 10, 285); got != "Mayday (285BPM, HP6, CS4.5, AR10, OD10)" {
		t.Errorf("newVersion(all) = %q, want %q", got, "Mayday (285BPM, HP6, CS4.5, AR10, OD10)")
	}
	// Nothing changed: plain base name, no suffix.
	if got := newVersion(mayday, 5, 4, 9, 8, 235); got != "Mayday" {
		t.Errorf("newVersion(unchanged) = %q, want %q", got, "Mayday")
	}
	// A mapper's own parenthetical is not a diff suffix and is kept.
	cutVer := mayday
	cutVer.Version = "Mayday (cut ver.)"
	if got := newVersion(cutVer, 5, 4, 9, 10, 235); got != "Mayday (cut ver.) (OD10)" {
		t.Errorf("newVersion(cut ver.) = %q, want %q", got, "Mayday (cut ver.) (OD10)")
	}
	if got := newVersion(Beatmap{Version: "Insane", OriginalBPM: 180, HasBPM: true, OD: 8}, 0, 0, 0, 9.3, 182.5); got != "Insane (182.5BPM, OD9.3)" {
		t.Errorf("newVersion = %q, want %q", got, "Insane (182.5BPM, OD9.3)")
	}
	got := outFilename("Artist - Title (Creator) [Mayday].osu", "Mayday (285BPM, OD10)")
	if want := "Artist - Title (Creator) [Mayday (285BPM, OD10)].osu"; got != want {
		t.Errorf("outFilename = %q, want %q", got, want)
	}
	got = outFilename("plain.osu", "Hard (120BPM, OD5)")
	if want := "plain [Hard (120BPM, OD5)].osu"; got != want {
		t.Errorf("outFilename = %q, want %q", got, want)
	}
}

func TestFmtNum(t *testing.T) {
	for _, tc := range []struct {
		v    float64
		want string
	}{
		{5, "5"},
		{5.5, "5.5"},
		{182.5, "182.5"},
		{0, "0"},
		{308.48329, "308.48329"},
	} {
		if got := fmtNum(tc.v, 6); got != tc.want {
			t.Errorf("fmtNum(%v) = %q, want %q", tc.v, got, tc.want)
		}
	}
}
