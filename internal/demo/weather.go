package demo

import (
	"encoding/json"
	"net/url"
	"strings"
	"time"
)

// The demo's weather (decision 0101): what Open-Meteo would answer, made up
// here. Nothing is asked of the internet.

// demoPlaces are made-up places.
var demoPlaces = []map[string]any{
	{"name": "Testville", "admin1": "North", "country": "Demoland", "latitude": 10.0, "longitude": 20.0},
	{"name": "Port Example", "admin1": "Coast", "country": "Demoland", "latitude": 11.5, "longitude": 21.25},
}

// weather answers a request for Open-Meteo; false for any other address.
func (l *Lab) weather(u *url.URL) ([]byte, bool) {
	var v any
	switch u.Hostname() {
	case "geocoding-api.open-meteo.com":
		found := []map[string]any{}
		for _, p := range demoPlaces {
			if strings.HasPrefix(strings.ToLower(p["name"].(string)), strings.ToLower(u.Query().Get("name"))) {
				found = append(found, p)
			}
		}
		v = map[string]any{"results": found}
	case "api.open-meteo.com":
		now := l.now()
		day := map[string][]any{}
		for i, d := range []struct {
			code         int
			hi, lo, rain float64
		}{{2, 9.6, 3.1, 10}, {61, 8.2, 4.4, 85}, {3, 7.5, 2.2, 25}, {71, 1.4, -3.8, 60}, {0, 4.9, -4.1, 0}} {
			at := now.AddDate(0, 0, i).Format(time.DateOnly)
			for k, x := range map[string]any{"time": at, "sunrise": at + "T07:58", "sunset": at + "T16:02", "weathercode": d.code,
				"temperature_2m_max": d.hi, "temperature_2m_min": d.lo, "precipitation_probability_max": d.rain} {
				day[k] = append(day[k], x)
			}
		}
		light := 0
		if h := now.Hour(); h >= 8 && h < 16 {
			light = 1
		}
		v = map[string]any{"current_weather": map[string]any{"temperature": 7.4, "windspeed": 12.6, "winddirection": 240,
			"weathercode": 2, "is_day": light}, "daily": day}
	default:
		return nil, false
	}
	b, err := json.Marshal(v)
	return b, err == nil
}

// calendar answers the calendar's reads: made-up releases around today.
func (l *Lab) calendar(u *url.URL) ([]byte, bool) {
	day := func(n int) string { return l.now().AddDate(0, 0, n).Format(time.DateOnly) + "T20:00:00Z" }
	out := []map[string]any{}
	switch {
	case !strings.HasSuffix(u.Path, "/calendar"):
		return nil, false
	case u.Query().Has("includeSeries"): // Sonarr
		for i, n := range []int{-6, -2, 1, 5, 8, 12} {
			out = append(out, map[string]any{"title": "Episode", "seasonNumber": 2, "episodeNumber": i + 3, "airDateUtc": day(n),
				"hasFile": n < 0, "series": map[string]any{"title": []string{"Cobalt County", "Workshop Rules"}[i%2], "titleSlug": "demo"}})
		}
	default: // Radarr
		out = append(out, map[string]any{"title": "The Last Cartographer", "titleSlug": "demo", "hasFile": false, "inCinemas": day(1), "digitalRelease": day(9)})
	}
	b, err := json.Marshal(out)
	return b, err == nil
}
