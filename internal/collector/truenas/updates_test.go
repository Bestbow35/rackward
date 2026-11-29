package truenas

import (
	"strings"
	"testing"
)

func TestParseUpdate(t *testing.T) {
	snap, err := Parse("nas", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Updates) != 1 {
		t.Fatalf("updates = %+v", snap.Updates)
	}
	u := snap.Updates[0]
	if u.Product != "TrueNAS" || u.Current != "25.10.3" || u.Latest != "25.10.8" || u.DeviceKey != devKey ||
		!strings.HasPrefix(u.Notes, "This maintenance release") {
		t.Errorf("update = %+v", u)
	}

	raw := load(t)
	raw[FileUpdate] = []byte(`{"code":"NORMAL","status":{"current_version":{"train":"T"},"new_version":null}}`)
	if snap, err = Parse("nas", raw); err != nil || len(snap.Updates) != 1 || snap.Updates[0].Latest != "" {
		t.Errorf("up to date = %+v, %v", snap.Updates, err)
	}

	// The NAS couldn't check: no report (the last one stays), a warning.
	raw[FileUpdate] = []byte(`{"code":"ERROR","error":"Unable to connect to update server","status":null}`)
	if snap, err = Parse("nas", raw); err != nil || len(snap.Updates) != 0 || len(snap.Warnings) == 0 {
		t.Errorf("couldn't check = %+v %v, %v", snap.Updates, snap.Warnings, err)
	}
}
