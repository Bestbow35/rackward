package widgets

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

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

// The page's own figures go before the endpoint's (decision 0121).
func TestFileFlowsPageFirst(t *testing.T) {
	page := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/webhook/fenrus" {
			_, _ = io.WriteString(w, `{"Processing":1,"Failed":3,"Processed":10406,"Unprocessed":0,"Libraries":[]}`)
			return
		}
		_, _ = io.WriteString(w, page)
	}))
	defer srv.Close()
	d, _ := Get("fileflows")
	c, err := NewClient(d, &Conf{URL: srv.URL, Inputs: map[string]string{"key": "token"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	processing := func() any {
		docs, err := ffRead(context.Background(), c, c.Conf, nil)
		if err != nil {
			t.Fatal(err)
		}
		return docs["status"].(map[string]any)["Processing"]
	}
	if n := processing(); n == 0.0 {
		t.Fatal("no counts on the page: the endpoint's should stay")
	}
	pill := func(icon, label string) string {
		return `<i class="frame-icon fas ` + icon + `"></i><span class="frame-label">` + label + `</span>`
	}
	page = "<title>FileFlows</title>" + pill("fa-running", "0 Runners") + pill("fa-clock", "0 Upcoming") + pill("fa-check-circle", "10,406 Finished") + pill("fa-times-circle", "3 Failed")
	if n := processing(); n != 0.0 {
		t.Fatalf("processing = %v, the page says 0", n)
	}
}
