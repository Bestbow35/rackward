// Info widgets "openmeteo", "openweathermap" and "weatherapi", ported from gethomepage/homepage v2.9.1
// (HOMEPAGE_REF): src/components/widgets/{openmeteo,openweathermap,weather}/*.jsx,
// src/pages/api/widgets/{openmeteo,openweathermap,weather}.js and src/utils/weather/*. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's server-side engine (no browser
// location; the key is the widget's own, sealed, and hidden from errors).

package widgets

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// weatherInterval: weather is read at most every 5 minutes (Homepage's cache).
const weatherInterval = 300

// wmo names the WMO weather codes Open-Meteo answers with.
var wmo = map[int]string{
	0: "Clear sky", 1: "Mainly clear", 2: "Partly cloudy", 3: "Overcast", 45: "Fog", 48: "Rime fog",
	51: "Light drizzle", 53: "Drizzle", 55: "Dense drizzle", 56: "Freezing drizzle", 57: "Dense freezing drizzle",
	61: "Light rain", 63: "Rain", 65: "Heavy rain", 66: "Freezing rain", 67: "Heavy freezing rain",
	71: "Light snow", 73: "Snow", 75: "Heavy snow", 77: "Snow grains", 80: "Light showers", 81: "Showers",
	82: "Violent showers", 85: "Snow showers", 86: "Heavy snow showers", 95: "Thunderstorm",
	96: "Thunderstorm with hail", 99: "Thunderstorm with heavy hail",
}

// coords reads the widget's latitude and longitude.
func coords(c *Conf) (lat, lon string, err error) {
	la, err1 := strconv.ParseFloat(strings.TrimSpace(c.In("latitude")), 64)
	lo, err2 := strconv.ParseFloat(strings.TrimSpace(c.In("longitude")), 64)
	if err1 != nil || err2 != nil || la < -90 || la > 90 || lo < -180 || lo > 180 {
		return "", "", errorText("set the latitude (-90 to 90) and longitude (-180 to 180)")
	}
	return strconv.FormatFloat(la, 'f', 4, 64), strconv.FormatFloat(lo, 'f', 4, 64), nil
}

var weatherInputs = []Input{
	required(Input{Name: "latitude", Label: "Latitude", Type: "text", Help: "Decimal degrees (52.52)."}),
	required(Input{Name: "longitude", Label: "Longitude", Type: "text", Help: "Decimal degrees (13.40)."}),
	{Name: "units", Label: "Units", Type: "select", Options: []string{"metric", "imperial"}, Default: "metric"},
	{Name: "label", Label: "Place name", Type: "text", Help: "Shown with the values (optional)."},
}

// degrees shows a temperature in the widget's units (°C as a number, °F as text).
func degrees(v float64, c *Conf, imperialAlready bool) any {
	if c.In("units") == "imperial" {
		if !imperialAlready {
			v = v*9/5 + 32
		}
		return Labeled{Format: FText, Value: fmt.Sprintf("%.0f °F", v)}
	}
	return v
}

// speed shows a wind speed given in km/h (or mph when imperialAlready).
func speed(v float64, c *Conf, imperialAlready bool) string {
	if c.In("units") == "imperial" {
		if !imperialAlready {
			v /= 1.609344
		}
		return fmt.Sprintf("%.0f mph", v)
	}
	return fmt.Sprintf("%.0f km/h", v)
}

// placeField is the place's name, when one is set.
var placeField = Field{Key: "place", Label: "Place", Format: FText, Default: true, From: []string{"weather"}, Optional: true,
	Value: func(_ Docs, c *Conf) (any, error) {
		if strings.TrimSpace(c.In("label")) == "" {
			return nil, errAbsent
		}
		return strings.TrimSpace(c.In("label")), nil
	}}

func weatherGuide(service, key string) Guide {
	g := Guide{
		Needs: "Widgets that call internet services switched on (Settings → Home), and the place's latitude and longitude.",
		Steps: []string{"Find the place's coordinates (decimal degrees) on any map.",
			"The page's own location isn't used: the server reads the weather, so it needs coordinates."},
		ReadOnly: service + " is only read: Rackward sends one GET for the current weather, at most every 5 minutes.",
		Failures: []string{"\"Widgets that call internet services are off\": turn them on in Settings → Home.",
			"Set the latitude and longitude: both are decimal numbers."},
	}
	if key != "" {
		g.Needs += " And " + key + "."
		g.Failures = append(g.Failures, "HTTP 401: the key is wrong or not active yet (new keys can take a while).")
	}
	return g
}

