package cups

import "testing"

func TestParseURI(t *testing.T) {
	usb := conn{USB: true, Serial: "X0X000000", Vendor: "Brother", Model: "HL-0000 series", Key: "usb/X0X000000"}
	service := func(key string) conn { return conn{USB: true, Key: key} }
	network := conn{Net: true, Host: "10.0.0.9"}
	for uri, want := range map[string]conn{
		"usb://Brother/HL-0000%20series?serial=X0X000000":       usb,
		"wrap:/usb://Brother/HL-0000%20series?serial=X0X000000": usb,
		// A serial that says nothing: the vendor and model tell printers apart.
		"usb://Brother/HL?serial=?":     {USB: true, Vendor: "Brother", Model: "HL", Key: "usb://Brother/HL?serial=?"},
		"usb://Canon/MF?serial=?":       {USB: true, Vendor: "Canon", Model: "MF", Key: "usb://Canon/MF?serial=?"},
		"usb://Canon/MF?serial=0":       {USB: true, Vendor: "Canon", Model: "MF", Key: "usb://Canon/MF?serial=0"},
		"usb://Canon/MF?serial=000000":  {USB: true, Vendor: "Canon", Model: "MF", Key: "usb://Canon/MF?serial=000000"},
		"usb://Canon/MF?serial=none":    {USB: true, Vendor: "Canon", Model: "MF", Key: "usb://Canon/MF?serial=none"},
		"usb://Canon/MF?serial=X0X0000": {USB: true, Vendor: "Canon", Model: "MF", Serial: "X0X0000", Key: "usb/X0X0000"},
		"beh:/1/0/60/usb://Brother/HL-0000%20series": {USB: true, Vendor: "Brother", Model: "HL-0000 series",
			Key: "usb://Brother/HL-0000%20series"},

		"ipp://Example%20(USB)._ipp._tcp.local/":          service("ipp://Example%20(USB)._ipp._tcp.local/"),
		"dnssd://Example%20(USB)._ipp._tcp.local/?uuid=x": service("dnssd://Example%20(USB)._ipp._tcp.local/"),
		"ipp://localhost:60000/ipp/print":                 service("ipp://localhost:60000/ipp/print"),
		"ipps://127.0.0.1:60000/x":                        service("ipps://127.0.0.1:60000/x"),
		"ipp://[::1]:60000/x":                             service("ipp://[::1]:60000/x"),
		// The key never keeps a user name or password.
		"ipp://user:pw@localhost:60000/x": service("ipp://localhost:60000/x"),

		"socket://10.0.0.9:9100":            network,
		"beh:/1/3/5/socket://10.0.0.9:9100": network,
		"ipp://user:pw@10.0.0.9/x":          network,
		"lpd://10.0.0.9/q":                  network,
		"http://10.0.0.9/?u=usb://a/b":      network,

		"cups-pdf:/":                      {},
		"file:///dev/null":                {},
		"myusb://a/b":                     {},
		"dnssd://Office._ipp._tcp.local/": {},
		"":                                {},
		"%zz":                             {},
		"ipp://user:pw/x@10.0.0.9":        {},
		// A password with a "/" or "?" in it: what looks like the host is the
		// user name.
		"ipp://admin:1234/x@10.0.0.9":  {},
		"socket://admin:12?x@10.0.0.9": {},
	} {
		if got := parseURI(uri); got != want {
			t.Errorf("parseURI(%q) = %+v, want %+v", uri, got, want)
		}
	}
}
