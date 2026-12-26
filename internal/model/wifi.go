package model

import "strings"

// Wi-Fi (M23, decision 0038): what a controller reports about its access
// points' radios and the clients on them. It feeds the floor plan's coverage
// estimate; nothing is guessed here. One WiFiAP per access point and source.

// Wi-Fi bands (WiFiRadio.Band, WiFiClient.Band).
const (
	Band24 = "2.4"
	Band5  = "5"
	Band6  = "6"
)

// WiFiAP is one access point's radios and associated clients.
type WiFiAP struct {
	DeviceKey string `json:"device_key,omitempty"`
	DeviceID  string `json:"device_id,omitempty"` // set by correlate
	Source    string `json:"source"`

	Radios  []WiFiRadio  `json:"radios"`
	Clients []WiFiClient `json:"clients"`
}

// Key is unique per access point and source.
func (w *WiFiAP) Key() string { return w.Source + "|" + w.DeviceID }

// WiFiRadio is one radio of an access point.
type WiFiRadio struct {
	Band     string `json:"band"`           // 2.4 | 5 | 6
	Name     string `json:"name,omitempty"` // the source's own name ("ng", "na", "6e", "wlan0")
	Channel  int    `json:"channel,omitempty"`
	WidthMHz int    `json:"width_mhz,omitempty"`
	// TxPowerDBm is what the radio transmits now (or its maximum when it
	// doesn't say); AntennaGainDBi the antenna's gain. Nil = not reported.
	TxPowerDBm     *float64 `json:"tx_power_dbm,omitempty"`
	AntennaGainDBi *float64 `json:"antenna_gain_dbi,omitempty"`
	Clients        int      `json:"clients"`
	// UtilPct is the channel's airtime in use (all senders), 0–100.
	UtilPct *float64 `json:"util_pct,omitempty"`
}

// WiFiClient is one client associated with an access point.
type WiFiClient struct {
	// DeviceKey is the client's device in the same snapshot; DeviceID is set
	// by correlate. MAC is kept for clients correlate can't place.
	DeviceKey string `json:"device_key,omitempty"`
	DeviceID  string `json:"device_id,omitempty"`
	MAC       string `json:"mac"`
	Band      string `json:"band,omitempty"`
	Channel   int    `json:"channel,omitempty"`
	// SignalDBm is the client's signal as the AP hears it (dBm, negative), 0
	// when the source doesn't say (decision 0137).
	SignalDBm int  `json:"signal_dbm"`
	NoiseDBm  *int `json:"noise_dbm,omitempty"`
	// TxMbps / RxMbps are the AP's current rates to / from the client.
	TxMbps float64 `json:"tx_mbps,omitempty"`
	RxMbps float64 `json:"rx_mbps,omitempty"`
	// Satisfaction is the controller's own 0–100 score, nil when it has none.
	Satisfaction *int `json:"satisfaction,omitempty"`
}

// BandOf maps a radio or channel description to a band: UniFi's radio names
// ("ng" 2.4 GHz, "na" 5 GHz, "6e" 6 GHz), a frequency in MHz, or a bare band.
// "" when it can't tell.
func BandOf(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "ng", "2g", "2.4", "2.4ghz", "11g", "11b", "bgn":
		return Band24
	case "na", "5g", "5", "5ghz", "11a", "ac", "ax5":
		return Band5
	case "6e", "6g", "6", "6ghz":
		return Band6
	}
	return ""
}

// BandOfChannel guesses a band from a channel number when nothing else says:
// 1–14 are 2.4 GHz, 32–177 are 5 GHz. 6 GHz channels overlap 5 GHz numbers,
// so they are never guessed.
func BandOfChannel(ch int) string {
	switch {
	case ch >= 1 && ch <= 14:
		return Band24
	case ch >= 32 && ch <= 177:
		return Band5
	}
	return ""
}
