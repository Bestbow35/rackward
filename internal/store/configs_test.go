package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/configs"
	"github.com/Bestbow35/rackward/internal/diff"
)

func TestConfigVersions(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	cs := func(text string, isNew bool, at time.Time) []diff.ConfigState {
		return []diff.ConfigState{{Key: "sw|dev_s|SwitchOS backup", DeviceID: "dev_s", Source: "sw", Name: "SwitchOS backup",
			Format: "ini", Ext: ".txt", Hash: configs.Hash(text), Content: text, Since: at, Checked: at, New: isNew}}
	}
	v1, v2 := "[sys.b]\nid = 'a'\n", "[sys.b]\nid = 'b'\nnew = 1\n"
	save := func(c []diff.ConfigState) {
		t.Helper()
		next.Configs = c
		if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
			t.Fatal(err)
		}
		evs = nil
	}
	save(cs(v1, true, now))
	save(cs(v1, false, now)) // unchanged: no version
	save(cs(v2, true, now.Add(time.Hour)))
	save(cs(v1, true, now.Add(2*time.Hour))) // back to v1: a version, the same text

	st, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Configs) != 1 || st.Configs[0].Content != v1 || st.Configs[0].New {
		t.Fatalf("state %+v", st.Configs)
	}
	vs, err := s.ConfigVersions(ctx, "sw|dev_s|SwitchOS backup")
	if err != nil || len(vs) != 3 {
		t.Fatalf("versions %+v %v", vs, err)
	}
	if vs[0].Hash != configs.Hash(v1) || vs[1].Hash != configs.Hash(v2) || vs[1].Added != 2 || vs[1].Removed != 1 {
		t.Errorf("versions %+v", vs)
	}
	var blobs int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM config_blob`).Scan(&blobs); err != nil || blobs != 2 {
		t.Errorf("blobs %d %v", blobs, err)
	}
	text, err := s.ConfigText(ctx, "sw|dev_s|SwitchOS backup", configs.Hash(v2))
	if err != nil || text != v2 {
		t.Errorf("text %q %v", text, err)
	}
	if _, err := s.ConfigText(ctx, "other", configs.Hash(v2)); !errors.Is(err, ErrNoConfig) {
		t.Errorf("another config's hash: %v", err)
	}
	list, err := s.Configs(ctx, "dev_s")
	if err != nil || len(list) != 1 || list[0].Versions != 3 || list[0].Size != len(v1) {
		t.Errorf("list %+v %v", list, err)
	}
	if !strings.HasPrefix(list[0].Since, "2026-11-26T14:00") {
		t.Errorf("since %s", list[0].Since)
	}
}