func init() {
	w := []string{"weather"}
	register(&Def{
		Slug: "openmeteo", Name: "Weather (Open-Meteo)", Info: true, InfoOnly: true, NoURL: true,
		Upstream: "src/components/widgets/openmeteo/openmeteo.jsx, src/pages/api/widgets/openmeteo.js",
		Internet: true, Calls: []string{"api.open-meteo.com"}, MinInterval: weatherInterval,
		Inputs: append(append([]Input{}, weatherInputs...),
			Input{Name: "timezone", Label: "Time zone", Type: "text", Default: "auto", Help: "auto, or a name like Europe/Berlin (sunrise and sunset)."}),
		Adapter: AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
			lat, lon, err := coords(conf)
			if err != nil {
				return nil, err
			}
			q := url.Values{"latitude": {lat}, "longitude": {lon}, "daily": {"sunrise,sunset"}, "current_weather": {"true"},
				"timezone": {defaultStr(strings.TrimSpace(conf.In("timezone")), "auto")}, "forecast_days": {"1"}}
			v, err := c.GetJSON(ctx, "https://api.open-meteo.com/v1/forecast?"+q.Encode(), nil)
			if err != nil {
				return nil, err
			}
			return Docs{"weather": v}, nil
		}),
		Fields: []Field{
			placeField,
			{Key: "temp", Label: "Temperature", Format: FTemp, Default: true, From: w, Value: func(d Docs, c *Conf) (any, error) {
				t, err := getNum(d, "weather", "current_weather.temperature")
				if err != nil {
					return nil, err
				}
				return degrees(t, c, false), nil
			}},
			{Key: "condition", Label: "Weather", Format: FText, Default: true, From: w, Value: func(d Docs, _ *Conf) (any, error) {
				code, err := getNum(d, "weather", "current_weather.weathercode")
				if err != nil {
					return nil, err
				}
				if s, ok := wmo[int(code)]; ok {
					return s, nil
				}
				return fmt.Sprintf("Code %d", int(code)), nil
			}},
			{Key: "wind", Label: "Wind", Format: FText, From: w, Value: func(d Docs, c *Conf) (any, error) {
				v, err := getNum(d, "weather", "current_weather.windspeed")
				if err != nil {
					return nil, err
				}
				return speed(v, c, false), nil
			}},
			{Key: "sunrise", Label: "Sunrise", Format: FText, From: w, Value: func(d Docs, _ *Conf) (any, error) {
				return clockOf(get(d, "weather", "daily.sunrise.0"))
			}},
			{Key: "sunset", Label: "Sunset", Format: FText, From: w, Value: func(d Docs, _ *Conf) (any, error) {
				return clockOf(get(d, "weather", "daily.sunset.0"))
			}},
		},
		Guide: weatherGuide("Open-Meteo", ""),
	})

	keyed := func(slug, name, host, keyHelp, upstream string, read func(lat, lon string, c *Conf) string, fields []Field) {
		register(&Def{
			Slug: slug, Name: name, Info: true, InfoOnly: true, NoURL: true, Upstream: upstream,
			Internet: true, Calls: []string{host}, MinInterval: weatherInterval,
			Inputs: append([]Input{keyInput("API key", keyHelp)}, weatherInputs...),
			Adapter: AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
				lat, lon, err := coords(conf)
				if err != nil {
					return nil, err
				}
				key := conf.In("key")
				v, err := c.GetJSON(ctx, read(lat, lon, conf), nil)
				if err != nil {
					return nil, redact(err, key, url.QueryEscape(key)) // the key is in the address
				}
				return Docs{"weather": v}, nil
			}),
			Fields: append([]Field{placeField}, fields...),
			Guide:  weatherGuide(name, "an API key ("+keyHelp+")"),
		})
	}
	keyed("openweathermap", "Weather (OpenWeatherMap)", "api.openweathermap.org", "openweathermap.org → My API keys",
		"src/components/widgets/openweathermap/weather.jsx, src/pages/api/widgets/openweathermap.js",
		func(lat, lon string, c *Conf) string {
			units := "metric"
			if c.In("units") == "imperial" {
				units = "imperial"
			}
			return "https://api.openweathermap.org/data/2.5/weather?" + url.Values{"lat": {lat}, "lon": {lon},
				"appid": {c.In("key")}, "units": {units}}.Encode()
		},
		[]Field{
			{Key: "temp", Label: "Temperature", Format: FTemp, Default: true, From: w, Value: func(d Docs, c *Conf) (any, error) {
				t, err := getNum(d, "weather", "main.temp")
				if err != nil {
					return nil, err
				}
				return degrees(t, c, true), nil
			}},
			{Key: "condition", Label: "Weather", Format: FText, Default: true, From: w, Value: func(d Docs, _ *Conf) (any, error) {
				s := toString(get(d, "weather", "weather.0.description"))
				if s == "" {
					return nil, errorText("no description")
				}
				return strings.ToUpper(s[:1]) + s[1:], nil
			}},
			{Key: "humidity", Label: "Humidity", Format: FPercent, From: w, Path: "main.humidity"},
			{Key: "wind", Label: "Wind", Format: FText, From: w, Value: func(d Docs, c *Conf) (any, error) {
				v, err := getNum(d, "weather", "wind.speed")
				if err != nil {
					return nil, err
				}
				if c.In("units") == "imperial" {
					return speed(v, c, true), nil
				}
				return speed(v*3.6, c, false), nil // m/s
			}},
		})
	keyed("weatherapi", "Weather (WeatherAPI.com)", "api.weatherapi.com", "weatherapi.com → My account",
		"src/components/widgets/weather/weather.jsx, src/pages/api/widgets/weather.js",
		func(lat, lon string, c *Conf) string {
			return "https://api.weatherapi.com/v1/current.json?" + url.Values{"q": {lat + "," + lon}, "key": {c.In("key")}}.Encode()
		},
		[]Field{
			{Key: "temp", Label: "Temperature", Format: FTemp, Default: true, From: w, Value: func(d Docs, c *Conf) (any, error) {
				t, err := getNum(d, "weather", "current.temp_c")
				if err != nil {
					return nil, err
				}
				return degrees(t, c, false), nil
			}},
			{Key: "condition", Label: "Weather", Format: FText, Default: true, From: w, Path: "current.condition.text"},
			{Key: "humidity", Label: "Humidity", Format: FPercent, From: w, Path: "current.humidity"},
			{Key: "wind", Label: "Wind", Format: FText, From: w, Value: func(d Docs, c *Conf) (any, error) {
				v, err := getNum(d, "weather", "current.wind_kph")
				if err != nil {
					return nil, err
				}
				return speed(v, c, false), nil
			}},
		})
}

// clockOf shows the time of day of a local ISO time ("2026-12-09T07:58" → "07:58").
func clockOf(v any) (any, error) {
	s := toString(v)
	if t, err := time.Parse("2006-01-02T15:04", s); err == nil {
		return t.Format("15:04"), nil
	}
	return nil, errorText("no time")
}
