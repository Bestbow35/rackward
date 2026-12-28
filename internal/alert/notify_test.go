package alert

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A notice without a link has no text of its own: the title is the text then.
func TestSendWithoutBody(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
	}))
	defer srv.Close()
	url := "generic+" + srv.URL + "/x"
	for body, want := range map[string]string{"": "a restart is needed", "Since noon.": "Since noon."} {
		if err := (Shoutrrr{}).Send(context.Background(), url, "a restart is needed", body); err != nil || !strings.Contains(got, want) {
			t.Errorf("body %q: sent %q, %v", body, got, err)
		}
	}
}
