package api

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The integration snippets are copied by people into other systems, which can't
// be run here. These tests keep them honest: they parse, they read fields that
// exist, the page and the docs say the same, and every series the docs name is
// one /metrics writes (and every series it writes is in the docs).

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var fence = regexp.MustCompile("(?s)```yaml\n(.*?)```")

// yamlBlocks are the yaml code blocks of a markdown file.
func yamlBlocks(md string) []string {
	var out []string
	for _, m := range fence.FindAllStringSubmatch(md, -1) {
		out = append(out, m[1])
	}
	return out
}

func blockWith(t *testing.T, md, needle string) string {
	t.Helper()
	for _, b := range yamlBlocks(md) {
		if strings.Contains(b, needle) {
			return b
		}
	}
	t.Fatalf("no yaml block with %q", needle)
	return ""
}

// summaryHas reports whether a path like devices.down is a field of GET /api/summary.
func summaryHas(t *testing.T, path string) bool {
	t.Helper()
	b, _ := json.Marshal(Summary{})
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	for _, part := range strings.Split(path, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return false
		}
		if v, ok = m[part]; !ok {
			return false
		}
	}
	return true
}

func TestHomeAssistantSnippet(t *testing.T) {
	docs := readFile(t, "../../docs/integrations.md")
	block := blockWith(t, docs, "rest:")
	var cfg struct {
		Rest []struct {
			Resource string `yaml:"resource"`
			Headers  map[string]string
			Sensor   []map[string]any `yaml:"sensor"`
			Binary   []map[string]any `yaml:"binary_sensor"`
		} `yaml:"rest"`
	}
	if err := yaml.Unmarshal([]byte(block), &cfg); err != nil {
		t.Fatalf("the Home Assistant block isn't YAML: %v", err)
	}
	if len(cfg.Rest) != 1 || !strings.HasSuffix(cfg.Rest[0].Resource, "/api/summary") || len(cfg.Rest[0].Sensor) != 3 || len(cfg.Rest[0].Binary) != 2 {
		t.Fatalf("rest = %+v", cfg.Rest)
	}
	ids := map[any]bool{}
	for _, s := range slices.Concat(cfg.Rest[0].Sensor, cfg.Rest[0].Binary) {
		if s["name"] == nil || s["value_template"] == nil || s["unique_id"] == nil || ids[s["unique_id"]] {
			t.Errorf("a sensor needs a name, a template and its own unique_id: %v", s)
		}
		ids[s["unique_id"]] = true
	}
	// Every field the templates read is in the summary.
	paths := regexp.MustCompile(`value_json\.([a-z_]+(?:\.[a-z_]+)*)`).FindAllStringSubmatch(block, -1)
	if len(paths) < 7 {
		t.Fatalf("found only %d fields in the templates", len(paths))
	}
	for _, p := range paths {
		if !summaryHas(t, p[1]) {
			t.Errorf("the Home Assistant snippet reads value_json.%s, which the summary doesn't have", p[1])
		}
	}

	// The Settings page offers the same configuration (its address filled in).
	tsx := readFile(t, "../../web/src/ApiTokens.tsx")
	m := regexp.MustCompile("(?s)function homeAssistantSnippet\\(origin: string\\): string \\{\\s*return `(.*?)`;").FindStringSubmatch(tsx)
	if m == nil {
		t.Fatal("homeAssistantSnippet not found in web/src/ApiTokens.tsx")
	}
	page := strings.ReplaceAll(m[1], "${origin}", "http://rackward:8080")
	if strings.TrimSpace(page) != strings.TrimSpace(block) {
		t.Errorf("the page's Home Assistant snippet and docs/integrations.md differ:\n--- page\n%s\n--- docs\n%s", page, block)
	}
}

func TestPrometheusSnippets(t *testing.T) {
	docs := readFile(t, "../../docs/integrations.md")
	var scrape struct {
		ScrapeConfigs []struct {
			Job  string `yaml:"job_name"`
			Path string `yaml:"metrics_path"`
			Auth struct {
				Type            string `yaml:"type"`
				CredentialsFile string `yaml:"credentials_file"`
			} `yaml:"authorization"`
			Targets []struct {
				Targets []string `yaml:"targets"`
			} `yaml:"static_configs"`
		} `yaml:"scrape_configs"`
	}
	if err := yaml.Unmarshal([]byte(blockWith(t, docs, "scrape_configs")), &scrape); err != nil {
		t.Fatal(err)
	}
	if len(scrape.ScrapeConfigs) != 1 || scrape.ScrapeConfigs[0].Path != "/metrics" || scrape.ScrapeConfigs[0].Auth.CredentialsFile == "" ||
		len(scrape.ScrapeConfigs[0].Targets) != 1 {
		t.Errorf("scrape job = %+v", scrape.ScrapeConfigs)
	}
	var rules struct {
		Groups []struct {
			Rules []struct{ Alert, Expr string } `yaml:"rules"`
		} `yaml:"groups"`
	}
	if err := yaml.Unmarshal([]byte(blockWith(t, docs, "groups:")), &rules); err != nil || len(rules.Groups) != 1 || len(rules.Groups[0].Rules) < 5 {
		t.Fatalf("alert rules: %v %+v", err, rules)
	}
	for _, r := range rules.Groups[0].Rules {
		if r.Alert == "" || r.Expr == "" {
			t.Errorf("rule %+v", r)
		}
	}
}

