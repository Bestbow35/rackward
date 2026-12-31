package main

import (
	"context"
	"errors"
	"log/slog"
	"strconv"

	"github.com/Bestbow35/rackward/internal/api"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/demo"
	"github.com/Bestbow35/rackward/internal/media"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/sources"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// widgetLender lends a source's or media app's settings to a widget read
// (decision 0065: borrowed, never copied).
type widgetLender struct {
	srcs  *sources.Catalog
	media *media.Catalog
}

func (l widgetLender) Lend(ctx context.Context, from, name string) (widgets.Lent, error) {
	switch {
	case from == "source" && l.srcs != nil:
		kind, f, err := l.srcs.Lend(ctx, name)
		if err != nil {
			return widgets.Lent{}, err
		}
		insecure, _ := strconv.ParseBool(f["insecure"])
		return widgets.Lent{Name: name, Kind: kind, URL: f["url"], Insecure: insecure, CertSHA256: f["cert_sha256"], Fields: f}, nil
	case from == "media" && l.media != nil:
		kind, u, insecure, key, err := l.media.Lend(ctx, name)
		if err != nil {
			return widgets.Lent{}, err
		}
		f := map[string]string{"api_key": key}
		if kind == config.MediaNavidrome {
			user, secret := media.NavidromeLogin(key)
			f = map[string]string{"username": user, "password": secret}
		}
		return widgets.Lent{Name: name, Kind: kind, URL: u, Insecure: insecure, Fields: f}, nil
	}
	return widgets.Lent{}, errors.New("nothing to borrow from " + from)
}

// lendables lists what widgets could borrow (no secrets).
func (l widgetLender) lendables(ctx context.Context) ([]widgets.Lendable, error) {
	var out []widgets.Lendable
	var errs []error
	if l.srcs != nil {
		list, err := l.srcs.List(ctx)
		errs = append(errs, err)
		for _, s := range list {
			if s.Enabled {
				u, _ := s.Fields["url"].(string)
				out = append(out, widgets.Lendable{From: "source", Name: s.Name, Kind: s.Kind, URL: u})
			}
		}
	}
	if l.media != nil {
		list, err := l.media.List(ctx)
		errs = append(errs, err)
		for _, a := range list {
			if a.Enabled {
				out = append(out, widgets.Lendable{From: "media", Name: a.Name, Kind: a.Kind, URL: a.URL})
			}
		}
	}
	return out, errors.Join(errs...)
}

// newWidgets builds Home's widgets (M32): the manager, its read loop, and in
// the demo the in-process answers.
func newWidgets(st *store.Store, box *secret.Box, srcs *sources.Catalog, catalog *media.Catalog, lab *demo.Lab,
	publish func([]widgets.Rendered), log *slog.Logger) api.WidgetSetup {
	lender := widgetLender{srcs: srcs, media: catalog}
	m := &widgets.Manager{Store: st, Box: box, Lender: lender, State: st, Log: log,
		Internet: func(ctx context.Context) bool {
			v, err := st.UISetting(ctx, widgets.SettingInternet)
			return err == nil && v == "1"
		}}
	if lab != nil {
		m.Lender, m.TransportFor = nil, lab.WidgetTransport
	} else {
		m.Lendables = lender.lendables // the calendar reads every *arr media app (M35)
	}
	loop := &widgets.Loop{Store: st, Reader: m, Log: log, Publish: publish}
	loop.Config = func(w store.HomeWidget) widgets.Config {
		c, err := m.Config(context.Background(), w.ID)
		if err != nil {
			return widgets.Config{ID: w.ID, Tile: w.TileKey, Slug: w.Slug}
		}
		return c
	}
	m.Changed = loop.Trigger
	setup := api.WidgetSetup{Manager: m, Loop: loop}
	if lab == nil {
		setup.Lendables = lender.lendables
	}
	return setup
}
