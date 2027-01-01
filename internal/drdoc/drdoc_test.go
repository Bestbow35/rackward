package drdoc

import (
	"bytes"
	"compress/zlib"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func testInput() *Input {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	dev := func(id string, kind model.DeviceKind) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Name: id, Kind: kind, Status: model.StatusUp, MgmtIP: "10.0.0." + strconv.Itoa(len(id))},
			Present: true, FirstSeen: now.Add(-48 * time.Hour), LastSeen: now}
	}
	guest := func(id, gid string) diff.Device {
		d := dev(id, model.KindServer)
		d.ParentID, d.GuestKind, d.GuestID, d.MgmtIP = "pve", model.GuestLXC, gid, ""
		return d
	}
	st := &diff.State{Devices: []diff.Device{dev("gw", model.KindRouter), dev("core", model.KindSwitch), dev("pve", model.KindServer),
		dev("nas", model.KindNAS), dev("ups", model.KindClient), dev("laptop", model.KindClient), dev("idrac", model.KindClient),
		guest("web", "101"), guest("db", "100"), guest("old", "102")}}
	link := func(a, ap, b, bp string) {
		st.Links = append(st.Links, diff.Link{ID: a + b, Status: diff.LinkUp, LastSeen: now,
			Link: model.Link{A: model.Endpoint{DeviceID: a, Interface: ap}, B: model.Endpoint{DeviceID: b, Interface: bp}}})
	}
	link("gw", "eth1", "core", "Port1")
	link("core", "Port5", "pve", "eno1")
	link("core", "Port6", "nas", "eth0")
	link("core", "Port7", "laptop", "")
	link("core", "Port8", "ups", "")
	st.Power = []diff.PowerState{{PowerInfo: model.PowerInfo{DeviceID: "ups", Kind: model.PowerUPS, Name: "ups", RuntimeS: model.F(1800)}}}
	st.Configs = []diff.ConfigState{
		{Key: "c1", DeviceID: "db", Name: "Container config", Content: "hostname: db\nonboot: 1\nstartup: order=1,up=30\n", Since: now},
		{Key: "c2", DeviceID: "web", Name: "Container config", Content: "hostname: web\nonboot: 1\n", Since: now},
		{Key: "c3", DeviceID: "old", Name: "Container config", Content: "hostname: old\n", Since: now},
		{Key: "c4", DeviceID: "core", Name: "SwitchOS backup", Content: "x", Since: now},
	}
	svcs := []store.Service{{ID: 1, Name: "HTTP :80", DeviceID: "web", DeviceName: "web", Check: store.Check{Target: "http://10.0.1.1"}},
		{ID: 2, Name: "pg", DeviceID: "db", DeviceName: "db", Check: store.Check{Target: "10.0.1.14:5432"}}}
	notes := []store.Note{
		{ID: 1, Subject: "", Kind: "runbook", Title: "Power cut", Body: "# Steps\n1. Wait\n2. **Start** the NAS", Version: 2, UpdatedAt: now},
		{ID: 2, Subject: "device:nas", Kind: "runbook", Title: "Disk swap", Body: "Offline, swap, replace.", Version: 1, UpdatedAt: now,
			Attachments: []store.Attachment{{Name: "manual.pdf"}}},
		{ID: 3, Subject: "service:1", Kind: "note", Title: "Web app", Body: "Its data is on the NAS.", Version: 1, UpdatedAt: now},
		{ID: 4, Subject: "device:dev_gone", Kind: "note", Title: "The old NAS", Body: "Sold.", Version: 1, UpdatedAt: now},
	}
	return &Input{Options: Options{Now: now, Version: "v1.2.3"}, State: st, Services: svcs,
		Feeds: []store.PowerFeed{{Feed: "ups:ups/ups", DeviceID: "pve"}, {Feed: "ups:ups/ups", DeviceID: "nas", Outlet: "3"}},
		BMCs:  []store.BMC{{DeviceID: "idrac", HostDeviceID: "pve"}},
		Racks: []store.Rack{{Name: "Rack A", Items: []store.RackItem{{DeviceID: "pve", Position: 10, Height: 2}}}},
		Rooms: []store.HomeRoom{{Name: "Den", Items: []store.RackItem{{DeviceID: "nas", Spot: "Cupboard"}}}},
		Notes: notes,
		Creds: []store.CredentialRef{{Subject: "device:pve", Location: "Vault › pve root"}},
		Media: &store.MediaState{},
	}
}

