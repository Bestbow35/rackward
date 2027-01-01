package actions

import (
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// An action's credential goes only to the server with the remembered
// certificate, also with insecure beside it (decision 0204).
func TestActionsKeepToTheRememberedCertificate(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // the refused handshake
	srv.StartTLS()
	t.Cleanup(srv.Close)
	own := httpx.Fingerprint(srv.Certificate().Raw)
	for pin, want := range map[string]int32{own: 1, httpx.Fingerprint([]byte("another certificate")): 0} {
		asked.Store(0)
		c, err := newClient(clientOptions{target: config.ActionTarget{URL: srv.URL, Insecure: true, CertSHA256: pin}})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.hc.Transport.(allowList).next.RoundTrip(httptest.NewRequest(http.MethodGet, srv.URL, nil))
		if err == nil {
			_ = resp.Body.Close()
		}
		if (err == nil) != (want == 1) || asked.Load() != want {
			t.Errorf("%s: %v, %d requests", pin[:5], err, asked.Load())
		}
	}
}
