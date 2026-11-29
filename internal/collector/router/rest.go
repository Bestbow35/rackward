package router

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

// endpoint is one GET a REST reader makes; the paths are tried in order (the
// first that answers wins: another release, another DHCP server).
type endpoint struct {
	file     string
	paths    []string
	required bool
	part     string // how it's named when it can't be read
	hint     string // what to do about a 403: the privilege it needs
}

// getAll fetches every endpoint into raw, re-encoded through its wire type.
// A part that can't be read is returned in missing; a required one fails.
func getAll(ctx context.Context, hc *http.Client, base string, eps []endpoint, wire func(string) any) (collector.Raw, []string, error) {
	raw := collector.Raw{}
	var missing []string
	for _, ep := range eps {
		var last error
		for _, p := range ep.paths {
			body, err := httpx.Get(ctx, hc, base+p)
			if err == nil {
				body, err = reencode(body, wire(ep.file))
			}
			if err == nil {
				raw[ep.file] = body
				last = nil
				break
			}
			last = err
			var se *httpx.StatusError
			notHere := errors.As(err, &se) && (se.Code == http.StatusNotFound || se.Code == http.StatusBadRequest)
			if ctx.Err() != nil || !notHere {
				break // not "this release doesn't have it": the others would fail the same way
			}
		}
		if last == nil {
			continue
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if ep.required {
			return nil, nil, fmt.Errorf("%s: %w", ep.part, last)
		}
		msg := last.Error()
		var se *httpx.StatusError
		if errors.As(last, &se) {
			switch se.Code {
			case http.StatusForbidden:
				msg = "not allowed"
				if ep.hint != "" {
					msg += " (give the user " + ep.hint + ")"
				}
			case http.StatusNotFound:
				msg = "not on this router (" + strings.Join(ep.paths, ", ") + " not found)"
			}
		}
		missing = append(missing, ep.part+": "+msg)
	}
	return raw, missing, nil
}
