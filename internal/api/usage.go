package api

import (
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
)

// UsageDTO is what a machine uses now (decision 0156). What no source says is
// left out.
type UsageDTO struct {
	CPUPct   *float64   `json:"cpu_pct,omitempty"` // of all its cores, 0–100
	CPUs     int        `json:"cpus,omitempty"`
	Load1    *float64   `json:"load1,omitempty"`
	MemUsed  *int64     `json:"mem_used,omitempty"` // bytes
	MemTotal int64      `json:"mem_total,omitempty"`
	MemPct   *float64   `json:"mem_pct,omitempty"`
	Started  *time.Time `json:"started,omitempty"`
	// Outside: the memory is what the machine it runs on sees.
	Outside bool      `json:"outside,omitempty"`
	ReadAt  time.Time `json:"read_at"`
}

func usageDTO(u *diff.UsageState) *UsageDTO {
	return &UsageDTO{CPUPct: u.CPUPct, CPUs: u.CPUs, Load1: u.Load1, MemUsed: u.MemUsed, MemTotal: u.MemTotal,
		MemPct: u.MemUsedPct(), Started: u.Started, Outside: u.Outside, ReadAt: u.ReadAt}
}
