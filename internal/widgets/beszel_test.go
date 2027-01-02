package widgets

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The hub's users and superusers are two lists of accounts, and its first account is in both. As a user it sees only
// the systems shared with it, so the card signs in as a superuser where it can and as a user where it can't.
func TestBeszelSignsInAsEither(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if list, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/api/collections/"), "/auth-with-password"); ok {
			var in struct{ Identity string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Identity == "first" || (in.Identity == "readonly" && list == "users") {
				_, _ = w.Write([]byte(`{"token":"` + list + `"}`))
				return
			}
			http.Error(w, "{}", http.StatusBadRequest)
			return
		}
		n := map[string]string{"_superusers": "2", "users": "1"}[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		_, _ = w.Write([]byte(`{"totalItems":` + n + `,"items":[]}`))
	}))
	defer srv.Close()
	d, _ := Get("beszel")
	for user, want := range map[string]float64{"first": 2, "readonly": 1, "nobody": -1} {
		c, err := NewClient(d, &Conf{URL: srv.URL, Inputs: map[string]string{"username": user, "password": "x"}}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		values, err := c.Read(context.Background(), []string{"systems"}, nil)
		if want < 0 {
			if err == nil {
				t.Errorf("%s: signed in", user)
			}
			continue
		}
		if err != nil || len(values) != 1 {
			t.Fatalf("%s: %v, %v", user, values, err)
		}
		if got, _ := num(values[0].Value); got != want {
			t.Errorf("%s: %v systems, want %v", user, got, want)
		}
	}
}
