package widgets

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

// Helpers the M34 widgets (infrastructure, network, monitoring, backups, home
// automation) share.

// apiKeyHeader is Homepage's default credentialed header (X-API-Key).
var apiKeyHeader = Auth{Kind: AuthHeader, Name: "X-API-Key"}

// versionInput is the "API version" select of an app whose paths changed.
func versionInput(def string, opts ...string) Input {
	return Input{Name: "version", Label: "API version", Type: "select", Options: opts, Default: def,
		Help: "The app's API generation (Homepage's version setting)."}
}

// byVersion reads each needed doc with a GET whose path depends on the
// settings (an app whose paths changed between versions): paths[doc](conf).
func byVersion(paths map[string]func(c *Conf) string) Adapter {
	return AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		docs := Docs{}
		for _, n := range need {
			p, ok := paths[n]
			if !ok {
				return nil, fmt.Errorf("no read %q", n)
			}
			v, err := c.GetJSON(ctx, p(conf), nil)
			if err != nil {
				return nil, err
			}
			docs[n] = v
		}
		return docs, nil
	})
}

// refused stands for a doc the key may not read, while it may read others: its fields say so.
type refused struct{ needs string }

// allowed reads each needed doc with read and goes on when the key may not see one of them (403): needs says, by doc, the
// permission that is missing. When none can be read, that is the error.
func allowed(read func(ctx context.Context, c *Client, conf *Conf, doc string) (any, error), needs map[string]string) Adapter {
	return AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		docs, got := Docs{}, false
		var last error
		for _, n := range need {
			v, err := read(ctx, c, conf, n)
			var se *httpx.StatusError
			switch {
			case err == nil:
				docs[n], got = v, true
			case errors.As(err, &se) && se.Code == http.StatusForbidden && needs[n] != "":
				docs[n], last = refused{needs[n]}, err
			default:
				return nil, err
			}
		}
		if !got && last != nil {
			return nil, last
		}
		return docs, nil
	})
}

// fixed is a byVersion path that doesn't change.
func fixed(p string) func(*Conf) string { return func(*Conf) string { return p } }

// count is a field counting a list's objects matching ok (nil = all).
func count(doc, path string, ok func(map[string]any) bool) func(Docs, *Conf) (any, error) {
	return func(d Docs, _ *Conf) (any, error) {
		a, err := list(d, doc, path)
		if err != nil {
			return nil, err
		}
		if ok == nil {
			return float64(len(a)), nil
		}
		return countWhere(a, ok), nil
	}
}

// ofTotal shows "n / total" as text.
func ofTotal(n, total float64) string {
	return fmt.Sprintf("%s / %s", fmtNum(n), fmtNum(total))
}

func fmtNum(f float64) string {
	if f == math.Trunc(f) {
		return fmt.Sprintf("%.0f", f)
	}
	return fmt.Sprintf("%.1f", f)
}

// nowFunc is the clock the M34 fields read (tests fix it).
var nowFunc = time.Now

// rowField is one of a "rows" input's blocks: field i reads row i, and is left
// out when there is no such row.
func rowFields(prefix, label string, n, defaults int, from []string, value func(d Docs, row map[string]string, i int) (any, error),
	input string) []Field {
	var out []Field
	for i := 0; i < n; i++ {
		i := i
		out = append(out, Field{Key: fmt.Sprintf("%s%d", prefix, i+1), Label: fmt.Sprintf("%s %d", label, i+1), Format: FText,
			Default: i < defaults, From: from, Optional: true,
			Value: func(d Docs, c *Conf) (any, error) {
				rows := Rows(c.In(input))
				if i >= len(rows) {
					return nil, errAbsent
				}
				return value(d, rows[i], i)
			}})
	}
	return out
}

// SettingInternet is the UI setting (store ui_setting) behind *Settings →
// Home → Widgets that call internet services*: "1" = on; unset = off.
const SettingInternet = "home_internet_widgets"

// InternetService is a widget that calls a fixed public service, and the
// hosts it calls (Settings → Home lists them; check-config reports them).
type InternetService struct {
	Slug  string   `json:"slug"`
	Name  string   `json:"name"`
	Calls []string `json:"calls"`
	// Source: it can also be added by borrowing a source that already calls
	// the service, with the switch off (cloudflared).
	Source bool `json:"source,omitempty"`
}

// InternetServices lists the internet widgets, by slug.
func InternetServices() []InternetService {
	var out []InternetService
	for _, d := range All() {
		if !d.Internet {
			continue
		}
		s := InternetService{Slug: d.Slug, Name: d.Name, Calls: d.Calls}
		for _, b := range d.Borrow {
			if b.From == "source" {
				s.Source = true
			}
		}
		out = append(out, s)
	}
	return out
}
