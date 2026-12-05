package notes

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseLinks(t *testing.T) {
	text := "See [[Power cut]] and [[note:12|the runbook]], then [[device:dev_1|pve-01]] and [[service:7]].\n" +
		"Again [[power  CUT]] (same note), `[[in code]]`, \\[[escaped]] and [[device:]] [[service:x]] [[note:0]] [[ ]].\n" +
		"```\n[[in a fence]]\n```\n" +
		"~~~\n[[in another]]\n~~~\n" +
		"[[Last one|with a label]] [[unclosed\n"
	got := ParseLinks(text)
	var kinds []string
	for _, l := range got {
		kinds = append(kinds, l.Kind+":"+l.Key()+"|"+l.Label)
	}
	want := []string{"title:power cut|", "note:12|the runbook", "device:dev_1|pve-01", "service:7|", "title:last one|with a label"}
	if !reflect.DeepEqual(kinds, want) {
		t.Errorf("links\n got %q\nwant %q", kinds, want)
	}
}

func TestRewriteAndPlainLinks(t *testing.T) {
	text := "A [[Power cut]], [[device:d1|pve-01]], [[service:3]] and `[[code]]`.\n```\n[[fenced]]\n```\n"
	got := PlainLinks(text)
	want := "A Power cut, pve-01, 3 and `[[code]]`.\n```\n[[fenced]]\n```\n"
	if got != want {
		t.Errorf("plain\n got %q\nwant %q", got, want)
	}
	if got := RewriteLinks("no links", func(Link) string { return "X" }); got != "no links" {
		t.Errorf("untouched: %q", got)
	}
	if got := RewriteLinks("[[a]][[b]]", func(l Link) string { return "<" + l.Target + ">" }); got != "<a><b>" {
		t.Errorf("adjacent: %q", got)
	}
}

func TestParseLinksBounded(t *testing.T) {
	text := strings.Repeat("[[n]] [[x"+"y]] ", 1000) // 2 distinct, repeated
	if got := ParseLinks(text); len(got) != 2 {
		t.Errorf("%d links", len(got))
	}
	var many strings.Builder
	for i := 0; i < 2000; i++ {
		many.WriteString("[[note:" + strings.Repeat("1", 1) + string(rune('0'+i%9+1)) + string(rune('0'+i/9%9+1)) + "]] ")
	}
	if got := ParseLinks(many.String()); len(got) > maxLinks {
		t.Errorf("%d links, cap %d", len(got), maxLinks)
	}
}
