package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Ports added by hand (decision 0125): discovery looks there and makes the
// service itself, so there is one way a service comes to be.

// lookingFor is how long after a port was added "looking" is said about it:
// discovery starts within half a minute.
const lookingFor = time.Minute

// AddedPortDTO is a port added by hand where no service was found (yet).
type AddedPortDTO struct {
	Port    int  `json:"port"`
	Looking bool `json:"looking"` // added just now
}

// addedPorts are device's ports added by hand without a service.
func addedPorts(device string, ports []store.ServicePort, svcs []store.Service, now time.Time) []AddedPortDTO {
	var out []AddedPortDTO
	for _, p := range ports {
		if p.DeviceID == device && !slices.ContainsFunc(svcs, func(v store.Service) bool { return v.DeviceID == device && v.Port == p.Port }) {
			out = append(out, AddedPortDTO{Port: p.Port, Looking: now.Sub(p.Added) < lookingFor})
		}
	}
	return out
}

// canAddPort: discovery runs, so a port added by hand is looked at.
func (s *server) canAddPort() bool { return !s.checksOff && !s.discoverOff }

// addServicePort is POST /api/services {"device_id","port"}.
func (s *server) addServicePort(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.serviceData(w)
	if !ok {
		return
	}
	var in struct {
		DeviceID string `json:"device_id"`
		Port     int    `json:"port"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return
	}
	if in.Port < 1 || in.Port > 65535 {
		writeError(w, http.StatusBadRequest, "port must be between 1 and 65535")
		return
	}
	if !s.canAddPort() {
		writeError(w, http.StatusConflict, "looking for services is off in the config (services.checks or services.discover)")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	fail := func(err error) {
		s.log.Error("api: add service port", "err", err)
		writeError(w, http.StatusInternalServerError, "could not add the port")
	}
	st, err := s.data.LoadState(ctx)
	if err != nil {
		fail(err)
		return
	}
	svcs, err := sd.Services(ctx)
	if err != nil {
		fail(err)
		return
	}
	ports, err := sd.ServicePorts(ctx)
	if err != nil {
		fail(err)
		return
	}
	i := slices.IndexFunc(st.Devices, func(d diff.Device) bool { return d.ID == in.DeviceID && d.Present })
	if i < 0 {
		writeError(w, http.StatusNotFound, "no such device")
		return
	}
	if msg := portRefused(st, &st.Devices[i], svcs, ports, in.Port); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if err := sd.AddServicePort(ctx, in.DeviceID, in.Port, time.Now().UTC()); err != nil {
		fail(err)
		return
	}
	s.log.Info("service port added", "device", in.DeviceID, "port", in.Port)
	writeJSON(w, http.StatusCreated, map[string]any{"device_id": in.DeviceID, "port": in.Port})
}

// portRefused says why port can't be added to d ("" = it can).
func portRefused(st *diff.State, d *diff.Device, svcs []store.Service, ports []store.ServicePort, port int) string {
	for _, v := range svcs {
		if v.DeviceID == d.ID && v.Port == port {
			return fmt.Sprintf("port %d of %s is already checked", port, displayName(d))
		}
	}
	targets := checks.Targets(store.WithServicePorts(st, append(slices.Clone(ports), store.ServicePort{DeviceID: d.ID, Port: port})))
	i := slices.IndexFunc(targets, func(t checks.Target) bool { return t.DeviceID == d.ID })
	if i < 0 {
		if d.Status == model.StatusUp || (!d.IsGuest() && d.Status != model.StatusDown) {
			return "Rackward doesn't know an IPv4 address where " + displayName(d) + " could be reached"
		}
		return "" // stopped: looked at once it runs
	}
	// Containers on one host's address: a port there belongs to one of them.
	if host := targets[i].Parent; host != "" {
		for _, t := range targets {
			if t.DeviceID != d.ID && t.Parent == host && slices.ContainsFunc(t.Hints, func(h checks.Hint) bool { return h.Port == port }) {
				return fmt.Sprintf("port %d on this host belongs to %s", port, t.Name)
			}
		}
	}
	return ""
}

// removeServicePort is DELETE /api/services/ports/{device}/{port}.
func (s *server) removeServicePort(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.serviceData(w)
	if !ok {
		return
	}
	port, err := strconv.Atoi(r.PathValue("port"))
	if err != nil {
		writeError(w, http.StatusNotFound, "no such port")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	switch err := sd.RemoveServicePort(ctx, r.PathValue("device"), port); {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such port")
	case err != nil:
		s.log.Error("api: remove service port", "err", err)
		writeError(w, http.StatusInternalServerError, "could not remove the port")
	default:
		s.log.Info("service port removed", "device", r.PathValue("device"), "port", port)
		writeJSON(w, http.StatusOK, map[string]any{"removed": port})
	}
}
