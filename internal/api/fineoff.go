package api

import (
	"context"
	"net/http"
	"slices"

	"github.com/Bestbow35/rackward/internal/diff"
)

// maxFineOff is how many devices one request may speak of.
const maxFineOff = 500

// PUT /api/guests/fine-off {devices, fine}: these VMs, containers and machines may be off, or may not after all
// (decisions 0141, 0190). While one is, neither it nor what runs in it is a problem.
func (s *server) putFineOff(w http.ResponseWriter, r *http.Request) {
	fd, ok := s.data.(interface {
		SetFineOff(ctx context.Context, devices []string, fine bool) error
	})
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "nothing to save this in")
		return
	}
	var b struct {
		Devices []string `json:"devices"`
		Fine    bool     `json:"fine"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	if len(b.Devices) == 0 || len(b.Devices) > maxFineOff {
		writeError(w, http.StatusBadRequest, "devices: 1 to 500 devices")
		return
	}
	ix, ctx, cancel, ok := s.load(w, r)
	if !ok {
		return
	}
	defer cancel()
	if i := slices.IndexFunc(b.Devices, func(id string) bool { d := ix.devices[id]; return d == nil || !diff.CanBeOff(&d.Device) }); i >= 0 {
		writeError(w, http.StatusNotFound, "no such device, or one the network needs: "+b.Devices[i])
		return
	}
	if err := fd.SetFineOff(ctx, b.Devices, b.Fine); err != nil {
		s.manualError(w, "save the choice", err)
		return
	}
	// An open alert about it closes now, not at the next tick.
	if a, ok := s.alerter.(interface{ ChecksDone() }); ok {
		a.ChecksDone()
	}
	w.WriteHeader(http.StatusNoContent)
}
