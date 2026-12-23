package fileflows

import (
	"strings"
	"testing"
)

const page = `<html><head><title>FileFlows</title></head><body>
<button class="frame-pill-option" title="" b-x1><i class="frame-icon fas fa-running" b-x1></i><span class="frame-label" b-x1>0 Runners</span></button>
<button class="frame-pill-option" b-x1><i class="frame-icon far fa-clock" b-x1></i><span class="frame-label" b-x1>12 Upcoming</span></button>
<button class="frame-pill-option" b-x1><i class="frame-icon far fa-check-circle" b-x1></i><span class="frame-label" b-x1>10,406 Finished</span></button>
<button class="frame-pill-option" b-x1><i class="frame-icon far fa-times-circle" b-x1></i><span class="frame-label" b-x1>3 Failed</span></button>
<span>Up to 10 Agents &amp; 100 Runners/Agent</span></body></html>`

func TestParsePage(t *testing.T) {
	want := Counts{Running: 0, Upcoming: 12, Finished: 10406, Failed: 3}
	for name, p := range map[string]string{
		"English":         page,
		"another number":  strings.Replace(page, "10,406 Finished", "10&#xA0;406 fertig", 1),
		"dots":            strings.Replace(page, "10,406 Finished", "10.406 Fertig", 1),
		"a second figure": page + `<i class="frame-icon far fa-clock"></i><span class="frame-label">99 h</span>`,
	} {
		if got := ParsePage([]byte(p)); got == nil || *got != want {
			t.Errorf("%s: %+v", name, got)
		}
	}
	for name, p := range map[string]string{
		"a sign-in page":  `<html><head><title>FileFlows</title></head><body>Login</body></html>`,
		"one is missing":  strings.Replace(page, "fa-running", "fa-walking", 1),
		"another website": strings.Replace(page, "FileFlows", "Other", 1),
	} {
		if got := ParsePage([]byte(p)); got != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
