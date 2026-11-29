package pdf

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestStandInsAreASCII(t *testing.T) {
	for _, alt := range standIn {
		for i := 0; i < len(alt); i++ {
			if alt[i] >= 0x80 {
				t.Errorf("stand-in %q isn't ASCII", alt)
			}
		}
	}
}

func TestPageSizes(t *testing.T) {
	var d Doc
	p := d.NewPage(62*MM, 29*MM)
	p.Rect(1, 1, 2, 2, 0)
	p.Text(Bold, 9, 3, 3, 0, WinAnsi("sw-core-01 (a)"))
	p.Box(0, 0, 10, 10, 0.3, 0.5, 2)
	d.NewPage(A4W, A4H)
	out, err := d.Write("Labels", time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, []byte("%PDF-1.4")) || !bytes.HasSuffix(out, []byte("%%EOF\n")) {
		t.Fatal("not a PDF")
	}
	s := string(out)
	if !strings.Contains(s, "/MediaBox [0 0 175.75 82.20]") || !strings.Contains(s, "/MediaBox [0 0 595.28 841.89]") || !strings.Contains(s, "/Count 2") {
		t.Errorf("page sizes: %s", s)
	}
	var empty Doc
	if out, err := empty.Write("x", time.Now()); err != nil || !strings.Contains(string(out), "/Count 1") {
		t.Errorf("empty doc: %v", err)
	}
}

func TestTextWidth(t *testing.T) {
	if w := TextWidth(Regular, "AAAA", 10); w < 26.6 || w > 26.8 { // 667 × 4 / 100
		t.Errorf("width %v", w)
	}
	if w := TextWidth(Mono, "ab", 10); w != 12 {
		t.Errorf("mono %v", w)
	}
}

func TestDecode(t *testing.T) {
	if got := Decode(WinAnsi("sw-01 · Port 7 ↔ ü … 日")); got != "sw-01 · Port 7 <-> ü … ?" {
		t.Errorf("decode %q", got)
	}
}
