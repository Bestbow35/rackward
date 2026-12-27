package widgets

import (
	"errors"
	"net/http"
	"time"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

// Helpers of the widgets for apps Homepage has none for (decision 0155).

// listOrNone is list, with none for an empty list some apps send as null or
// leave out of an object. An empty path is the doc itself. An answer of
// another shape is still an error.
func listOrNone(d Docs, doc, path string) ([]any, error) {
	v := d[doc]
	if path != "" {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, errorText(doc + ": the answer isn't an object")
		}
		v, _ = Lookup(m, path)
	}
	switch a := v.(type) {
	case nil:
		return nil, nil
	case []any:
		return a, nil
	}
	return nil, errorText(doc + ": the answer isn't a list")
}

// countOf counts a list's objects (those ok says yes to; nil = all).
func countOf(doc, path string, ok func(map[string]any) bool) func(Docs, *Conf) (any, error) {
	return func(d Docs, _ *Conf) (any, error) {
		a, err := listOrNone(d, doc, path)
		if err != nil {
			return nil, err
		}
		if ok == nil {
			return float64(len(a)), nil
		}
		return countWhere(a, ok), nil
	}
}

// ofAll is "3 / 5": how many of a list's objects ok says yes to.
func ofAll(doc, path string, ok func(map[string]any) bool) func(Docs, *Conf) (any, error) {
	return func(d Docs, _ *Conf) (any, error) {
		a, err := listOrNone(d, doc, path)
		if err != nil {
			return nil, err
		}
		return ofTotal(countWhere(a, ok), float64(len(a))), nil
	}
}

// whenOf reads a time as apps send it (zero when it isn't one).
func whenOf(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

// within says whether a time lies in the last d.
func within(s string, d time.Duration) bool {
	t := whenOf(s)
	return !t.IsZero() && nowFunc().Sub(t) < d
}

// loginRefused says in words that a login was refused.
func loginRefused(err error) error {
	var se *httpx.StatusError
	if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden || se.Code == http.StatusBadRequest) {
		return errors.New("the login was refused: check the name and the password or secret")
	}
	return err
}
