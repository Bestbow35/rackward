package api

import (
	"context"
	"errors"
	"log/slog"
)

// quietGone keeps requests the browser gave up on out of the errors: someone
// left the page before it had loaded, and nothing is wrong. They are logged
// as debug. A read that took too long is another error and stays one.
func quietGone(log *slog.Logger) *slog.Logger {
	if log == nil {
		return nil
	}
	return slog.New(goneHandler{log.Handler()})
}

type goneHandler struct{ slog.Handler }

func (h goneHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelError {
		r.Attrs(func(a slog.Attr) bool {
			if err, ok := a.Value.Any().(error); ok && errors.Is(err, context.Canceled) {
				r.Level = slog.LevelDebug
				return false
			}
			return true
		})
		if !h.Enabled(ctx, r.Level) {
			return nil
		}
	}
	return h.Handler.Handle(ctx, r)
}

func (h goneHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return goneHandler{h.Handler.WithAttrs(as)}
}

func (h goneHandler) WithGroup(name string) slog.Handler {
	return goneHandler{h.Handler.WithGroup(name)}
}
