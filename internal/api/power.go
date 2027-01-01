package api

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/power"
	"github.com/Bestbow35/rackward/internal/store"
)

// PowerData is what the Power page needs from the store (M21, decision 0036).
type PowerData interface {
	PowerRollups(ctx context.Context, since time.Time) ([]store.PowerRollup, error)
	PowerFeeds(ctx context.Context) ([]store.PowerFeed, error)
	SetPowerFeeds(ctx context.Context, feed string, targets []store.PowerFeed) error
	Racks(ctx context.Context) ([]store.Rack, error)
	Rooms(ctx context.Context) ([]store.HomeRoom, error)
	Setting(ctx context.Context, key string) (string, bool, error)
	SetSetting(ctx context.Context, key, value string) error
}

// PowerSetup are the config's defaults (power:); the app's settings win.
type PowerSetup struct {
	PricePerKWh float64
	Currency    string
	// Sources counts the configured sources that can read power (UPS, PDU,
	// plug, BMC), for the page's "add one first" note.
	Sources func(ctx context.Context) int
}

// Settings keys.
const (
	settingPrice    = "power.price_per_kwh"
	settingCurrency = "power.currency"
	settingRated    = "power.rated" // JSON: reading key → W
)

// PowerChoice is something that can be put on a feed.
type PowerChoice struct {
	DeviceID   string `json:"device_id,omitempty"`
	RackItemID int64  `json:"rack_item_id,omitempty"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Rack       string `json:"rack,omitempty"` // or the room it is in
}

// PowerReport is the Power page.
type PowerReport struct {
	power.View
	PricePerKWh float64       `json:"price_per_kwh"`
	Currency    string        `json:"currency"`
	Feeds       []power.Feed  `json:"feeds"`
	Choices     []PowerChoice `json:"choices"`
	Sources     int           `json:"sources"`
}

func (s *server) powerData(w http.ResponseWriter) (PowerData, bool) {
	m, ok := s.data.(PowerData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store has no power data")
	}
	return m, ok
}

type powerSettings struct {
	price    float64
	currency string
	rated    map[string]float64
}

func (s *server) loadPowerSettings(ctx context.Context, pd PowerData) (powerSettings, error) {
	ps := powerSettings{price: s.powerSet.PricePerKWh, currency: s.powerSet.Currency, rated: map[string]float64{}}
	if v, ok, err := pd.Setting(ctx, settingPrice); err != nil {
		return ps, err
	} else if ok {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			ps.price = f
		}
	}
	if v, ok, err := pd.Setting(ctx, settingCurrency); err != nil {
		return ps, err
	} else if ok {
		ps.currency = v
	}
	if v, ok, err := pd.Setting(ctx, settingRated); err != nil {
		return ps, err
	} else if ok {
		_ = json.Unmarshal([]byte(v), &ps.rated)
	}
	return ps, nil
}

// GET /api/power
func (s *server) powerPage(w http.ResponseWriter, r *http.Request) {
	pd, ok := s.powerData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	rep, err := s.buildPower(ctx, pd, time.Now())
	if err != nil {
		s.log.Error("api: power", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the power readings")
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *server) buildPower(ctx context.Context, pd PowerData, now time.Time) (*PowerReport, error) {
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	ps, err := s.loadPowerSettings(ctx, pd)
	if err != nil {
		return nil, err
	}
	rolls, err := pd.PowerRollups(ctx, now.Add(-30*24*time.Hour))
	if err != nil {
		return nil, err
	}
	feeds, err := pd.PowerFeeds(ctx)
	if err != nil {
		return nil, err
	}
	racks, rooms, err := racksAndRooms(ctx, pd)
	if err != nil {
		return nil, err
	}
	in := power.Input{Readings: st.Power, Devices: st.Devices, Addresses: map[string]string{}, Rated: ps.rated,
		Price: ps.price, Now: now}
	for _, a := range st.Addresses {
		if _, taken := in.Addresses[a.IP]; !taken {
			in.Addresses[a.IP] = a.DeviceID
		}
	}
	for _, d := range st.Devices {
		if d.MgmtIP != "" {
			in.Addresses[d.MgmtIP] = d.ID
		}
	}
	for _, f := range feeds {
		in.Feeds = append(in.Feeds, power.Feed(f))
	}
	rep := &PowerReport{PricePerKWh: ps.price, Currency: ps.currency, Feeds: in.Feeds, Choices: []PowerChoice{}}
	if rep.Feeds == nil {
		rep.Feeds = []power.Feed{}
	}
	ix := newIndex(st)
	name := func(id string) string {
		if d := ix.devices[id]; d != nil {
			return cmp.Or(d.Name, d.Hostname, d.MgmtIP)
		}
		return id
	}
	linked := map[string]string{}
	gear := func(place string, items []store.RackItem) {
		for _, it := range items {
			in.Items = append(in.Items, power.Item{ID: it.ID, RackID: it.RackID, Rack: place, Kind: it.Kind,
				DeviceID: it.DeviceID, Label: cmp.Or(it.Label, it.Model, name(it.DeviceID))})
			if it.DeviceID != "" {
				linked[it.DeviceID] = place
			} else if it.Kind != "blank" && it.Kind != "cable" && it.Kind != "shelf" && it.Kind != "patch" {
				rep.Choices = append(rep.Choices, PowerChoice{RackItemID: it.ID, Name: cmp.Or(it.Label, it.Model, it.Kind),
					Kind: it.Kind, Rack: place})
			}
		}
	}
	for _, rk := range racks {
		gear(rk.Name, rk.Items)
	}
	for _, rm := range rooms {
		gear(rm.Name, rm.Items)
	}
	for _, d := range st.Devices {
		if !d.Present || d.ParentID != "" {
			continue
		}
		if d.Observed && linked[d.ID] == "" && d.Kind == model.KindClient {
			continue // a client nobody mounted: pick it on the map first
		}
		rep.Choices = append(rep.Choices, PowerChoice{DeviceID: d.ID, Name: name(d.ID), Kind: string(d.Kind), Rack: linked[d.ID]})
	}
	slices.SortStableFunc(rep.Choices, func(a, b PowerChoice) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	for _, r := range rolls {
		in.Rollups = append(in.Rollups, power.Rollup{Subject: r.Subject, Hour: r.Hour, WSamples: r.WSamples, SumW: r.SumW,
			LSamples: r.LSamples, SumLoad: r.SumLoad})
	}
	rep.View = power.Assess(in)
	if s.powerSet.Sources != nil {
		rep.Sources = s.powerSet.Sources(ctx)
	}
	return rep, nil
}

type powerSettingsBody struct {
	PricePerKWh *float64            `json:"price_per_kwh"`
	Currency    *string             `json:"currency"`
	Rated       map[string]*float64 `json:"rated"` // reading key → W; null clears
}

// PUT /api/power/settings
func (s *server) putPowerSettings(w http.ResponseWriter, r *http.Request) {
	pd, ok := s.powerData(w)
	if !ok {
		return
	}
	var b powerSettingsBody
	if !decodeStrict(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if b.PricePerKWh != nil {
		if p := *b.PricePerKWh; p < 0 || p > 100 || math.IsNaN(p) {
			writeError(w, http.StatusBadRequest, "price per kWh: 0 to 100")
			return
		}
		if err := pd.SetSetting(ctx, settingPrice, strconv.FormatFloat(*b.PricePerKWh, 'f', -1, 64)); err != nil {
			s.manualError(w, "save the price", err)
			return
		}
	}
	if b.Currency != nil {
		c := strings.TrimSpace(*b.Currency)
		if len(c) > 8 {
			writeError(w, http.StatusBadRequest, "currency: at most 8 characters (EUR, $, kr)")
			return
		}
		if err := pd.SetSetting(ctx, settingCurrency, c); err != nil {
			s.manualError(w, "save the currency", err)
			return
		}
	}
	if b.Rated != nil {
		ps, err := s.loadPowerSettings(ctx, pd)
		if err != nil {
			s.manualError(w, "load the settings", err)
			return
		}
		for k, v := range b.Rated {
			if !strings.HasPrefix(k, model.PowerUPS+":") || len(k) > 300 {
				writeError(w, http.StatusBadRequest, "rated power is set per UPS")
				return
			}
			switch {
			case v == nil || *v == 0:
				delete(ps.rated, k)
			case *v < 0 || *v > 100000 || math.IsNaN(*v):
				writeError(w, http.StatusBadRequest, "rated power: 1 to 100000 W")
				return
			default:
				ps.rated[k] = *v
			}
		}
		js, _ := json.Marshal(ps.rated)
		if err := pd.SetSetting(ctx, settingRated, string(js)); err != nil {
			s.manualError(w, "save the rated power", err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

type powerFeedsBody struct {
	Feed    string `json:"feed"`
	Targets []struct {
		DeviceID   string `json:"device_id"`
		RackItemID int64  `json:"rack_item_id"`
		Outlet     string `json:"outlet"`
	} `json:"targets"`
}

// PUT /api/power/feeds: what one UPS, PDU or plug powers (replaces the list).
func (s *server) putPowerFeeds(w http.ResponseWriter, r *http.Request) {
	pd, ok := s.powerData(w)
	if !ok {
		return
	}
	var b powerFeedsBody
	if !decodeStrict(w, r, &b) {
		return
	}
	ts := make([]store.PowerFeed, 0, len(b.Targets))
	for _, t := range b.Targets {
		ts = append(ts, store.PowerFeed{DeviceID: t.DeviceID, RackItemID: t.RackItemID, Outlet: t.Outlet})
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := pd.SetPowerFeeds(ctx, b.Feed, ts); err != nil {
		s.manualError(w, "save what it powers", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
