// Widget "fritzbox", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/fritzbox/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/url"
	"sort"
	"strings"
)

// fritzReads are the TR-064 (UPnP IGD) reads, by doc: service and action.
var fritzReads = map[string][2]string{
	"status":  {"WANIPConnection", "GetStatusInfo"},
	"link":    {"WANCommonInterfaceConfig", "GetCommonLinkProperties"},
	"addon":   {"WANCommonInterfaceConfig", "GetAddonInfos"},
	"ip":      {"WANIPConnection", "GetExternalIPAddress"},
	"ipv6":    {"WANIPConnection", "X_AVM_DE_GetExternalIPv6Address"},
	"ipv6pfx": {"WANIPConnection", "X_AVM_DE_GetIPv6Prefix"},
}

// fritzPath is the control path of a service.
func fritzPath(service string) string {
	if service == "WANIPConnection" {
		return "/igdupnp/control/WANIPConn1"
	}
	return "/igdupnp/control/WANCommonIFC1"
}

// fritzBody is the SOAP request for one action (fixed: the guard allows exactly these).
func fritzBody(service, action string) string {
	return "<?xml version='1.0' encoding='utf-8'?>" +
		"<s:Envelope s:encodingStyle='http://schemas.xmlsoap.org/soap/encoding/' xmlns:s='http://schemas.xmlsoap.org/soap/envelope/'>" +
		"<s:Body><u:" + action + " xmlns:u='urn:schemas-upnp-org:service:" + service + ":1' /></s:Body></s:Envelope>"
}

// soapValues reads a SOAP answer's leaf elements (NewUptime → "123").
func soapValues(b []byte) (map[string]any, error) {
	dec := xml.NewDecoder(bytes.NewReader(b))
	out := map[string]any{}
	var name string
	var text strings.Builder
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errorText("the FRITZ!Box answer isn't SOAP: " + err.Error())
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name = t.Name.Local
			text.Reset()
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			if name == t.Name.Local && strings.HasPrefix(name, "New") {
				out[name] = strings.TrimSpace(text.String())
			}
			name = ""
		}
	}
	return out, nil
}

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		u, err := url.Parse(conf.URL)
		if err != nil {
			return nil, err
		}
		port := "49000"
		if u.Scheme == "https" {
			port = "49443"
		}
		base := u.Scheme + "://" + net.JoinHostPort(u.Hostname(), port)
		docs := Docs{}
		for _, n := range need {
			r := fritzReads[n]
			b, _, err := c.Do(ctx, "POST", base+fritzPath(r[0]), []byte(fritzBody(r[0], r[1])), map[string]string{
				"Content-Type": "text/xml; charset='utf-8'", "SoapAction": "urn:schemas-upnp-org:service:" + r[0] + ":1#" + r[1],
				"Accept": "text/xml"}, true)
			if err != nil {
				return nil, err
			}
			if docs[n], err = soapValues(b); err != nil {
				return nil, err
			}
		}
		return docs, nil
	})
	var allow []string
	for _, r := range fritzReads {
		allow = append(allow, "POST "+fritzPath(r[0])+" "+fritzBody(r[0], r[1]))
	}
	sort.Strings(allow)
	f := func(key, label string, format Format, doc, path string, def bool) Field {
		return Field{Key: key, Label: label, Format: format, Default: def, From: []string{doc}, Path: path}
	}
	register(&Def{
		Slug: "fritzbox", Name: "FRITZ!Box", Apps: []string{"fritzbox"}, Upstream: up("fritzbox", "widget.js", "proxy.js", "component.jsx"),
		URLHelp:   "The FRITZ!Box's address, like http://10.0.0.1: Rackward reads its UPnP port (49000, or 49443 for https).",
		Adapter:   adapter,
		AllowBody: allow,
		Fields: []Field{
			{Key: "connectionStatus", Label: "Status", Format: FText, Default: true, From: []string{"status"}, Value: func(d Docs, _ *Conf) (any, error) {
				return defaultStr(toString(get(d, "status", "NewConnectionStatus")), "Unconfigured"), nil
			}},
			f("uptime", "Uptime", FDuration, "status", "NewUptime", true),
			{Key: "maxDown", Label: "Max down", Format: FBitRate, Default: true, From: []string{"link"}, Path: "NewLayer1DownstreamMaxBitRate"},
			{Key: "maxUp", Label: "Max up", Format: FBitRate, Default: true, From: []string{"link"}, Path: "NewLayer1UpstreamMaxBitRate"},
			f("down", "Down", FByteRate, "addon", "NewByteReceiveRate", false),
			f("up", "Up", FByteRate, "addon", "NewByteSendRate", false),
			f("received", "Received", FBytes, "addon", "NewX_AVM_DE_TotalBytesReceived64", false),
			f("sent", "Sent", FBytes, "addon", "NewX_AVM_DE_TotalBytesSent64", false),
			f("externalIPAddress", "IPv4", FText, "ip", "NewExternalIPAddress", false),
			f("externalIPv6Address", "IPv6", FText, "ipv6", "NewExternalIPv6Address", false),
			{Key: "externalIPv6Prefix", Label: "IPv6 prefix", Format: FText, From: []string{"ipv6pfx"}, Value: func(d Docs, _ *Conf) (any, error) {
				p, l := toString(get(d, "ipv6pfx", "NewIPv6Prefix")), toString(get(d, "ipv6pfx", "NewPrefixLength"))
				if p == "" || p == "<nil>" {
					return nil, nil
				}
				return p + "/" + l, nil
			}},
		},
		Guide: Guide{
			Needs: "The FRITZ!Box's address, with Home Network → Network → Network Settings → \"Transmit status information over UPnP\" on.",
			Steps: []string{"Turn on status information over UPnP; it needs no password and only shows the WAN status.",
				"Enter the box's own address (http://10.0.0.1 style); Rackward uses port 49000 itself."},
			ReadOnly: "Rackward sends only the fixed TR-064 Get… requests listed in the allow-list (status, link, traffic, addresses); any other SOAP body, like a reconnect, is refused before it leaves.",
			Failures: []string{"Connection refused on 49000: UPnP status information is off.",
				"\"Unconfigured\": the box has no internet connection set up, or it's behind another router."},
		},
	})
}
