package api

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// WiFiGroupDTO is an access point's Wi-Fi group on the map (decision 0059):
// its Wi-Fi devices are set out in this grid, sorted by name. DX/DY place the
// grid's top-left corner relative to the access point; Out are the devices
// taken out of it by hand.
type WiFiGroupDTO struct {
	APID  string   `json:"ap_id"`
	By    string   `json:"by"` // rows | columns
	Count int      `json:"count"`
	GapX  int      `json:"gap_x"`
	GapY  int      `json:"gap_y"`
	DX    float64  `json:"dx"`
	DY    float64  `json:"dy"`
	Out   []string `json:"out"`
}

func wifiGroupDTOs(gs []store.WiFiGroup) []WiFiGroupDTO {
	out := make([]WiFiGroupDTO, 0, len(gs))
	for _, g := range gs {
		o := g.Out
		if o == nil {
			o = []string{}
		}
		out = append(out, WiFiGroupDTO{APID: g.APID, By: g.By, Count: g.Count, GapX: g.GapX, GapY: g.GapY, DX: g.DX, DY: g.DY, Out: o})
	}
	return out
}

// putWiFiGroup is PUT /api/wifi-groups/{id}: create or change the
// Wi-Fi group of access point {id}. Only an access point has one. Its Wi-Fi
// devices' own places go in the same write (the group sets them out from now
// on), except those taken out of it by hand.
func (s *server) putWiFiGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		By    string  `json:"by"`
		Count int     `json:"count"`
		GapX  int     `json:"gap_x"`
		GapY  int     `json:"gap_y"`
		DX    float64 `json:"dx"`
		DY    float64 `json:"dy"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `body must be JSON: {"by", "count", "gap_x", "gap_y", "dx", "dy"}`)
		return
	}
	ix, ctx, cancel, ok := s.load(w, r)
	if !ok {
		return
	}
	defer cancel()
	id := r.PathValue("id")
	if d := ix.devices[id]; d == nil {
		writeError(w, http.StatusNotFound, "no such device")
		return
	} else if d.Kind != model.KindAP {
		writeError(w, http.StatusBadRequest, "only an access point has a Wi-Fi group")
		return
	}
	members, err := s.wifiMembers(ctx, ix, id)
	if err != nil {
		s.log.Error("api: wifi group members", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the Wi-Fi group")
		return
	}
	g := store.WiFiGroup{APID: id, By: body.By, Count: body.Count, GapX: body.GapX, GapY: body.GapY, DX: body.DX, DY: body.DY}
	if err := s.data.SaveWiFiGroup(ctx, g, members); err != nil {
		s.log.Warn("api: save wifi group", "err", err)
		writeError(w, http.StatusBadRequest, "could not save the Wi-Fi group: by must be rows or columns, count 1–99, gaps 0–200")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
}

// wifiMembers are the devices access point ap's Wi-Fi group sets out: those on
// the map only because they're on its Wi-Fi (as the map's Wi-Fi devices), less
// the ones taken out of it by hand.
func (s *server) wifiMembers(ctx context.Context, ix *index, ap string) ([]string, error) {
	groups, err := s.data.WiFiGroups(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, g := range groups {
		if g.APID == ap {
			for _, id := range g.Out {
				out[id] = true
			}
		}
	}
	_, onAir := ix.mapDevices()
	var ids []string
	for _, a := range ix.st.Associations() {
		if a.APID == ap && onAir[a.Client.DeviceID] && !out[a.Client.DeviceID] {
			ids = append(ids, a.Client.DeviceID)
		}
	}
	return ids, nil
}

// deleteWiFiGroup is DELETE /api/wifi-groups/{id}: the access point's
// Wi-Fi devices are placed as before (decision 0054).
func (s *server) deleteWiFiGroup(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := s.data.DeleteWiFiGroup(ctx, r.PathValue("id")); err != nil {
		s.log.Error("api: delete wifi group", "err", err)
		writeError(w, http.StatusInternalServerError, "could not remove the Wi-Fi group")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// putWiFiGroupOut is PUT /api/wifi-groups/{id}/out: take a device out
// of the Wi-Fi group (out: true), or add it back, which forgets its own place.
func (s *server) putWiFiGroupOut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DeviceID string `json:"device_id"`
		Out      bool   `json:"out"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil || body.DeviceID == "" {
		writeError(w, http.StatusBadRequest, `body must be JSON: {"device_id", "out": true|false}`)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := s.data.SetWiFiGroupOut(ctx, r.PathValue("id"), body.DeviceID, body.Out); err != nil {
		s.log.Warn("api: wifi group out", "err", err)
		writeError(w, http.StatusBadRequest, "no such Wi-Fi group or device")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
}
