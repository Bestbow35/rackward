package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Bestbow35/rackward/internal/assets"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/store"
)

// Assets and their lifecycle (M24, decision 0039), and the short link a
// label's QR code holds.

// AssetsData is the slice of the store the Assets page needs.
type AssetsData interface {
	Assets(ctx context.Context) ([]store.Asset, error)
	AssetByID(ctx context.Context, id int64) (store.Asset, error)
	AddAsset(ctx context.Context, in store.AssetInput, by string, now time.Time) (int64, error)
	UpdateAsset(ctx context.Context, id int64, in store.AssetInput, by string, now time.Time) error
	DeleteAsset(ctx context.Context, id int64) error
	AcceptEOL(ctx context.Context, id int64, acc *store.EOLAccepted) error
	Setting(ctx context.Context, key string) (string, bool, error)
	SetSetting(ctx context.Context, key, value string) error
}

// AssetsSetup links the Assets page to the warranty watch.
type AssetsSetup struct {
	// Changed is called after an asset or the warning window was saved (the
	// watch looks at warranties again).
	Changed func()
}

// AssetsReport is GET /api/assets.
type AssetsReport struct {
	assets.View
	Currency string `json:"currency"`
	Today    string `json:"today"`
}

func (s *server) assetsData(w http.ResponseWriter) (AssetsData, bool) {
	a, ok := s.data.(AssetsData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store has no assets")
	}
	return a, ok
}

// rackPlaces says where each device is mounted or placed: "<rack> · U<n>", "<room> · <where>".
func (s *server) rackPlaces(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	rd, ok := s.data.(RackData)
	if !ok {
		return out, nil
	}
	racks, rooms, err := racksAndRooms(ctx, rd)
	if err != nil {
		return nil, err
	}
	placedGear(racks, rooms, func(it store.RackItem, where string) {
		if it.DeviceID != "" {
			out[it.DeviceID] = where
		}
	})
	return out, nil
}

func (s *server) assetDevices(ctx context.Context, st *diff.State) ([]assets.Device, error) {
	places, err := s.rackPlaces(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]assets.Device, 0, len(st.Devices))
	for i := range st.Devices {
		d := &st.Devices[i]
		model := s.modelName(ctx, d)
		if model == "" {
			model = d.Model
		}
		out = append(out, assets.Device{ID: d.ID, Name: displayName(d), Kind: d.Kind, Vendor: d.Vendor, Model: model,
			Serial: d.Serial, Present: d.Present, Guest: d.IsGuest(), Location: places[d.ID]})
	}
	return out, nil
}

func (s *server) currency(ctx context.Context, ad AssetsData) (string, error) {
	cur := s.powerSet.Currency
	if v, ok, err := ad.Setting(ctx, settingCurrency); err != nil {
		return "", err
	} else if ok {
		cur = v
	}
	return cur, nil
}

// GET /api/assets
func (s *server) assetList(w http.ResponseWriter, r *http.Request) {
	ad, ok := s.assetsData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	rep, err := s.buildAssets(ctx, ad, time.Now())
	if err != nil {
		s.log.Error("api: assets", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the assets")
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *server) buildAssets(ctx context.Context, ad AssetsData, now time.Time) (*AssetsReport, error) {
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	devs, err := s.assetDevices(ctx, st)
	if err != nil {
		return nil, err
	}
	list, err := ad.Assets(ctx)
	if err != nil {
		return nil, err
	}
	window := assets.DefaultWarrantyDays
	if v, ok, err := ad.Setting(ctx, assets.SettingWindow); err != nil {
		return nil, err
	} else if ok {
		window = assets.Window(v)
	}
	cur, err := s.currency(ctx, ad)
	if err != nil {
		return nil, err
	}
	today := now.Local()
	return &AssetsReport{View: assets.Build(assets.Input{Assets: list, Devices: devs, Today: today, WarrantyDays: window}),
		Currency: cur, Today: today.Format(time.DateOnly)}, nil
}

func (s *server) assetsChanged() {
	if s.assetsSet.Changed != nil {
		s.assetsSet.Changed()
	}
}

// POST /api/assets
func (s *server) addAsset(w http.ResponseWriter, r *http.Request) {
	ad, ok := s.assetsData(w)
	if !ok {
		return
	}
	var in store.AssetInput
	if !decodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	id, err := ad.AddAsset(ctx, in, requestUser(r), time.Now())
	if err != nil {
		s.manualError(w, "save the asset", err)
		return
	}
	s.assetsChanged()
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func assetID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "no such asset")
		return 0, false
	}
	return id, true
}

