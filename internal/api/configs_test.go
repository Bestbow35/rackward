package api

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The recorded lab's configs: listed with their devices, one version each,
// downloadable, and the first version diffs as all added.
func TestConfigsAPI(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})

	_, body := do(t, nil, http.MethodGet, srv.URL+"/api/configs", "")
	rep := decode[ConfigsReport](t, body)
	var guest *ConfigDTO
	names := map[string]int{}
	for i, c := range rep.Configs {
		names[c.Name]++
		if c.Name == "Container config" && guest == nil {
			guest = &rep.Configs[i]
		}
	}
	if guest == nil || names["UniFi device settings"] == 0 || names["SwitchOS backup"] == 0 {
		t.Fatalf("configs %v", names)
	}
	if guest.DeviceName == "" || guest.Versions != 1 || guest.Size == 0 || guest.Ext != ".conf" {
		t.Errorf("guest config %+v", guest)
	}
	k := url.QueryEscape(guest.Key)

	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/configs/versions?key="+k, "")
	if !strings.Contains(body, guest.Hash) {
		t.Errorf("versions %s", body)
	}

	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/configs/diff?key="+k, "")
	d := decode[ConfigDiff](t, body)
	if d.From != "" || d.To != guest.Hash || d.Added == 0 || d.Removed != 0 || len(d.Rows) == 0 || d.Rows[0].Kind != "added" {
		t.Errorf("first diff %+v", d)
	}

	resp, body := do(t, nil, http.MethodGet, srv.URL+"/api/configs/text?download=1&key="+k, "")
	if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="`) || !strings.HasSuffix(cd, `.conf"`) {
		t.Errorf("disposition %q", cd)
	}
	if !strings.Contains(body, "hostname: ") {
		t.Errorf("text %s", body)
	}

	resp, _ = do(t, nil, http.MethodGet, srv.URL+"/api/configs/text?key=nope", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown key: %d", resp.StatusCode)
	}
	resp, _ = do(t, nil, http.MethodGet, srv.URL+"/api/configs/diff?key="+k+"&to=0000", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown hash: %d", resp.StatusCode)
	}
}
