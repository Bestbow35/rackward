package floorplan

import (
	"math"
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// The coverage model (decision 0038). An estimate, and always shown as one:
//
//	signal(d) = Ref − 10·n·log10(d / 1 m) − Σ walls crossed
//	Ref       = AP transmit power + antenna gain − free-space loss at 1 m
//
// n (the path-loss exponent) is fitted per floor and band from wireless
// clients placed on the plan: the AP says how well it hears each one, which
// with an assumed client transmit power is a measured path loss at a known
// distance through known walls. With no such client, n is a typical indoor
// value. The web UI draws the field with these numbers and the same formula
// (web/src/coverage.ts); keep the two in step.

// ClientTxDBm is the transmit power assumed for a client (phones and laptops
// send at about 15 dBm).
const ClientTxDBm = 15.0

// Default path-loss exponents: walls drawn carry their own loss, so the rest
// is nearly open space; with no walls drawn the exponent stands in for them.
const (
	DefaultExponent          = 3.0
	DefaultExponentWithWalls = 2.2
	minExponent              = 1.6
	maxExponent              = 6.0
	minSampleDistM           = 1.5 // closer samples say little about the exponent
)

// BandMHz is each band's centre frequency, for the free-space loss.
var BandMHz = map[string]float64{model.Band24: 2437, model.Band5: 5500, model.Band6: 6105}

// WallLossDB is what one wall of a material takes off, per band (typical
// published values for residential construction).
var WallLossDB = map[string]map[string]float64{
	"drywall":  {model.Band24: 3, model.Band5: 4, model.Band6: 5},
	"wood":     {model.Band24: 3, model.Band5: 5, model.Band6: 6},
	"glass":    {model.Band24: 2, model.Band5: 4, model.Band6: 5},
	"brick":    {model.Band24: 8, model.Band5: 12, model.Band6: 14},
	"concrete": {model.Band24: 12, model.Band5: 18, model.Band6: 22},
	"metal":    {model.Band24: 25, model.Band5: 30, model.Band6: 32},
}

// Default radio figures when the source doesn't say.
var (
	defaultTxDBm   = map[string]float64{model.Band24: 20, model.Band5: 23, model.Band6: 23}
	defaultGainDBi = map[string]float64{model.Band24: 3, model.Band5: 4, model.Band6: 5}
)

// Levels are the signal bands the heatmap colours (dBm, at least).
var Levels = []Level{
	{-55, "excellent"}, {-65, "good"}, {-72, "fair"}, {-80, "weak"},
}

// Level is a heatmap colour band.
type Level struct {
	MinDBm float64 `json:"min_dbm"`
	Name   string  `json:"name"`
}

// FSPL1m is the free-space loss at 1 m in a band (dB).
func FSPL1m(band string) float64 {
	return 20*math.Log10(BandMHz[band]) - 27.55
}

// Coverage is one floor's estimate.
type Coverage struct {
	FloorID int64          `json:"floor_id"`
	APs     []APCoverage   `json:"aps"`
	Fits    []Fit          `json:"fits"` // per band any placed AP has
	Clients []PlacedSignal `json:"clients"`
}

// APCoverage is an access point placed on a floor.
type APCoverage struct {
	ItemID   int64           `json:"item_id"`
	DeviceID string          `json:"device_id"`
	Name     string          `json:"name"`
	X        float64         `json:"x"`
	Y        float64         `json:"y"`
	Up       bool            `json:"up"`
	Radios   []RadioCoverage `json:"radios"`
	// Clients are every client the AP has now, weakest first.
	Clients []ClientSignal `json:"clients"`
	ReadAt  string         `json:"read_at,omitempty"`
}

// RadioCoverage is one radio and its reference signal.
type RadioCoverage struct {
	Band     string   `json:"band"`
	Channel  int      `json:"channel,omitempty"`
	WidthMHz int      `json:"width_mhz,omitempty"`
	TxDBm    float64  `json:"tx_dbm"`
	GainDBi  float64  `json:"gain_dbi"`
	Assumed  bool     `json:"assumed,omitempty"` // power or gain not reported: a default
	RefDBm   float64  `json:"ref_dbm"`           // at 1 m
	Clients  int      `json:"clients"`
	UtilPct  *float64 `json:"util_pct,omitempty"`
	ReachM   float64  `json:"reach_m"` // open-space distance to "fair" (−72 dBm)
}

// ClientSignal is a client as its AP hears it.
type ClientSignal struct {
	DeviceID  string `json:"device_id,omitempty"`
	MAC       string `json:"mac"`
	Name      string `json:"name"`
	Band      string `json:"band,omitempty"`
	SignalDBm int    `json:"signal_dbm"`
	Placed    bool   `json:"placed"` // on a floor plan
}

// PlacedSignal is a wireless client placed on the floor, with its AP.
type PlacedSignal struct {
	ItemID    int64   `json:"item_id"`
	DeviceID  string  `json:"device_id"`
	APItemID  int64   `json:"ap_item_id,omitempty"` // 0: its AP isn't on this floor
	APName    string  `json:"ap_name"`
	Band      string  `json:"band"`
	SignalDBm int     `json:"signal_dbm"`
	DistM     float64 `json:"dist_m,omitempty"`
	WallsDB   float64 `json:"walls_db,omitempty"`
	// ExpectedDBm is what the fitted model says the AP should hear there.
	ExpectedDBm *float64 `json:"expected_dbm,omitempty"`
}

// Fit is the path-loss exponent used for one band on one floor.
type Fit struct {
	Band     string  `json:"band"`
	Exponent float64 `json:"exponent"`
	// Basis: "measured" (from this band's placed clients), "other bands"
	// (this floor's clients on other bands), "default" (no placed client).
	Basis   string   `json:"basis"`
	Samples int      `json:"samples"`
	MAEdB   *float64 `json:"mae_db,omitempty"` // mean error of the model on the samples
}

// WallsDB is the loss of every wall the straight line from a to b crosses.
func WallsDB(walls []store.Wall, band string, ax, ay, bx, by float64) float64 {
	sum := 0.0
	for _, w := range walls {
		if crosses(ax, ay, bx, by, w.X1, w.Y1, w.X2, w.Y2) {
			sum += WallLossDB[w.Material][band]
		}
	}
	return sum
}

// crosses reports whether segments p1p2 and p3p4 intersect (touching ends
// count as not crossing, so a client placed on a wall isn't behind it).
func crosses(x1, y1, x2, y2, x3, y3, x4, y4 float64) bool {
	d := (x2-x1)*(y4-y3) - (y2-y1)*(x4-x3)
	if d == 0 {
		return false
	}
	t := ((x3-x1)*(y4-y3) - (y3-y1)*(x4-x3)) / d
	u := ((x3-x1)*(y2-y1) - (y3-y1)*(x2-x1)) / d
	const e = 1e-9
	return t > e && t < 1-e && u > e && u < 1-e
}

// Signal is the model's signal at distance d (m) through walls (dB).
func Signal(ref, n, d, walls float64) float64 {
	return ref - 10*n*math.Log10(math.Max(d, 1)) - walls
}

type sample struct {
	band            string
	dist, walls, pl float64
	gain            float64
	ps              *PlacedSignal
}

// Coverages estimates every floor's coverage.
func Coverages(in Input) []Coverage {
	devices := map[string]*diff.Device{}
	if in.State != nil {
		for i := range in.State.Devices {
			devices[in.State.Devices[i].ID] = &in.State.Devices[i]
		}
	}
	name := func(id, mac string) string {
		if d := devices[id]; d != nil && d.Name != "" {
			return d.Name
		}
		if mac != "" {
			return mac
		}
		return id
	}
	placed := map[string]bool{}
	for _, f := range in.Floors {
		for _, it := range f.Items {
			if it.DeviceID != "" {
				placed[it.DeviceID] = true
			}
		}
	}
	var wifi []diff.WiFiState
	if in.State != nil {
		wifi = in.State.WiFi
	}
	apOf := map[string]*diff.WiFiState{} // AP device → its report (the freshest)
	clientAP := map[string]struct {
		ap *diff.WiFiState
		c  model.WiFiClient
	}{}
	for i := range wifi {
		w := &wifi[i]
		if p := apOf[w.DeviceID]; p == nil || w.ReadAt.After(p.ReadAt) {
			apOf[w.DeviceID] = w
		}
		for _, c := range w.Clients {
			if c.DeviceID != "" && c.SignalDBm != 0 {
				clientAP[c.DeviceID] = struct {
					ap *diff.WiFiState
					c  model.WiFiClient
				}{w, c}
			}
		}
	}

	out := []Coverage{}
	for _, f := range in.Floors {
		cov := Coverage{FloorID: f.ID, APs: []APCoverage{}, Fits: []Fit{}, Clients: []PlacedSignal{}}
		apItem := map[string]*store.FloorItem{}
		for i := range f.Items {
			it := &f.Items[i]
			if it.DeviceID == "" || apOf[it.DeviceID] == nil {
				continue
			}
			w := apOf[it.DeviceID]
			apItem[it.DeviceID] = it
			a := APCoverage{ItemID: it.ID, DeviceID: it.DeviceID, Name: name(it.DeviceID, ""), X: it.X, Y: it.Y,
				Radios: []RadioCoverage{}, Clients: []ClientSignal{}, ReadAt: w.ReadAt.UTC().Format("2006-01-02T15:04:05Z")}
			if d := devices[it.DeviceID]; d != nil {
				a.Up = d.Status == model.StatusUp
			}
			for _, r := range w.Radios {
				if _, ok := BandMHz[r.Band]; !ok {
					continue
				}
				rc := RadioCoverage{Band: r.Band, Channel: r.Channel, WidthMHz: r.WidthMHz, Clients: r.Clients, UtilPct: r.UtilPct}
				rc.TxDBm, rc.GainDBi = defaultTxDBm[r.Band], defaultGainDBi[r.Band]
				if r.TxPowerDBm != nil {
					rc.TxDBm = *r.TxPowerDBm
				} else {
					rc.Assumed = true
				}
				if r.AntennaGainDBi != nil {
					rc.GainDBi = *r.AntennaGainDBi
				} else {
					rc.Assumed = true
				}
				rc.RefDBm = round1(rc.TxDBm + rc.GainDBi - FSPL1m(r.Band))
				a.Radios = append(a.Radios, rc)
			}
			for _, c := range w.Clients {
				if c.SignalDBm == 0 { // not measured: nothing to compare with the plan
					continue
				}
				a.Clients = append(a.Clients, ClientSignal{DeviceID: c.DeviceID, MAC: c.MAC, Name: name(c.DeviceID, c.MAC), Band: c.Band,
					SignalDBm: c.SignalDBm, Placed: c.DeviceID != "" && placed[c.DeviceID]})
			}
			slices.SortStableFunc(a.Clients, func(x, y ClientSignal) int {
				if x.SignalDBm != y.SignalDBm {
					return x.SignalDBm - y.SignalDBm
				}
				return strings.Compare(x.Name, y.Name)
			})
			cov.APs = append(cov.APs, a)
		}

		// Placed wireless clients: measured path loss to their AP.
		var samples []sample
		for i := range f.Items {
			it := &f.Items[i]
			ca, ok := clientAP[it.DeviceID]
			if it.DeviceID == "" || !ok || apItem[it.DeviceID] != nil {
				continue
			}
			ps := PlacedSignal{ItemID: it.ID, DeviceID: it.DeviceID, APName: name(ca.ap.DeviceID, ""), Band: ca.c.Band, SignalDBm: ca.c.SignalDBm}
			if ap := apItem[ca.ap.DeviceID]; ap != nil {
				ps.APItemID = ap.ID
				ps.DistM = round1(math.Hypot(it.X-ap.X, it.Y-ap.Y))
				ps.WallsDB = WallsDB(f.Drawing.Walls, ca.c.Band, ap.X, ap.Y, it.X, it.Y)
			}
			cov.Clients = append(cov.Clients, ps)
		}
		for i := range cov.Clients {
			ps := &cov.Clients[i]
			if ps.APItemID == 0 || BandMHz[ps.Band] == 0 {
				continue
			}
			gain := defaultGainDBi[ps.Band]
			for _, a := range cov.APs {
				if a.ItemID == ps.APItemID {
					for _, r := range a.Radios {
						if r.Band == ps.Band {
							gain = r.GainDBi
						}
					}
				}
			}
			// What the AP hears = client power + AP antenna gain − path loss.
			samples = append(samples, sample{band: ps.Band, dist: ps.DistM, walls: ps.WallsDB,
				pl: ClientTxDBm + gain - float64(ps.SignalDBm), gain: gain, ps: ps})
		}

		bands := map[string]bool{}
		for _, a := range cov.APs {
			for _, r := range a.Radios {
				bands[r.Band] = true
			}
		}
		for _, s := range samples {
			bands[s.band] = true
		}
		def := DefaultExponent
		if len(f.Drawing.Walls) > 0 {
			def = DefaultExponentWithWalls
		}
		pooled := exponents(samples, "")
		for _, b := range []string{model.Band24, model.Band5, model.Band6} {
			if !bands[b] {
				continue
			}
			fit := Fit{Band: b, Exponent: def, Basis: "default"}
			if ns := exponents(samples, b); len(ns) > 0 {
				fit.Exponent, fit.Basis, fit.Samples = median(ns), "measured", len(ns)
			} else if len(pooled) > 0 {
				fit.Exponent, fit.Basis, fit.Samples = median(pooled), "other bands", len(pooled)
			}
			fit.Exponent = round2(math.Min(maxExponent, math.Max(minExponent, fit.Exponent)))
			errSum, nErr := 0.0, 0
			for _, s := range samples {
				if s.band != b {
					continue
				}
				exp := round1(ClientTxDBm + s.gain - FSPL1m(b) - 10*fit.Exponent*math.Log10(math.Max(s.dist, 1)) - s.walls)
				s.ps.ExpectedDBm = &exp
				errSum += math.Abs(exp - float64(s.ps.SignalDBm))
				nErr++
			}
			if nErr > 0 {
				m := round1(errSum / float64(nErr))
				fit.MAEdB = &m
			}
			cov.Fits = append(cov.Fits, fit)
		}
		for i := range cov.APs {
			for j := range cov.APs[i].Radios {
				r := &cov.APs[i].Radios[j]
				n := def
				for _, f := range cov.Fits {
					if f.Band == r.Band {
						n = f.Exponent
					}
				}
				// Open space distance to "fair": Ref − 10 n log10 d = −72.
				r.ReachM = round1(math.Pow(10, (r.RefDBm-Levels[2].MinDBm)/(10*n)))
			}
		}
		out = append(out, cov)
	}
	return out
}

// exponents are the samples' exponents for a band ("" = every band).
func exponents(ss []sample, band string) []float64 {
	var out []float64
	for _, s := range ss {
		if band != "" && s.band != band || s.dist < minSampleDistM {
			continue
		}
		n := (s.pl - FSPL1m(s.band) - s.walls) / (10 * math.Log10(s.dist))
		if !math.IsNaN(n) && !math.IsInf(n, 0) {
			out = append(out, n)
		}
	}
	return out
}

func median(xs []float64) float64 {
	s := slices.Clone(xs)
	slices.Sort(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
