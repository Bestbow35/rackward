package api

import (
	"context"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/store"
)

// homeLive puts on each card what Rackward already holds about it: live
// figures and what needs looking at (decision 0101). It returns everything
// that needs looking at. All of it is read from the store, with no call; a
// part that can't be read is left out and logged, never a reason to fail Home.
func (s *server) homeLive(ctx context.Context, tiles []home.Tile, cards []HomeTileDTO, st *diff.State) []home.Problem {
	in := home.LiveInput{State: st}
	var err error
	if md, ok := s.data.(MediaData); ok {
		if in.Media, err = md.LoadMedia(ctx); err != nil {
			s.log.Warn("api: start page: media", "err", err)
		}
	}
	if ad, ok := s.data.(AlertData); ok {
		if in.Incidents, err = ad.Incidents(ctx, store.IncidentQuery{Open: true, Problems: true, Limit: 500}); err != nil {
			s.log.Warn("api: start page: alerts", "err", err)
		}
	}
	if s.updatesSet.Store != nil {
		if in.Updates, _, err = assessUpdates(ctx, s.updatesSet, st); err != nil {
			s.log.Warn("api: start page: updates", "err", err)
		}
	}
	for _, b := range buildBackups(st, s.rules, time.Now()).Items {
		in.Backups = append(in.Backups, b.Item)
	}
	in.Fails = s.failedSources(ctx, st)
	l := home.NewLive(tiles, in)
	all, byCard := l.Problems()
	for i := range cards {
		c := &cards[i]
		c.Facts, c.Problems = l.Facts(c.Key, len(c.Widgets) > 0), byCard[c.Key]
	}
	if all == nil {
		all = []home.Problem{}
	}
	return all
}

// failedSources are the enabled sources whose last read failed, but for those of a machine that may be off.
func (s *server) failedSources(ctx context.Context, st *diff.State) []home.SourceFail {
	if s.homeSet.Sources == nil {
		return nil
	}
	refs, err := s.homeSet.Sources(ctx)
	if err != nil {
		return nil // homeInput logged it
	}
	runs, err := s.data.LastRuns(ctx)
	if err != nil {
		s.log.Warn("api: start page: sources", "err", err)
		return nil
	}
	quiet := st.QuietSources() // what they read may be off (decision 0190)
	var out []home.SourceFail
	for _, ref := range refs {
		for _, r := range runs {
			if r.Collector == ref.Name && !r.OK && !quiet[ref.Name] {
				out = append(out, home.SourceFail{Name: ref.Name, Kind: ref.Kind, URL: ref.URL, Error: r.Error, Since: r.Finished})
			}
		}
	}
	return out
}
