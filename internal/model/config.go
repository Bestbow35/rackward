package model

// ConfigFile is one device's configuration as its source reports it (M20,
// decision 0035): a SwitchOS backup, a RouterOS configuration, a UniFi
// device's or site's settings, an OPNsense config.xml, OpenWrt's UCI files,
// a Proxmox guest's config. Read with the source's existing read-only
// access; Content is text, rendered the same way every time (stable order),
// with every secret already masked by the collector (configs.Mask). The
// store keeps each distinct version.
type ConfigFile struct {
	DeviceKey string `json:"device_key,omitempty"`
	DeviceID  string `json:"device_id,omitempty"` // set by correlate
	Source    string `json:"source"`
	// Name says what it is: "SwitchOS backup", "UniFi site settings".
	Name string `json:"name"`
	// Format is how Content is laid out, for the diff's section names:
	// "ini" ([section] headers), "routeros" (/menu headers), "uci" (config
	// sections), "kv" (key: value lines), "xml", "json".
	Format string `json:"format"`
	// Ext is the download's file extension: ".txt", ".conf", ".xml", ".json".
	Ext     string `json:"ext"`
	Content string `json:"content"`
	// Masked counts the secrets replaced in Content.
	Masked int `json:"masked,omitempty"`
}

// Key identifies a config across cycles.
func (c *ConfigFile) Key() string {
	who := c.DeviceID
	if who == "" {
		who = c.DeviceKey
	}
	return c.Source + "|" + who + "|" + c.Name
}
