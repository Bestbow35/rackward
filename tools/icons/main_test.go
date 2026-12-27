package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// The brighter icon is the one for dark backgrounds, whatever the set calls them.
func TestByBrightness(t *testing.T) {
	src := t.TempDir()
	if err := os.Mkdir(filepath.Join(src, "png"), 0o755); err != nil { //nolint:gosec // a test's own directory
		t.Fatal(err)
	}
	for name, c := range map[string]color.Color{"black": color.Black, "white": color.White} {
		img := image.NewNRGBA(image.Rect(0, 0, 8, 8)) // mostly transparent
		img.Set(3, 3, c)
		f, err := os.Create(filepath.Join(src, "png", name+".png")) //nolint:gosec // a test's own directory
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range [][2]string{{"black", "white"}, {"white", "black"}} {
		if l, d := byBrightness(src, c[0], c[1]); l != "black" || d != "white" {
			t.Errorf("%v: light %s, dark %s", c, l, d)
		}
	}
	if l, d := byBrightness(src, "white", "missing"); l != "white" || d != "missing" {
		t.Errorf("one can't be read: %s, %s", l, d)
	}
}
