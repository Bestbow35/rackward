package model

import "testing"

func TestMaskBits(t *testing.T) {
	for in, want := range map[string]int{
		"255.255.255.0": 24, "255.255.254.0": 23, "255.255.255.255": 32, "0.0.0.0": 0, "255.0.0.0": 8,
		"24": 24, "/24": 24, "0": 0, "32": 32,
		"": 0, "33": 0, "-1": 0, "255.0.255.0": 0, "255.255.255.1": 0, "ffff::": 0, "mask": 0,
	} {
		if got := MaskBits(in); got != want {
			t.Errorf("MaskBits(%q) = %d, want %d", in, got, want)
		}
	}
}
