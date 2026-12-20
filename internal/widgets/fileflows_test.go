package widgets

import "testing"

// Without a token an older FileFlows is read at /api/status, as before
// decision 0088 (the recording in testdata reads the newer endpoint).
func TestFileFlowsOlderAPI(t *testing.T) {
	d, _ := Get("fileflows")
	docs := Docs{"status": map[string]any{"queue": 3.0, "processing": 1.0, "processed": 120.0, "time": "0:42"}}
	got := map[string]Value{}
	for _, v := range evaluate(d, &Conf{Inputs: map[string]string{"version": "1"}}, docs, nil, nil) {
		got[v.Key] = v
	}
	if got["queue"].Value != 3.0 || got["processed"].Value != 120.0 || got["time"].Value != "0:42" {
		t.Errorf("older API: %+v", got)
	}
	if got["failed"].Error == "" || got["saved"].Error == "" {
		t.Errorf("the older API gives neither failed nor saved: %+v", got)
	}
}
