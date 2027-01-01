// View-only users (decision 0145): who a request is from, and what someone who only looks may open.
package api

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/store"
)

// identity is who a request is from. The zero value is nobody.
type identity struct {
	Name   string
	UserID int64  // user_account; 0 = the admin account, or whom a proxy let in
	Role   string // store.RoleAdmin | store.RoleViewer
	App    bool   // signed in with another app (decision 0146)
}

func (id identity) viewer() bool { return id.Role != store.RoleAdmin }

const identityKey ctxKey = iota + 1

// withIdentity puts who it is into a request's context, next to the name
// (sessionKey) the log and the pages read.
func withIdentity(r *http.Request, id identity) *http.Request {
	ctx := context.WithValue(r.Context(), sessionKey, id.Name)
	return r.WithContext(context.WithValue(ctx, identityKey, id))
}

// programKey marks a request made with an API token, or by an AI assistant
// through the MCP server, not by someone at a page.
const programKey ctxKey = identityKey + 1

func forProgram(ctx context.Context) context.Context { return context.WithValue(ctx, programKey, true) }

func byProgram(r *http.Request) bool {
	is, _ := r.Context().Value(programKey).(bool)
	return is
}

func identityOf(r *http.Request) identity {
	id, _ := r.Context().Value(identityKey).(identity)
	return id
}

const onlyLooks = "This account can only look."

// viewerPageReads are the routes a view-only user may GET besides everything
// an API token can read (tokenRoutes): what the pages need to draw. Left out
// on purpose, like for tokens: notes, configs, logs and the recovery plan
// (people write things there, and device configs hold secrets); sources, media
// apps, alert targets, tokens and users; labels, the showcase and share links.
var viewerPageReads = []string{
	"GET /api/stream", // without the "logs" messages (Broker)
	"GET /api/settings",
	"GET /api/about",
	"GET /api/devices/{id}/ports",
	"GET /api/ipam.csv", // what the IP addresses page shows them, contacts included: closed to tokens
	"GET /api/faceplates",
	"GET /api/gear",
	"GET /api/gear/nb/{slug}",
	"GET /api/floors/{id}/image",
	"GET /api/home/backdrop",
	"GET /api/home/background",
	"GET /api/home/icon/{key}",
	"GET /api/home/icons/bundled/{app}",
	"GET /api/home/icons/upload/{key}/{variant}",
	"GET /api/home/widgets/{id}/stream", // a camera on Home
	"GET /api/media/library",
	"GET /api/media/folders",
	"GET /api/media/apps/{name}/icon",
}

// viewerWrites is everything else a view-only user may send.
var viewerWrites = []string{
	"POST /api/account/password", // their own
	"PUT /api/home/watch",        // only says that Home is open
}

// viewerMay is the lock on a view-only user: a route on neither list is
// closed, so a new one stays closed until someone adds it. What the pages
// hide is only for comfort.
func viewerMay(route string) bool {
	_, read := tokenRoutes[route]
	return read || slices.Contains(viewerPageReads, route) || slices.Contains(viewerWrites, route)
}

// proxyRole is the role of someone the reverse proxy let in: an admin, unless
// the config names the groups that are (server.proxy_admin_groups). Then who
// is in none of them, or comes without the header, only looks.
func (a *auth) proxyRole(r *http.Request) string {
	if a.cfg.ProxyGroupsHeader == "" && len(a.cfg.ProxyAdminGroups) == 0 {
		return store.RoleAdmin
	}
	for _, h := range r.Header.Values(a.cfg.ProxyGroupsHeader) {
		// Authelia separates groups by commas, authentik by "|".
		for _, g := range strings.FieldsFunc(h, func(c rune) bool { return c == ',' || c == '|' }) {
			if g = strings.TrimSpace(g); g != "" && slices.Contains(a.cfg.ProxyAdminGroups, g) {
				return store.RoleAdmin
			}
		}
	}
	return store.RoleViewer
}
