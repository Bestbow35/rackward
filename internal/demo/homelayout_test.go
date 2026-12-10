package demo

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

func TestSeedHomeLayout(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "demo.db"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	m := &widgets.Manager{Store: st, Box: box}
	if err := SeedHomeLayout(ctx, st, m); err != nil {
		t.Fatal(err)
	}
	infos, _ := st.HomeInfos(ctx)
	var kinds []string
	for _, h := range infos {
		kinds = append(kinds, h.Kind)
	}
	if strings.Join(kinds, ",") != "greeting,datetime,widget,search" {
		t.Errorf("info strip: %v", kinds)
	}
	bms, _ := st.HomeBookmarks(ctx)
	for _, b := range bms {
		if !strings.HasPrefix(b.URL, "https://") {
			t.Errorf("a bookmark that isn't a public page: %+v", b)
		}
	}
	look, _ := st.UISetting(ctx, home.SettingLook)
	if l := home.ParseLook(look); len(l.Tabs) != 2 || len(bms) != 3 {
		t.Errorf("look %+v, bookmarks %d", l, len(bms))
	}
	// Seeding again changes nothing (a visitor's changes stay).
	_ = st.DeleteHomeBookmark(ctx, bms[0].ID)
	if err := SeedHomeLayout(ctx, st, m); err != nil {
		t.Fatal(err)
	}
	if again, _ := st.HomeBookmarks(ctx); len(again) != 2 {
		t.Errorf("seeded twice: %d bookmarks", len(again))
	}
}
