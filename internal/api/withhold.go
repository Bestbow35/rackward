package api

import (
	"context"
	"strings"

	"github.com/Bestbow35/rackward/internal/notes"
	"github.com/Bestbow35/rackward/internal/store"
)

// What an MCP tool reads goes to the assistant's AI provider, so a note that
// looks like it holds a password or key is withheld (decision 0071). It happens
// here, before a snippet, a list or the recovery document is made from the
// note: a tool can't forget it.

type assistantKeyType struct{}

// forAssistant marks a request made by an MCP tool.
func forAssistant(ctx context.Context) context.Context {
	return context.WithValue(ctx, assistantKeyType{}, true)
}

func byAssistant(ctx context.Context) bool {
	is, _ := ctx.Value(assistantKeyType{}).(bool)
	return is
}

const withheldTitle = "(title withheld)"

// withhold takes out what looks like a secret: the whole text if either the
// text or the title does, and the title only if it does itself. It says
// whether it took out anything.
func withhold(n store.Note) (store.Note, bool) {
	title := notes.LooksSecret(n.Title)
	if !title && !notes.LooksSecret(n.Body) {
		return n, false
	}
	n.Body = ""
	if title {
		n.Title = withheldTitle
	}
	return n, true
}

// findable says whether a search may name a withheld note: only by what is
// still shown of it. Otherwise a password could be guessed piece by piece from
// which searches find the note.
func findable(n store.Note, q string) bool {
	title := strings.ToLower(n.Title)
	if n.Title == withheldTitle {
		title = ""
	}
	for _, w := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(title, w) {
			return false
		}
	}
	return true
}
