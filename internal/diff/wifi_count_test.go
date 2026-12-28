package diff

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

// An access point on another one's Wi-Fi isn't one of the clients (decision 0152).
func TestCountWiFi(t *testing.T) {
	ap := func(id, source string, on ...string) WiFiState {
		w := WiFiState{WiFiAP: model.WiFiAP{DeviceID: id, Source: source}}
		for _, c := range on {
			w.Clients = append(w.Clients, model.WiFiClient{DeviceID: c})
		}
		return w
	}
	st := &State{WiFi: []WiFiState{ap("ap1", "a", "phone", "ap2", ""), ap("ap2", "a", "tv"), ap("ap3", "b", "laptop"), ap("", "b")}}
	if c, n := st.CountWiFi(func(*WiFiState) bool { return true }); c != 4 || n != 4 {
		t.Errorf("all: %d clients on %d", c, n)
	}
	if c, n := st.CountWiFi(func(w *WiFiState) bool { return w.DeviceID == "ap1" }); c != 2 || n != 1 {
		t.Errorf("one: %d clients on %d", c, n)
	}
}
