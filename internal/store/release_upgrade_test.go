package store

import (
	"compress/gzip"
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// releaseFixtures holds one database per release: that release's demo lab after
// a few scans (`make upgrade-fixture`, testdata/store/synthetic-releases/README.md).
const releaseFixtures = "../../testdata/store/synthetic-releases"

// Rows a migration removes on purpose, by table. Anything else that has fewer
// rows after an upgrade is data loss.
var upgradeDrops = map[string]string{
	"rack_undo": "00058, 00101: a racks undo from before gear or rooms can't be put back",
}

// Every release's database upgrades to the current schema with its data intact
// and still readable through the store: a migration that runs without an error
// can still leave the devices missing from the UI.
func TestUpgradeFromEveryRelease(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(releaseFixtures, "v*.db.gz"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 19 { // one per schema up to v1.18.0, then one with each release
		t.Fatalf("%d release databases in %s, want one for every schema since v1.0.2", len(files), releaseFixtures)
	}
	for _, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f), ".db.gz"), func(t *testing.T) {
			t.Parallel()
			upgradeRelease(t, f)
		})
	}
}

func upgradeRelease(t *testing.T, fixture string) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "rackward.db")
	unzipFixture(t, fixture, path)
	before := rowCounts(t, path)
	if before["device"] == 0 || before["link"] == 0 || before["note"] == 0 || before["rack_item"] == 0 {
		t.Fatalf("the fixture is missing the demo's data: %v", before)
	}

	s, err := Open(ctx, path, quiet())
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if v := s.SchemaVersion(); v != LatestSchema() {
		t.Errorf("schema %d after the upgrade, want %d", v, LatestSchema())
	}

	// Nothing read back through the store went missing.
	st, err := s.LoadState(ctx)
	must(t, err)
	notes, err := s.NoteList(ctx, NoteQuery{})
	must(t, err)
	creds, err := s.CredentialRefs(ctx)
	must(t, err)
	racks, err := s.Racks(ctx)
	must(t, err)
	rooms, err := s.Rooms(ctx)
	must(t, err)
	cables, err := s.RackCables(ctx)
	must(t, err)
	floors, err := s.Floors(ctx)
	must(t, err)
	assets, err := s.Assets(ctx)
	must(t, err)
	feeds, err := s.PowerFeeds(ctx)
	must(t, err)
	events, err := s.Events(ctx, EventQuery{Limit: 100000})
	must(t, err)
	rackItems, floorItems := 0, 0
	for _, r := range racks {
		rackItems += len(r.Items)
	}
	for _, r := range rooms { // gear is in a rack or in a room
		rackItems += len(r.Items)
	}
	for _, f := range floors {
		floorItems += len(f.Items)
	}
	for _, c := range []struct {
		what  string
		table string
		got   int
	}{
		{"devices", "device", len(st.Devices)}, {"links", "link", len(st.Links)},
		{"interfaces", "interface", len(st.Interfaces)}, {"addresses", "address", len(st.Addresses)},
		{"notes", "note", len(notes)}, {"credential locations", "credential_ref", len(creds)},
		{"racks", "rack", len(racks)}, {"rooms", "room", len(rooms)}, {"rack items", "rack_item", rackItems}, {"rack cables", "rack_cable", len(cables)},
		{"floors", "floor", len(floors)}, {"floor items", "floor_item", floorItems},
		{"assets", "asset", len(assets)}, {"power feeds", "power_feed", len(feeds)}, {"events", "event", len(events)},
	} {
		if c.got != before[c.table] {
			t.Errorf("%s: %d read back after the upgrade, %d in the database before", c.what, c.got, before[c.table])
		}
	}
	_ = s.Close()

	// No table lost rows (or vanished) unless a migration means to.
	after := rowCounts(t, path)
	for table, n := range before {
		if why, ok := upgradeDrops[table]; ok {
			t.Logf("%s: %d → %d rows (%s)", table, n, after[table], why)
			continue
		}
		if m, ok := after[table]; !ok {
			t.Errorf("table %s (%d rows) is gone after the upgrade", table, n)
		} else if m < n {
			t.Errorf("table %s: %d rows before the upgrade, %d after", table, n, m)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func unzipFixture(t *testing.T, src, dst string) {
	t.Helper()
	in, err := os.Open(src)
	must(t, err)
	defer func() { _ = in.Close() }()
	z, err := gzip.NewReader(in)
	must(t, err)
	out, err := os.Create(dst)
	must(t, err)
	if _, err := io.Copy(out, z); err != nil { //nolint:gosec // our own small test fixture
		t.Fatal(err)
	}
	must(t, out.Close())
}

// rowCounts returns every table's row count (goose's own table left out).
func rowCounts(t *testing.T, path string) map[string]int {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	must(t, err)
	defer func() { _ = db.Close() }()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'
		AND name NOT LIKE 'sqlite_%' AND name != 'goose_db_version' ORDER BY name`)
	must(t, err)
	defer func() { _ = rows.Close() }()
	var names []string
	for rows.Next() {
		var n string
		must(t, rows.Scan(&n))
		names = append(names, n)
	}
	must(t, rows.Err())
	out := map[string]int{}
	for _, n := range names {
		var c int
		must(t, db.QueryRow(`SELECT count(*) FROM "`+n+`"`).Scan(&c))
		out[n] = c
	}
	return out
}
