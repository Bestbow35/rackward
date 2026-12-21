package api

import (
	"context"
	"net/http"

	"github.com/Bestbow35/rackward/internal/home"
)

// POST /api/setup/gateway: "Find my router" on Get started (decision 0107).
// Only on a click: it reads this host's default gateway's web page (GET, no
// credentials, home.GatewayTimeout in all) and names the source kind that
// reads it. Nothing is saved.
func (s *server) seeGateway(w http.ResponseWriter, r *http.Request) {
	if s.homeSet.Gateway == nil {
		writeError(w, http.StatusServiceUnavailable, "this host's gateway isn't known")
		return
	}
	gw, err := s.homeSet.Gateway()
	if err != nil {
		writeJSON(w, http.StatusOK, home.GatewaySeen{Error: err.Error()})
		return
	}
	if !s.homeSet.Identify || s.homeSet.LinkReader == nil {
		writeJSON(w, http.StatusOK, home.GatewaySeen{Address: gw,
			Error: "reading web pages is turned off (services.identify in the config)"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), home.GatewayTimeout)
	defer cancel()
	seen := home.SeeGateway(ctx, s.homeSet.LinkReader, gw)
	s.log.Info("api: gateway checked", "app", seen.App, "kind", seen.Kind, "sure", seen.Sure)
	writeJSON(w, http.StatusOK, seen)
}
