package main

import "testing"

// Values cross-checked against funorange's DifficultyCalculator:
// approach/OD windows divided by the rate, converted back, 0.1 grid.
func TestScaledAROD(t *testing.T) {
	for _, tc := range []struct {
		fn   func(float64, float64) float64
		in   float64
		rate float64
		want float64
	}{
		{scaledAR, 9.3, 1.5, 10.5},       // AR 9.3 with DT
		{scaledAR, 9.3, 0.75, 8.1},       // AR 9.3 with HT
		{scaledAR, 5, 1.5, 7.7},          // kink point
		{scaledAR, 9.3, 1, 9.3},          // identity
		{scaledAR, 10.5, 1.0 / 1.5, 9.2}, // DT compensation inverse
		{scaledAR, 0, 2, 7},              // 1800ms / 2 = 900ms -> AR 7
		{scaledOD, 8, 1.5, 9.8},          // OD 8 with DT
		{scaledOD, 9.3, 1.5, 10.6},       // OD 9.3 with DT
		{scaledOD, 8, 0.75, 6.3},         // OD 8 with HT: ms 31.5/0.75=42 -> (79.5-42)/6=6.25 -> 6.3
		{scaledOD, 10.6, 1.0 / 1.5, 9.3}, // DT compensation inverse
		{scaledOD, 8, 1, 8},              // identity
	} {
		if got := tc.fn(tc.in, tc.rate); got != tc.want {
			t.Errorf("scale(%v, %v) = %v, want %v", tc.in, tc.rate, got, tc.want)
		}
	}
	// Clamped to the 0..11 slider limits.
	if got := scaledAR(10, 4); got > 11 {
		t.Errorf("scaledAR(10,4) = %v, want <= 11", got)
	}
	if got := scaledOD(10, 4); got > 11 {
		t.Errorf("scaledOD(10,4) = %v, want <= 11", got)
	}
	if got := scaledOD(0.5, 0.25); got < 0 {
		t.Errorf("scaledOD(0.5,0.25) = %v, want >= 0", got)
	}
}
