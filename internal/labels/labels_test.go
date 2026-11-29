package labels

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func size(t *testing.T, id string) Size {
	s, ok := SizeByID(id)
	if !ok {
		t.Fatalf("no size %s", id)
	}
	return s
}

func TestDeviceLabelFits(t *testing.T) {
	for _, s := range Sizes {
		ls, err := Build(Request{Size: s, QR: QRDevices, Base: "https://rackward.example.lan/",
			Devices: []Device{{ID: "dev_0123456789abcdef", Name: "sw-core-01", Model: "MikroTik CRS317-1G-16S+", Address: "10.0.0.2", Location: "Rack A · U12"}}})
		if err != nil || len(ls) != 1 {
			t.Fatalf("%s: %v", s.ID, err)
		}
		l := ls[0]
		if l.QR == nil || l.QR.Link != "https://rackward.example.lan/d/dev_0123456789abcdef" {
			t.Fatalf("%s: qr %+v", s.ID, l.QR)
		}
		if len(l.Lines) == 0 || l.Lines[0].Text != "sw-core-01" || !l.Lines[0].Bold {
			t.Errorf("%s: lines %+v", s.ID, l.Lines)
		}
		// Everything inside the label; text right of the QR code.
		q := l.QR
		if q.X < 0 || q.Y < 0 || q.X+q.Size > l.W+0.01 || q.Y+q.Size > l.H+0.01 {
			t.Errorf("%s: qr outside %+v in %gx%g", s.ID, q, l.W, l.H)
		}
		for _, ln := range l.Lines {
			if ln.X < q.X+q.Size || ln.X+ln.Width > l.W-margin+0.01 || ln.Y > l.H-margin+0.01 || ln.Y-ln.Size*0.8 < margin-0.01 {
				t.Errorf("%s: line outside %+v (label %gx%g)", s.ID, ln, l.W, l.H)
			}
			if ln.Size < minFont-0.01 {
				t.Errorf("%s: text too small %+v", s.ID, ln)
			}
		}
		if s.Tape && (l.W < s.W || l.W > MaxTape) {
			t.Errorf("%s: tape length %g", s.ID, l.W)
		}
		if l.H != s.H {
			t.Errorf("%s: height %g", s.ID, l.H)
		}
	}
}

func TestSmallLabelDropsLines(t *testing.T) {
	ls, _ := Build(Request{Size: size(t, "tze-12"), QR: QRNone,
		Devices: []Device{{ID: "d", Name: "nas-01", Model: "TS-464", Address: "10.0.0.9", Location: "Shelf"}}})
	if len(ls[0].Lines) != 3 || ls[0].QR != nil {
		t.Errorf("12 mm tape: %+v", ls[0])
	}
	big, _ := Build(Request{Size: size(t, "dymo-99012"), QR: QRNone,
		Devices: []Device{{ID: "d", Name: "nas-01", Model: "TS-464", Address: "10.0.0.9", Location: "Shelf"}}})
	if len(big[0].Lines) != 4 {
		t.Errorf("36 mm label: %+v", big[0].Lines)
	}
}

func TestLongTextIsCut(t *testing.T) {
	ls, _ := Build(Request{Size: size(t, "dk-11204"), QR: QRNone,
		Devices: []Device{{ID: "d", Name: strings.Repeat("very-long-device-name-", 5)}}})
	ln := ls[0].Lines[0]
	if !strings.HasSuffix(ln.Text, "…") || ln.Width > ls[0].W-2*margin+0.01 {
		t.Errorf("cut %+v", ln)
	}
}

func TestCablesAndPorts(t *testing.T) {
	a := End{DeviceID: "dev_sw", Device: "sw-core-01", Iface: "ether7", Port: "Port 7"}
	b := End{DeviceID: "dev_pve", Device: "pve-01", Iface: "eno1", Port: "eno1"}
	ls, err := Build(Request{Size: size(t, "dk-11201"), QR: QRAll, Base: "http://10.0.0.5:8080",
		Cables: []Cable{{ID: "lnk_1", Tag: "a3f9", A: a, B: b, Speed: "10G"}},
		Ports:  []Port{{End: a, Peer: "pve-01 · eno1"}, {End: End{DeviceID: "dev_sw", Device: "sw-core-01", Iface: "ether8", Port: "Port 8"}}}})
	if err != nil || len(ls) != 4 {
		t.Fatalf("%v %d", err, len(ls))
	}
	text := func(l Label) string {
		var xs []string
		for _, ln := range l.Lines {
			xs = append(xs, ln.Text)
		}
		return strings.Join(xs, " | ")
	}
	if got := text(ls[0]); got != "sw-core-01 · Port 7 | to pve-01 · eno1 | #a3f9 · 10G" {
		t.Errorf("end a: %q", got)
	}
	if got := text(ls[1]); got != "pve-01 · eno1 | to sw-core-01 · Port 7 | #a3f9 · 10G" {
		t.Errorf("end b: %q", got)
	}
	if ls[0].QR.Link != "http://10.0.0.5:8080/d/dev_sw?p=ether7" || ls[1].QR.Link != "http://10.0.0.5:8080/d/dev_pve?p=eno1" {
		t.Errorf("links %q %q", ls[0].QR.Link, ls[1].QR.Link)
	}
	if got := text(ls[2]); got != "Port 7 | to pve-01 · eno1 | sw-core-01" {
		t.Errorf("port: %q", got)
	}
	if got := text(ls[3]); got != "Port 8 | sw-core-01" {
		t.Errorf("free port: %q", got)
	}
	// QR on device labels only: cables get none.
	ls, _ = Build(Request{Size: size(t, "dk-11201"), QR: QRDevices, Base: "http://x", Cables: []Cable{{ID: "l", A: a, B: b}}})
	if ls[0].QR != nil {
		t.Error("cable QR with QRDevices")
	}
}

func TestLimitsAndCustom(t *testing.T) {
	if _, err := Build(Request{Size: size(t, "tze-12"), Devices: make([]Device, MaxLabels+1)}); err == nil {
		t.Error("too many")
	}
	if _, err := Custom(5, 50); err == nil {
		t.Error("custom too small")
	}
	if s, err := Custom(30, 60); err != nil || s.W != 60 || s.H != 30 {
		t.Errorf("custom %+v %v", s, err)
	}
}

func TestPDF(t *testing.T) {
	ls, _ := Build(Request{Size: size(t, "dk-11209"), QR: QRDevices, Base: "http://10.0.0.5:8080",
		Devices: []Device{{ID: "dev_a", Name: "sw-core-01"}, {ID: "dev_b", Name: "nas-01"}, {ID: "dev_c", Name: "pve-01"}}})
	now := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	one, err := PDF(ls, "", now)
	if err != nil || !bytes.HasPrefix(one, []byte("%PDF")) || !bytes.Contains(one, []byte("/Count 3")) ||
		!bytes.Contains(one, []byte("/MediaBox [0 0 175.75 82.20]")) {
		t.Errorf("per label: %v", err)
	}
	sheet, err := PDF(append(append(ls, ls...), ls...), "a4", now)
	if err != nil || !bytes.Contains(sheet, []byte("/Count 1")) || !bytes.Contains(sheet, []byte("/MediaBox [0 0 595.28 841.89]")) {
		t.Errorf("sheet: %v", err)
	}
	if _, err := PDF(ls, "a3", now); err == nil {
		t.Error("unknown sheet")
	}
}
