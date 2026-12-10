package widgets

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// errNotOnVersion: the field isn't in the answer of the API version chosen.
var errNotOnVersion = errors.New("not given by this API version")

// HomepageRef is the gethomepage/homepage version the widgets were read from
// (HOMEPAGE_REF in docs/dependencies.md).
const HomepageRef = "v2.9.1"

// up names the Homepage files a widget is ported from.
func up(slug string, files ...string) string {
	if len(files) == 0 {
		files = []string{"widget.js", "component.jsx"}
	}
	return "src/widgets/" + slug + "/" + strings.Join(files, ", ")
}

// Inputs most widgets share.
func keyInput(label, help string) Input {
	return Input{Name: "key", Label: label, Type: "password", Secret: true, Required: true, Help: help}
}

var (
	userInput = Input{Name: "username", Label: "Username", Type: "text"}
	passInput = Input{Name: "password", Label: "Password", Type: "password", Secret: true}
)

func required(in Input) Input { in.Required = true; return in }

// Guide lines every arr app shares.
var arrKeySteps = []string{
	"In the app open Settings → General → Security and copy the API key.",
	"The *arr apps have one key per app and no read-only keys: Rackward only ever sends GET with it.",
}

// mediaGuide is the guide of a media app whose key Rackward may already hold.
func mediaGuide(app string, steps []string, fails ...string) Guide {
	return Guide{
		Needs: app + "'s address and its API key. If the app is on the Media page already, pick *Use the media app* " +
			"and type nothing.",
		Steps:    steps,
		ReadOnly: "Rackward sends only GET requests to " + app + " (httpx refuses anything else before it leaves).",
		Failures: append([]string{"HTTP 401: the key is wrong or was regenerated.",
			"Not a JSON answer: the address points at another app or a login page in front of it."}, fails...),
	}
}

// rosDuration reads RouterOS's uptime ("1w2d03:04:05", "3h4m5s") as seconds.
func rosDuration(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("no uptime")
	}
	var total float64
	num := ""
	units := map[byte]float64{'w': 604800, 'd': 86400, 'h': 3600, 'm': 60, 's': 1}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch >= '0' && ch <= '9' || ch == '.':
			num += string(ch)
		case units[ch] > 0:
			if num == "" {
				return 0, fmt.Errorf("uptime %q not understood", s)
			}
			f, _ := strconv.ParseFloat(num, 64)
			total += f * units[ch]
			num = ""
		case ch == ':':
			rest := s[i-len(num):]
			parts := strings.Split(rest, ":")
			if len(parts) != 3 {
				return 0, fmt.Errorf("uptime %q not understood", s)
			}
			h, e1 := strconv.Atoi(parts[0])
			m, e2 := strconv.Atoi(parts[1])
			sec, e3 := strconv.ParseFloat(parts[2], 64)
			if e1 != nil || e2 != nil || e3 != nil {
				return 0, fmt.Errorf("uptime %q not understood", s)
			}
			return total + float64(h*3600+m*60) + sec, nil
		default:
			return 0, fmt.Errorf("uptime %q not understood", s)
		}
	}
	if num != "" {
		f, _ := strconv.ParseFloat(num, 64)
		total += f
	}
	return total, nil
}

// hms reads "h:m:s" (Synology's up_time) as seconds.
func hms(s string) (float64, error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 3 {
		return 0, fmt.Errorf("uptime %q not understood", s)
	}
	var out float64
	for i, p := range parts {
		f, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return 0, fmt.Errorf("uptime %q not understood", s)
		}
		out += f * []float64{3600, 60, 1}[i]
	}
	return out, nil
}

// capitalise upper-cases the first letter.
func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// upDown is "Up" or "Down".
func upDown(b bool) string {
	if b {
		return "Up"
	}
	return "Down"
}

// urlQuery escapes a query value.
func urlQuery(s string) string { return url.QueryEscape(s) }

// errorText is an app's own error message as an error.
func errorText(s string) error { return errors.New(s) }

func lower(s string) string { return strings.ToLower(s) }

// toString shows a JSON value as text.
func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}
