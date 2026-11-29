package api

import (
	"context"
	"net/http"
	"time"

	"github.com/Bestbow35/rackward/internal/ipam"
)

// GET /api/ipam: subnets, addresses, free ranges, conflicts and the VLAN
// matrix (M16, decision 0031).
func (s *server) ipam(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	st, err := s.data.LoadState(ctx)
	if err != nil {
		s.log.Error("api: ipam", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the inventory")
		return
	}
	writeJSON(w, http.StatusOK, ipam.Build(st, time.Now()))
}