// PUT /api/assets/{id}
func (s *server) putAsset(w http.ResponseWriter, r *http.Request) {
	ad, ok := s.assetsData(w)
	if !ok {
		return
	}
	id, ok := assetID(w, r)
	if !ok {
		return
	}
	var in store.AssetInput
	if !decodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := ad.UpdateAsset(ctx, id, in, requestUser(r), time.Now()); err != nil {
		s.manualError(w, "save the asset", err)
		return
	}
	s.assetsChanged()
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/assets/{id}/eol-accepted {accepted, note, review}: this asset is used past its end of life on purpose, or isn't after all
// (decision 0163). Accepting it again changes the comment and the review date.
func (s *server) acceptAssetEOL(w http.ResponseWriter, r *http.Request) {
	ad, ok := s.assetsData(w)
	if !ok {
		return
	}
	id, ok := assetID(w, r)
	if !ok {
		return
	}
	var in struct {
		Accepted bool   `json:"accepted"`
		Note     string `json:"note"`
		Review   string `json:"review"`
	}
	if !decodeStrict(w, r, &in) {
		return
	}
	in.Note, in.Review = strings.TrimSpace(in.Note), strings.TrimSpace(in.Review)
	now := time.Now()
	var acc *store.EOLAccepted
	if in.Accepted {
		if utf8.RuneCountInString(in.Note) > maxAcceptNote {
			writeError(w, http.StatusBadRequest, "the comment is at most "+strconv.Itoa(maxAcceptNote)+" characters")
			return
		}
		if n, ok := assets.DaysUntil(in.Review, now.Local()); in.Review != "" && (!ok || n <= 0) {
			writeError(w, http.StatusBadRequest, "the day to look at it again is a date after today")
			return
		}
		acc = &store.EOLAccepted{Note: in.Note, By: requestUser(r), At: now.UTC(), Review: in.Review}
		if acc.By == "anonymous" {
			acc.By = "" // no login is asked for (auth.user)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := ad.AcceptEOL(ctx, id, acc); err != nil {
		s.manualError(w, "save the choice", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/assets/{id}
func (s *server) deleteAsset(w http.ResponseWriter, r *http.Request) {
	ad, ok := s.assetsData(w)
	if !ok {
		return
	}
	id, ok := assetID(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := ad.DeleteAsset(ctx, id); err != nil {
		s.manualError(w, "remove the asset", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AssetSettings are the Assets page's settings. Currency is the lab's one
// currency, shared with the Power page.
type AssetSettings struct {
	Currency     *string `json:"currency"`
	WarrantyDays *int    `json:"warranty_window_days"`
}

// PUT /api/assets/settings
func (s *server) putAssetSettings(w http.ResponseWriter, r *http.Request) {
	ad, ok := s.assetsData(w)
	if !ok {
		return
	}
	var in AssetSettings
	if !decodeStrict(w, r, &in) {
		return
	}
	if in.WarrantyDays != nil && (*in.WarrantyDays < 1 || *in.WarrantyDays > assets.MaxWarrantyDays) {
		writeError(w, http.StatusBadRequest, "the warning window is 1 to 365 days")
		return
	}
	if in.Currency != nil {
		c := strings.TrimSpace(*in.Currency)
		if len([]rune(c)) > 8 || strings.ContainsAny(c, "\n\r\t") {
			writeError(w, http.StatusBadRequest, "the currency is a short symbol or code (EUR, $, kr)")
			return
		}
		in.Currency = &c
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if in.Currency != nil {
		if err := ad.SetSetting(ctx, settingCurrency, *in.Currency); err != nil {
			s.manualError(w, "save the settings", err)
			return
		}
	}
	if in.WarrantyDays != nil {
		if err := ad.SetSetting(ctx, assets.SettingWindow, strconv.Itoa(*in.WarrantyDays)); err != nil {
			s.manualError(w, "save the settings", err)
			return
		}
	}
	s.assetsChanged()
	w.WriteHeader(http.StatusNoContent)
}

// GET /d/{id...}: the short link printed in a label's QR code. It sends the
// browser to the device page (the UI asks to sign in first when needed);
// ?p=<interface> opens that port. Only an ID goes in: never an open redirect.
func deviceLink(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" || len(id) > 128 || strings.ContainsAny(id, "/\\ \t\r\n") {
		http.NotFound(w, r)
		return
	}
	to := "/#/device/" + url.PathEscape(id)
	if p := r.URL.Query().Get("p"); p != "" && len(p) <= 128 {
		to += "/" + url.PathEscape(p)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, to, http.StatusFound)
}
