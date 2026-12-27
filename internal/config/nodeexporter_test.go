package config

import "testing"

func TestNodeExporterAddress(t *testing.T) {
	for in, want := range map[string]string{
		"10.0.0.30":                     "http://10.0.0.30:9100/metrics",
		"web-01:9200":                   "http://web-01:9200/metrics",
		"http://10.0.0.30/":             "http://10.0.0.30:9100/metrics",
		"http://10.0.0.30:9100/metrics": "http://10.0.0.30:9100/metrics",
		"https://web-01.example.com/ne": "https://web-01.example.com/ne",
		"http://[fd00::30]":             "http://[fd00::30]:9100/metrics",
		"":                              "", "ftp://10.0.0.30": "", "http://me:pw@10.0.0.30": "",
	} {
		u, err := (&NodeExporter{Common: Common{URL: in}}).Address()
		got := ""
		if err == nil {
			got = u.String()
		}
		if got != want {
			t.Errorf("%q = %q (%v), want %q", in, got, err, want)
		}
	}
}