// familyNames are the series /metrics can write, read from the source so that
// adding one without documenting it (or documenting one that doesn't exist)
// fails here.
func familyNames(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, m := range regexp.MustCompile(`Gauge\("(rackward_[a-z_]+)"`).FindAllStringSubmatch(readFile(t, "metrics.go"), -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	if len(out) < 20 {
		t.Fatalf("found only %d series in metrics.go", len(out))
	}
	return out
}

func TestDocsNameTheSeriesThatExist(t *testing.T) {
	have := familyNames(t)
	name := regexp.MustCompile(`rackward_[a-z_]+`)
	docs := readFile(t, "../../docs/integrations.md")
	grafana := readFile(t, "../../docs/grafana-rackward.json")
	// Names in the Home Assistant block (rackward_devices_down…) and its secret (rackward_bearer) are Home Assistant's, not series.
	ha := blockWith(t, docs, "rest:")
	prose := strings.ReplaceAll(strings.Replace(docs, ha, "", 1), "rackward_bearer", "")
	for src, text := range map[string]string{"docs/integrations.md": prose, "docs/grafana-rackward.json": grafana} {
		for _, n := range name.FindAllString(text, -1) {
			if !slices.Contains(have, n) {
				t.Errorf("%s names %s, which /metrics doesn't write", src, n)
			}
		}
	}
	for _, n := range have {
		if !strings.Contains(prose, n) {
			t.Errorf("/metrics writes %s and docs/integrations.md doesn't say so", n)
		}
	}
	var dash struct {
		Panels []struct {
			Title   string `json:"title"`
			Targets []struct {
				Expr string `json:"expr"`
			} `json:"targets"`
		} `json:"panels"`
	}
	if err := json.Unmarshal([]byte(grafana), &dash); err != nil || len(dash.Panels) < 10 {
		t.Fatalf("the dashboard: %v, %d panels", err, len(dash.Panels))
	}
	for _, p := range dash.Panels {
		if len(p.Targets) == 0 || p.Targets[0].Expr == "" {
			t.Errorf("panel %q has no query", p.Title)
		}
	}
}

// M31: the token page's MCP setup is the documented one, and the bridge's
// arguments are flags `rackward mcp` has.
func TestMCPSnippets(t *testing.T) {
	docs := readFile(t, "../../docs/integrations.md")
	tsx := readFile(t, "../../web/src/ApiTokens.tsx")
	m := regexp.MustCompile("function mcpClaudeCodeSnippet\\(origin: string, token: string\\): string \\{\\s*return `(.*?)`;").FindStringSubmatch(tsx)
	if m == nil {
		t.Fatal("mcpClaudeCodeSnippet not found")
	}
	cmd := strings.NewReplacer("${origin}", "http://rackward:8080", "${token}", "rwt_…").Replace(m[1])
	if !strings.Contains(docs, cmd) {
		t.Errorf("docs/integrations.md lacks the page's Claude Code command:\n%s", cmd)
	}
	jm := regexp.MustCompile("(?s)```json\n(\\{\\s*\"mcpServers\".*?)```").FindStringSubmatch(docs)
	if jm == nil {
		t.Fatal("no json block with mcpServers in docs/integrations.md")
	}
	block := jm[1]
	var cfg struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(block), &cfg); err != nil {
		t.Fatalf("the bridge block isn't JSON: %v", err)
	}
	args := cfg.MCPServers["rackward"].Args
	if len(args) != 5 || args[0] != "mcp" || args[1] != "-url" || args[3] != "-token-file" {
		t.Errorf("bridge args = %v", args)
	}
	for _, f := range []string{`"url"`, `"token-file"`} {
		if !strings.Contains(readFile(t, "../../cmd/rackward/mcp.go"), "fs.String("+f) {
			t.Errorf("rackward mcp has no flag %s", f)
		}
	}
	for _, k := range []string{`"/usr/local/bin/rackward"`, `"/path/to/rackward-mcp.token"`, `"-token-file"`} {
		if !strings.Contains(tsx, k) {
			t.Errorf("the page's bridge snippet lacks %s", k)
		}
	}
}