func TestBuild(t *testing.T) {
	doc := Build(testInput())
	md := doc.Markdown
	order := []string{"# Disaster recovery plan", "## At a glance", "## Boot order",
		"1. **Power**: ups.", "2. **Network**: gw, core.", "3. **Storage**: nas.", "4. **Servers**: pve.",
		"5. **Guests on pve**", "100 db (container (LXC)): starts at boot, order 1, then waits 30 s",
		"101 web (container (LXC)): starts at boot", "102 old (container (LXC)): **not started at boot**",
		"6. **Check the services** (2 services)",
		"## Power", "### ups", "## Network", "### gw", "### core", "## Storage", "### nas", "## Servers", "### pve",
		"## Runbooks and notes for the whole lab", "### Runbook: Power cut", "#### Steps",
		"## Services to check", "## Notes about things not in the inventory now", "### Note: The old NAS", "## What's missing"}
	at := 0
	for _, want := range order {
		i := strings.Index(md[at:], want)
		if i < 0 {
			t.Fatalf("%q missing after offset %d:\n%s", want, at, md)
		}
		at += i + len(want)
	}
	for _, want := range []string{
		"- **Uplink:** core port Port5",
		"- **Management controller:** idrac at 10.0.0.5",
		"- **Rack:** Rack A · U10–U11",
		"- **Room:** Den · Cupboard",
		"- **Power:** on ups outlet 3",
		"- **Credentials:** Vault › pve root",                             // never a secret, a place
		"- **Credentials:** *not recorded*",                               // the others
		"- **If it goes down:** 7 devices and 2 services go down with it", // core: all but gw and the controller
		"- **Config kept in Rackward:** SwitchOS backup",
		"#### Runbook: Disk swap", "*Attached in Rackward:* manual.pdf",
		"##### Note: web: Web app", // a service's note under its guest
		"| HTTP :80 | web | http://10.0.1.1 |",
		"- **No credentials location** (4): ups, gw, core, nas",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("no %q in:\n%s", want, md)
		}
	}
	if strings.Contains(md, "### laptop") || strings.Contains(md, "### idrac") {
		t.Errorf("clients and controllers get no section of their own:\n%s", md)
	}
	if doc.Devices != 5 || doc.Guests != 3 || doc.Documented != 2 {
		t.Errorf("counts %+v", doc)
	}
	kinds := map[string]int{}
	for _, g := range doc.Gaps {
		kinds[g.Kind]++
	}
	if kinds["credentials"] != 4 || kinds["runbook"] != 4 { // nas has one
		t.Errorf("gaps %v", kinds)
	}
}

// Data that isn't a device (a NAS's datasets) is listed under its host,
// counted, and in "What's missing".
func TestBuildHostedBackups(t *testing.T) {
	in := testInput()
	in.State.Backups = []model.BackupInfo{{DeviceID: "nas", Kind: "truenas", Source: "nas", Name: "nas",
		Protect: []model.BackupTarget{{Target: "dataset/tank/media", Name: "tank/media", DeviceID: ""}}}}
	doc := Build(in)
	for _, want := range []string{"- Backups: 0 ok, 1 need a look", "- **Backups of its data:**\n  - tank/media: **none**",
		"- **No recent backup** (1): tank/media"} {
		if !strings.Contains(doc.Markdown, want) {
			t.Errorf("no %q in:\n%s", want, doc.Markdown)
		}
	}
}

