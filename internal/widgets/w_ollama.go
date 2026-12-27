// Widget "ollama" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import (
	"strings"
)

func init() {
	sum := func(doc, key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := listOrNone(d, doc, "models")
			return sumOf(a, key), err
		}
	}
	register(&Def{
		Slug: "ollama", Name: "Ollama", Own: true, Apps: []string{"ollama"}, Upstream: "Rackward",
		Endpoints: []Endpoint{{Name: "tags", Path: "/api/tags"}, {Name: "ps", Path: "/api/ps"}},
		Fields: []Field{
			{Key: "models", Label: "Models", Format: FNumber, Default: true, From: []string{"tags"}, Value: countOf("tags", "models", nil)},
			{Key: "loaded", Label: "Loaded", Format: FNumber, Default: true, From: []string{"ps"}, Value: countOf("ps", "models", nil)},
			{Key: "vram", Label: "GPU memory", Format: FBytes, Default: true, From: []string{"ps"}, Value: sum("ps", "size_vram")},
			{Key: "memory", Label: "Memory", Format: FBytes, From: []string{"ps"}, Value: sum("ps", "size")},
			{Key: "disk", Label: "On disk", Format: FBytes, From: []string{"tags"}, Value: sum("tags", "size")},
			{Key: "running", Label: "Loaded models", Format: FList, From: []string{"ps"}, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := listOrNone(d, "ps", "models")
				var out []Item
				for _, m := range objs(a) {
					size, _ := get(Docs{"m": m}, "m", "details.parameter_size").(string)
					out = append(out, Item{Title: strings.TrimSuffix(str(m, "name"), ":latest"), Sub: size})
				}
				return out, err
			}},
		},
		Guide: Guide{
			Needs:    "Ollama's address (port 11434). It has no login.",
			Steps:    []string{"Ollama listens only on its own machine at first: set OLLAMA_HOST=0.0.0.0 for its service and restart it."},
			ReadOnly: "Rackward sends only GET /api/tags and /api/ps. It never loads, asks or removes a model.",
			Failures: []string{"Connection refused: Ollama still listens on 127.0.0.1 only.", "Loaded is 0: Ollama unloads a model 5 minutes after its last use."},
		},
	})
}
