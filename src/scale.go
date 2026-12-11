package main

import "math"

// AR/OD scaling with the rate, following funorange's osu-trainer
// (DifficultyCalculator): convert the setting to its timing window,
// divide by the rate, convert back. This matches how the game itself
// scales AR/OD under DT (rate 1.5) / HT (rate 0.75), unlike a plain
// multiplication, because approach time and OD windows are affine in
// AR/OD, not proportional.
//
// The results are rounded to the game's 0.1 grid and clamped to
// 0..11 (the slider limits).

func arToMs(ar float64) float64 {
	if ar <= 5 {
		return 1800 - ar*120
	}
	return 1200 - (ar-5)*150
}

func msToAR(ms float64) float64 {
	best, bestDiff := 0.0, math.Inf(1)
	for i := 0; i <= 110; i++ {
		ar := float64(i) / 10
		if d := math.Abs(arToMs(ar) - ms); d < bestDiff {
			best, bestDiff = ar, d
		}
	}
	return best
}

// scaledAR is the AR whose approach time is origAR's divided by rate:
// scaledAR(9.3, 1.5) = 10.5 (what DT would make of AR 9.3).
func scaledAR(origAR, rate float64) float64 {
	if rate <= 0 {
		return origAR
	}
	return clampf(msToAR(arToMs(origAR)/rate), 0, 11)
}

func odToMs(od float64) float64 { return -6*od + 79.5 }

// scaledOD is the OD whose 300-window is origOD's divided by rate:
// scaledOD(8, 1.5) = 9.8 (what DT would make of OD 8).
func scaledOD(origOD, rate float64) float64 {
	if rate <= 0 {
		return origOD
	}
	od := (79.5 - odToMs(origOD)/rate) / 6
	return clampf(math.Round(od*10)/10, 0, 11)
}