// pdfText inflates every content stream and collects the text shown.
func pdfText(t *testing.T, pdf []byte) (string, int) {
	t.Helper()
	streams := regexp.MustCompile(`(?s)stream\n(.*?)\nendstream`).FindAllSubmatch(pdf, -1)
	var all strings.Builder
	for _, s := range streams {
		r, err := zlib.NewReader(bytes.NewReader(s[1]))
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`\(((?:\\.|[^\\)])*)\) Tj`).FindAllSubmatch(b, -1) {
			all.Write(m[1])
			all.WriteByte('\n')
		}
	}
	return all.String(), len(streams)
}

func TestPDF(t *testing.T) {
	doc := Build(testInput())
	// A long note body: several pages, long words cut, a wide table.
	md := doc.Markdown + "\n\n## Long\n\n" + strings.Repeat("A paragraph with →arrows and ünïcode ✓ text. ", 400) +
		"\n\n" + strings.Repeat("x", 300) + "\n\n```\n" + strings.Repeat("code line (with parens) \\ and more\n", 80) + "```\n"
	pdf, err := PDF(md, Title, doc.GeneratedAt)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4")) || !bytes.HasSuffix(pdf, []byte("%%EOF\n")) {
		t.Fatal("not a PDF")
	}
	// The xref offsets point at their objects.
	m := regexp.MustCompile(`startxref\n(\d+)`).FindSubmatch(pdf)
	xref, _ := strconv.Atoi(string(m[1]))
	if !bytes.HasPrefix(pdf[xref:], []byte("xref\n")) {
		t.Fatalf("startxref %d doesn't point at the xref table", xref)
	}
	rows := regexp.MustCompile(`(\d{10}) 00000 n `).FindAllSubmatch(pdf[xref:], -1)
	for i, r := range rows {
		off, _ := strconv.Atoi(string(r[1]))
		if want := strconv.Itoa(i+1) + " 0 obj"; !bytes.HasPrefix(pdf[off:], []byte(want)) {
			t.Fatalf("object %d at %d: %q", i+1, off, pdf[off:off+12])
		}
	}
	text, pages := pdfText(t, pdf)
	if pages < 4 {
		t.Errorf("%d pages", pages)
	}
	for _, want := range []string{"Disaster recovery plan", "Boot order", "Vault \x9b pve root", "->arrows and \xfcn\xefcode v text.",
		"Page 1 of " + strconv.Itoa(pages), "code line \\(with parens\\) \\\\ and more"} {
		if !strings.Contains(text, want) {
			t.Errorf("PDF text has no %q", want)
		}
	}
	if strings.Contains(text, "**") || strings.Contains(text, "](") {
		t.Errorf("Markdown syntax left in the PDF text")
	}
}

func TestParseInline(t *testing.T) {
	sp := parseInline("a **b** *c* `d` [e](https://x.test) [f](#/device/1) snake_case_name \\*g\\*", fRegular)
	var got []string
	for _, s := range sp {
		got = append(got, strconv.Itoa(int(s.f))+":"+s.text)
	}
	want := "0:a |1:b|0: |2:c|0: |3:d|0: |0:e|0: (https://x.test)|0: |0:f|0: snake_case_name *g*"
	if strings.Join(got, "|") != want {
		t.Errorf("spans\n got %s\nwant %s", strings.Join(got, "|"), want)
	}
	bs := parseMarkdown("# T\npara\nline two\n\n- a\n  more\n  - [x] b\n3. c\n\n> q\n\n---\n| h | i |\n|---|---|\n| 1 | 2 \\| 3 |\n")
	kinds := ""
	for _, b := range bs {
		kinds += strconv.Itoa(int(b.kind))
	}
	if kinds != "10222456" {
		t.Errorf("blocks %+v", bs)
	}
	if bs[1].text != "para line two" || bs[2].text != "a more" || bs[3].task != 1 || bs[3].level != 1 || bs[4].marker != "3." ||
		bs[7].rows[1][1] != "2 | 3" {
		t.Errorf("blocks %+v", bs)
	}
}

func TestWinAnsi(t *testing.T) {
	if got := winAnsi("a · b → c ✓ € ü 日"); got != "a \xb7 b -> c v \x80 \xfc ?" {
		t.Errorf("winAnsi %q", got)
	}
}
