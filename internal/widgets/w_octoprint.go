// Widget "octoprint", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/octoprint/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	printer, job := []string{"printer"}, []string{"job"}
	register(&Def{
		Slug: "octoprint", Name: "OctoPrint", Apps: []string{"octoprint"}, Upstream: up("octoprint"),
		Auth:      Auth{Kind: AuthHeader, Name: "X-Api-Key"},
		Inputs:    []Input{keyInput("Application key", "Settings → Application Keys: a key for a user with only the Status permission.")},
		Endpoints: []Endpoint{{Name: "printer", Path: "/api/printer"}, {Name: "job", Path: "/api/job"}},
		Fields: []Field{
			{Key: "printer_state", Label: "State", Format: FText, Default: true, From: job, Value: func(d Docs, _ *Conf) (any, error) {
				return get(d, "job", "state"), nil
			}},
			{Key: "temp_tool", Label: "Tool", Format: FTemp, Default: true, From: printer, Path: "temperature.tool0.actual"},
			{Key: "temp_bed", Label: "Bed", Format: FTemp, Default: true, From: printer, Path: "temperature.bed.actual"},
			{Key: "job_completion", Label: "Done", Format: FPercent, Default: true, From: job, Value: func(d Docs, _ *Conf) (any, error) {
				return get(d, "job", "progress.completion"), nil
			}},
		},
		Guide: Guide{
			Needs: "OctoPrint's address and an application key.",
			Steps: []string{"Settings → Access Control: add a user (rackward) with only the Status permission.",
				"Sign in as it, Settings → Application Keys → Generate, and copy the key."},
			ReadOnly: "A user with only Status can't print or move anything; Rackward sends only GET /api/printer and /api/job.",
			Failures: []string{"HTTP 409 on the printer: OctoPrint isn't connected to the printer, so the temperatures are missing.",
				"HTTP 403: the key is wrong or its user lacks Status."},
		},
	})
}
