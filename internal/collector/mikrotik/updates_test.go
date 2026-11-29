package mikrotik

import "testing"

func TestParseUpdates(t *testing.T) {
	snap, err := Parse("crs", "10.0.0.42", load(t))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, u := range snap.Updates {
		got[u.Product] = u.Current + " → " + u.Latest
	}
	if got["RouterOS"] != "7.20.4 → 7.20.6" || got["RouterBOOT"] != "7.19.4 → 7.20.4" || len(got) != 2 {
		t.Errorf("updates = %v", got)
	}

	// No check has run yet: latest-version is absent → up to date as far as it knows.
	raw := load(t)
	raw["system/package/update.json"] = []byte(`{"channel":"stable","installed-version":"7.20.4"}`)
	if snap, err = Parse("crs", "10.0.0.42", raw); err != nil {
		t.Fatal(err)
	}
	for _, u := range snap.Updates {
		if u.Product == "RouterOS" && u.Latest != "" {
			t.Errorf("no check = %+v", u)
		}
	}
}
