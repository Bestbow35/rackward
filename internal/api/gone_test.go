package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// Leaving a page before it has loaded isn't an error in the log.
func TestQuietGone(t *testing.T) {
	canceled := fmt.Errorf("store: read: %w", context.Canceled)
	for _, c := range []struct {
		name  string
		level slog.Level
		err   error
		want  string // the level it is logged with, "" = not
	}{
		{"given up", slog.LevelInfo, canceled, ""},
		{"given up, with debug on", slog.LevelDebug, canceled, "DEBUG"},
		{"too slow", slog.LevelInfo, context.DeadlineExceeded, "ERROR"},
		{"broken", slog.LevelInfo, errors.New("disk I/O error"), "ERROR"},
	} {
		var out bytes.Buffer
		log := quietGone(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: c.level})))
		log.With("x", 1).Error("api: updates", "err", c.err)
		if got := out.String(); (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if quietGone(nil) != nil {
		t.Error("no log stays none")
	}
}
