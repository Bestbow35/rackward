package media

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Bazarr (decision 0095): finds subtitles for what Sonarr and Radarr hold and
// puts them next to the files.

const (
	bazBadgesFile   = "badges.json"
	bazStatusFile   = "system/status.json"
	bazHealthFile   = "system/health.json"
	bazProviderFile = "providers.json"
	bazEpisodesFile = "episodes/wanted.json"
	bazMoviesFile   = "movies/wanted.json"
)

// bazBase: badges first, as the answer to "is it up?". Its status asks Sonarr
// and Radarr for their versions, so it hangs when one of them does.
func bazBase() []endpoint {
	return []endpoint{{bazBadgesFile, "/api/badges"}, {bazEpisodesFile, "/api/episodes/wanted?start=0&length=1"},
		{bazMoviesFile, "/api/movies/wanted?start=0&length=1"}, {bazProviderFile, "/api/providers"},
		{bazHealthFile, "/api/system/health"}, {bazStatusFile, "/api/system/status"}}
}

// --- wire types: what is kept of its answers ---

type bazBadges struct {
	Sonarr string `json:"sonarr_signalr"` // "DOWN" without its live connection, also when Sonarr isn't used
	Radarr string `json:"radarr_signalr"`
}

// bazWanted: only how many; the titles are dropped.
type bazWanted struct {
	Total int `json:"total"`
}

type bazProviders struct {
	Data []struct {
		Name   string `json:"name"`
		Status string `json:"status"` // "Good", or the error that has it wait
		Retry  string `json:"retry"`  // "in 3 hours"
	} `json:"data"`
}

type bazHealth struct {
	Data []struct {
		Object string `json:"object" scrub:"path"`
		Issue  string `json:"issue" scrub:"label"`
	} `json:"data"`
}

type bazStatus struct {
	Data struct {
		Version string `json:"bazarr_version"`
		Sonarr  string `json:"sonarr_version"` // "" when it isn't used, "unknown" when it can't be reached
		Radarr  string `json:"radarr_version"`
	} `json:"data"`
}

func bazWireType(file string) any {
	switch file {
	case bazBadgesFile:
		return &bazBadges{}
	case bazEpisodesFile, bazMoviesFile:
		return &bazWanted{}
	case bazProviderFile:
		return &bazProviders{}
	case bazHealthFile:
		return &bazHealth{}
	case bazStatusFile:
		return &bazStatus{}
	}
	return nil
}

// bazLimits: a provider that waits because of these works again by itself,
// without anybody doing anything. It happens daily with free accounts.
var bazLimits = map[string]string{"TooManyRequests": "too many requests", "DownloadLimitExceeded": "its download limit is reached",
	"APIThrottled": "too many requests", "SearchLimitReached": "its search limit is reached"}

// bazRefusals need the user: the account or its settings.
var bazRefusals = map[string]string{"AuthenticationError": "it refuses the login", "ConfigurationError": "its settings aren't right",
	"ForbiddenError": "it refuses access", "PaymentRequired": "it wants a paid account", "IPAddressBlocked": "it blocks your address"}

func (s *Snapshot) parseBazarr(st *AppState, f map[string][]byte) error {
	for _, x := range []struct{ file, label string }{{bazMoviesFile, "movies missing subtitles"}, {bazEpisodesFile, "episodes missing subtitles"}} {
		if err := decode(f, x.file, &bazWanted{}, func(v *bazWanted) {
			st.Stats = append(st.Stats, Stat{Label: x.label, Value: strconv.Itoa(v.Total)})
		}); err != nil {
			return err
		}
	}
	issue := func(level, format string, args ...any) {
		st.Issues = append(st.Issues, Issue{Level: level, Source: "Bazarr", Message: fmt.Sprintf(format, args...)})
	}
	if err := decode(f, bazProviderFile, &bazProviders{}, func(v *bazProviders) {
		working := 0
		for _, p := range v.Data {
			if p.Status == "Good" || p.Status == "" {
				working++
				continue
			}
			level, why := "warning", p.Status
			if w, ok := bazLimits[p.Status]; ok {
				level, why = "info", w
			} else if w, ok := bazRefusals[p.Status]; ok {
				why = w
			}
			again := ""
			if p.Retry != "" && p.Retry != "-" {
				again = ". It tries again " + p.Retry
			}
			issue(level, "The subtitle provider %s waits: %s%s.", p.Name, why, again)
		}
		st.Stats = append(st.Stats, Stat{Label: "providers", Value: strconv.Itoa(len(v.Data))})
		if n := len(v.Data) - working; n > 0 {
			st.Stats = append(st.Stats, Stat{Label: "providers waiting", Value: strconv.Itoa(n)})
		}
		switch {
		case len(v.Data) == 0:
			issue("warning", "No subtitle provider is turned on, so it can't find any: add one in Bazarr under Settings → Providers.")
		case working == 0:
			issue("warning", "None of its subtitle providers works right now, so it finds nothing.")
		}
	}); err != nil {
		return err
	}
	if err := decode(f, bazHealthFile, &bazHealth{}, func(v *bazHealth) {
		for _, x := range v.Data {
			level := "warning"
			if strings.HasPrefix(x.Object, "Host name checking") { // advice, out of the box
				level = "info"
			}
			if msg := strings.TrimSpace(x.Issue); msg != "" {
				issue(level, "%s: %s", x.Object, msg)
			}
		}
	}); err != nil {
		return err
	}
	var live bazBadges
	if err := decode(f, bazBadgesFile, &live, func(*bazBadges) {}); err != nil {
		return err
	}
	return decode(f, bazStatusFile, &bazStatus{}, func(v *bazStatus) {
		st.Version = strings.TrimPrefix(v.Data.Version, "v")
		if v.Data.Version != "" && v.Data.Sonarr == "" && v.Data.Radarr == "" {
			issue("warning", "It isn't connected to Sonarr or Radarr, so it knows no movies or episodes: turn them on in Bazarr under Settings → Library (before 1.6: Settings → Sonarr and Settings → Radarr).")
			// Its counts are 0 because it knows nothing, not because nothing is missing.
			st.Stats = slices.DeleteFunc(st.Stats, func(x Stat) bool { return strings.HasSuffix(x.Label, "missing subtitles") })
		}
		for _, x := range []struct{ name, version, live string }{{"Sonarr", v.Data.Sonarr, live.Sonarr}, {"Radarr", v.Data.Radarr, live.Radarr}} {
			switch {
			case x.version == "": // not used
			case x.version == "unknown":
				issue("warning", "It can't reach %s: check its address and key in Bazarr under Settings → Library (before 1.6: Settings → %s).", x.name, x.name)
			case x.live == "DOWN":
				issue("info", "It has no live connection to %s, so it notices new files only when it next syncs.", x.name)
			}
		}
	})
}
