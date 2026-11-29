package logs

import (
	"strings"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// Resolver puts log entries on inventory devices: by the guest a source
// names (host + VMID), by address, then by host name. A name or address two
// devices share is ambiguous and isn't used.
type Resolver struct {
	byIP    map[string]string
	byName  map[string]string
	guests  map[string]string // host device ID + "/" + guest ID → guest device ID
	names   map[string]string // device ID → display name
	present map[string]bool
}

const ambiguous = "\x00"

// NewResolver indexes a stored state. nil gives a resolver that knows nothing.
func NewResolver(st *diff.State) *Resolver {
	r := &Resolver{byIP: map[string]string{}, byName: map[string]string{}, guests: map[string]string{},
		names: map[string]string{}, present: map[string]bool{}}
	if st == nil {
		return r
	}
	put := func(m map[string]string, k, id string) {
		k = strings.ToLower(strings.TrimSpace(k))
		if k == "" {
			return
		}
		if old, ok := m[k]; ok && old != id {
			m[k] = ambiguous
			return
		}
		m[k] = id
	}
	for i := range st.Devices {
		d := &st.Devices[i]
		r.present[d.ID] = true
		r.names[d.ID] = first(d.Name, d.Hostname, d.ID)
		put(r.byIP, d.MgmtIP, d.ID)
		for _, n := range []string{d.Name, d.Hostname} {
			put(r.byName, n, d.ID)
			if short, _, ok := strings.Cut(n, "."); ok {
				put(r.byName, short, d.ID)
			}
		}
		if d.IsGuest() && d.ParentID != "" && d.GuestID != "" {
			r.guests[d.ParentID+"/"+d.GuestID] = d.ID
		}
	}
	for _, a := range st.Addresses {
		if a.IP != "" && a.DeviceID != "" {
			put(r.byIP, a.IP, a.DeviceID)
		}
	}
	return r
}

func (r *Resolver) get(m map[string]string, k string) string {
	id := m[strings.ToLower(strings.TrimSpace(k))]
	if id == ambiguous {
		return ""
	}
	return id
}

// Device returns the device e is about, or "".
func (r *Resolver) Device(e *model.LogEntry) string {
	if e.DeviceID != "" && r.present[e.DeviceID] {
		return e.DeviceID
	}
	host := r.get(r.byName, e.Host)
	if host == "" {
		if short, _, ok := strings.Cut(e.Host, "."); ok {
			host = r.get(r.byName, short)
		}
	}
	if e.GuestID != "" && host != "" {
		if g := r.guests[host+"/"+e.GuestID]; g != "" {
			return g
		}
	}
	if id := r.get(r.byIP, e.HostIP); id != "" {
		return id
	}
	if host != "" {
		return host
	}
	return r.get(r.byIP, e.Host) // a sender that names itself by IP
}

// Name is a device's display name ("" when unknown).
func (r *Resolver) Name(id string) string { return r.names[id] }
