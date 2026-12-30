package cups

const filePrinters = "printers.json"

// printersFile is what Fetch keeps of the server's answer: only what is read.
// The device-uri itself is not kept.
type printersFile struct {
	ServerIP string        `json:"server_ip" scrub:"ip"`
	Loopback bool          `json:"loopback"` // the address in the config is this machine itself
	Hidden   int           `json:"hidden"`   // queues without a device-uri
	Printers []printerWire `json:"printers"`
}

// printerWire is one queue.
type printerWire struct {
	Queue     string   `json:"queue" scrub:"name"`
	Info      string   `json:"info,omitempty" scrub:"name"`
	Location  string   `json:"location,omitempty" scrub:"name"`
	MakeModel string   `json:"make_model,omitempty"`
	Type      int      `json:"type"`  // printer-type bits
	State     int      `json:"state"` // 3 idle, 4 printing, 5 stopped
	Reasons   []string `json:"reasons,omitempty"`
	USB       bool     `json:"usb"`
	Serial    string   `json:"serial,omitempty" scrub:"serial"`
	Vendor    string   `json:"vendor,omitempty"`
	Model     string   `json:"model,omitempty"`
	Key       string   `json:"key,omitempty" scrub:"serial"`
	Host      string   `json:"host,omitempty" scrub:"host"` // network printers only
	IP        string   `json:"ip,omitempty" scrub:"ip"`
	Supplies  []supply `json:"supplies,omitempty"`
}

// supply is a toner, ink, drum or waste box. A negative level: not known.
type supply struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Level int    `json:"level"`
	Low   int    `json:"low"`
}

// WireType is the type a file is read into, for the fixture scrubber.
func WireType(file string) any {
	if file == filePrinters {
		return new(printersFile)
	}
	return nil
}
