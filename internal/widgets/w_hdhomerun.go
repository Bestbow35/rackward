// Widget "hdhomerun", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/hdhomerun/widget.js and component.jsx. Homepage is licensed
// under the GNU GPL v3.0; this is a changed version: rewritten in Go for
// Rackward's server-side engine.

package widgets

import (
	"errors"
	"fmt"
	"strconv"
)

func init() {
	tuner := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			a, err := list(d, "status", "")
			if err != nil {
				return nil, err
			}
			i, _ := strconv.Atoi(c.In("tuner"))
			if i < 0 || i >= len(a) {
				return nil, errors.New("no tuner " + c.In("tuner"))
			}
			m, _ := a[i].(map[string]any)
			return m[key], nil
		}
	}
	register(&Def{
		Slug: "hdhomerun", Name: "HDHomeRun", Apps: []string{"hdhomerun"}, Upstream: up("hdhomerun"),
		Inputs: []Input{{Name: "tuner", Label: "Tuner", Type: "number", Default: "0", Help: "Which tuner the tuner fields show (0 = the first)."}},
		Endpoints: []Endpoint{
			{Name: "lineup", Path: "/lineup.json"},
			{Name: "status", Path: "/status.json"},
		},
		Fields: []Field{
			{Key: "channels", Label: "Channels", Format: FNumber, Default: true, From: []string{"lineup"}, Value: lenOf("lineup", "")},
			{Key: "hd", Label: "HD", Format: FNumber, Default: true, From: []string{"lineup"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "lineup", "")
					if err != nil {
						return nil, err
					}
					return countWhere(a, func(m map[string]any) bool { f, _ := num(m["HD"]); return f == 1 }), nil
				}},
			{Key: "tunerCount", Label: "Tuners", Format: FText, From: []string{"status"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "status", "")
					if err != nil {
						return nil, err
					}
					busy := countWhere(a, func(m map[string]any) bool { return m["VctNumber"] != nil })
					return fmt.Sprintf("%.0f / %d", busy, len(a)), nil
				}},
			{Key: "channelNumber", Label: "Channel", Format: FText, From: []string{"status"}, Value: tuner("VctNumber")},
			{Key: "channelNetwork", Label: "Network", Format: FText, From: []string{"status"}, Value: tuner("VctName")},
			{Key: "signalStrength", Label: "Strength", Format: FPercent, From: []string{"status"}, Value: tuner("SignalStrengthPercent")},
			{Key: "signalQuality", Label: "Quality", Format: FPercent, From: []string{"status"}, Value: tuner("SignalQualityPercent")},
			{Key: "symbolQuality", Label: "Symbol quality", Format: FPercent, From: []string{"status"}, Value: tuner("SymbolQualityPercent")},
			{Key: "clientIP", Label: "Client", Format: FText, From: []string{"status"}, Value: tuner("TargetIP")},
			{Key: "networkRate", Label: "Bitrate", Format: FBitRate, From: []string{"status"}, Value: tuner("NetworkRate")},
		},
		Guide: Guide{
			Needs:    "The HDHomeRun's address. It needs no key.",
			Steps:    []string{"Nothing to set up: an HDHomeRun answers its lineup and tuner status on the local network."},
			ReadOnly: "Rackward sends only GET requests to the HDHomeRun (httpx refuses anything else before it leaves).",
			Failures: []string{"No tuner N: the device has fewer tuners; tuners count from 0.",
				"Not a JSON answer: the address isn't the HDHomeRun's."},
		},
	})
}
