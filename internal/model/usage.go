package model

// Usage is what a machine uses right now (decision 0156): processor, memory,
// and since when it runs. Current values only: graphs are other tools' work.
// One per device and source; nil / zero = the source doesn't say.
type Usage struct {
	DeviceKey string `json:"device_key,omitempty"`
	DeviceID  string `json:"device_id,omitempty"` // set by correlate
	Source    string `json:"source"`

	CPUPct *float64 `json:"cpu_pct,omitempty"` // of all cores together, 0–100
	CPUs   int      `json:"cpus,omitempty"`    // cores (threads) it has
	Load1  *float64 `json:"load1,omitempty"`   // Linux's load over the last minute

	MemUsed  *int64   `json:"mem_used,omitempty"`  // bytes, without what the system only caches
	MemTotal int64    `json:"mem_total,omitempty"` // bytes
	MemPct   *float64 `json:"mem_pct,omitempty"`   // when the source gives only a percentage

	// UptimeS is how long it has been running, in seconds.
	UptimeS float64 `json:"uptime_s,omitempty"`

	// Outside: read from the machine it runs on, not from the system itself. A
	// VM's memory then counts what the VM only caches.
	Outside bool `json:"outside,omitempty"`
}

// Key is unique per device and source.
func (u *Usage) Key() string { return u.Source + "|" + u.DeviceID }

// Empty: it says nothing.
func (u *Usage) Empty() bool {
	return u.CPUPct == nil && u.CPUs == 0 && u.Load1 == nil && u.MemUsed == nil && u.MemTotal == 0 && u.MemPct == nil && u.UptimeS <= 0
}

// MemUsedPct is the memory in use, 0–100; nil = not known.
func (u *Usage) MemUsedPct() *float64 {
	if u.MemUsed != nil && u.MemTotal > 0 {
		return F(min(100, float64(*u.MemUsed)/float64(u.MemTotal)*100))
	}
	return u.MemPct
}
