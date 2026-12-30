package scheduler

import (
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// meterEvery is how often a stretch starts that traffic is counted over; the longest
// one is up to twice that.
const meterEvery = time.Hour

// meter turns what ports counted since they started into what went through them since
// earlier scans (decision 0185). The total says nothing about the cable that is in a
// port now: it goes on when the cable is swapped. Kept in memory only.
type meter struct{ starts []meterStart }

type portKey struct{ collector, device, port string }

type meterStart struct {
	at    time.Time
	ports map[portKey]model.Traffic
}

// since replaces each snapshot's totals by what came since every start that has the port.
func (m *meter) since(snaps []*collector.Snapshot, now time.Time) {
	read, total := map[string]bool{}, map[portKey]model.Traffic{}
	for _, sn := range snaps {
		read[sn.Collector] = true
		for _, t := range sn.Traffic {
			total[portKey{sn.Collector, t.DeviceKey, t.Port}] = t
		}
	}
	// A port that is down now, or counts anew, starts over. One whose device didn't
	// answer may have done neither.
	for _, s := range m.starts {
		for k, was := range s.ports {
			if t, ok := total[k]; read[k.collector] && (!ok || t.In < was.In || t.Out < was.Out) {
				delete(s.ports, k)
			}
		}
	}
	if len(total) == 0 {
		return
	}
	for len(m.starts) > 1 && now.Sub(m.starts[1].at) >= meterEvery {
		m.starts = m.starts[1:]
	}
	known := map[portKey]bool{}
	for _, sn := range snaps {
		var out []model.Traffic
		for _, t := range sn.Traffic {
			k := portKey{sn.Collector, t.DeviceKey, t.Port}
			for _, s := range m.starts {
				if was, ok := s.ports[k]; ok {
					known[k] = true
					out = append(out, model.Traffic{DeviceKey: t.DeviceKey, Port: t.Port, In: t.In - was.In, Out: t.Out - was.Out, Since: s.at})
				}
			}
		}
		sn.Traffic = out
	}
	if n := len(m.starts); n == 0 || len(known) < len(total) || now.Sub(m.starts[n-1].at) >= meterEvery {
		m.starts = append(m.starts, meterStart{now, total})
	}
}
