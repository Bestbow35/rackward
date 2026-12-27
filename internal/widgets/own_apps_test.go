package widgets

import (
	"encoding/json"
	"testing"
)

// valuesOf reads a widget from these answers, by field.
func valuesOf(t *testing.T, slug string, answers map[string]string) map[string]Value {
	t.Helper()
	d, ok := Get(slug)
	if !ok {
		t.Fatalf("no widget %s", slug)
	}
	f := fixture{Answers: map[string]json.RawMessage{}}
	for k, v := range answers {
		f.Answers[k] = json.RawMessage(v)
	}
	vals, _, err := readAnswers(t, d, f)
	if err != nil {
		t.Fatalf("%s: %v", slug, err)
	}
	out := map[string]Value{}
	for _, v := range vals {
		out[v.Key] = v
	}
	return out
}

// Dokploy's own totals are used where it has them; the fixture covers the
// older versions, whose project list is counted.
func TestDokployTotals(t *testing.T) {
	v := valuesOf(t, "dokploy", map[string]string{"GET /api/project.homeStats": `{"projects":4,"environments":5,"applications":7,"compose":2,"databases":3,"services":12,"status":{"running":10,"error":1,"idle":1}}`})
	if v["projects"].Value != 4.0 || v["services"].Value != 12.0 || v["running"].Value != 10.0 || v["error"].Value != 1.0 {
		t.Errorf("%+v", v)
	}
}

// An empty list may come as null; another app's answer is an error, never a 0.
func TestEmptyIsNotWrong(t *testing.T) {
	if v := valuesOf(t, "semaphore", map[string]string{"GET /api/projects": `null`}); v["projects"].Value != 0.0 || v["projects"].Error != "" {
		t.Errorf("no projects: %+v", v["projects"])
	}
	for slug, answers := range map[string]map[string]string{
		"ollama":       {"GET /api/tags": `"hello"`, "GET /api/ps": `[]`},
		"alertmanager": {"GET /api/v2/alerts": `{"status":"ok"}`, "GET /api/v2/silences": `{}`},
		"influxdb":     {"GET /health": `{"status":"ok"}`, "GET /api/v2/buckets": `[]`},
	} {
		for k, v := range valuesOf(t, slug, answers) {
			if v.Error == "" && v.Value != nil && v.Value != "" {
				t.Errorf("%s.%s = %v from another app's answer", slug, k, v.Value)
			}
		}
	}
}
