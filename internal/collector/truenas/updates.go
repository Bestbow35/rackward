package truenas

import (
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// FileUpdate is update.status (M19).
const FileUpdate = "update.status.json"

// UpdateStatus is update.status (TrueNAS 25.04+): the result of the NAS's
// own last update check. Code is "NORMAL" when it could check, else an
// error code with Error set.
type UpdateStatus struct {
	Code   string `json:"code"`
	Error  string `json:"error,omitempty"`
	Status *struct {
		CurrentVersion struct {
			Train string `json:"train"`
		} `json:"current_version"`
		NewVersion *struct {
			Version      string `json:"version"`
			ReleaseNotes string `json:"release_notes"`
		} `json:"new_version"`
	} `json:"status"`
}

// parseUpdate reports the NAS's newer version, if its own check found one.
// A NAS that couldn't check (offline, no train) reports nothing: the last
// report stays.
func parseUpdate(snap *collector.Snapshot, raw collector.Raw, running string) error {
	var st UpdateStatus
	if ok, err := decode(raw, FileUpdate, &st); err != nil || !ok {
		return err
	}
	if st.Code != "NORMAL" || st.Status == nil {
		msg := st.Error
		if msg == "" {
			msg = st.Code
		}
		snap.Warnf("updates: the NAS couldn't check for updates: %s", msg)
		return nil
	}
	u := model.UpdateInfo{DeviceKey: devKey, Source: snap.Collector, Product: "TrueNAS", Current: running}
	if nv := st.Status.NewVersion; nv != nil && nv.Version != "" && nv.Version != running {
		u.Latest = nv.Version
		u.Notes = firstNote(nv.ReleaseNotes)
	}
	snap.Updates = append(snap.Updates, u)
	return nil
}

// firstNote is the release notes' first paragraph that isn't a heading,
// cut to 200 characters.
func firstNote(md string) string {
	for _, p := range strings.Split(md, "\n\n") {
		p = strings.TrimSpace(p)
		if p == "" || strings.HasPrefix(p, "#") {
			continue
		}
		p = strings.Join(strings.Fields(p), " ")
		if r := []rune(p); len(r) > 200 {
			p = string(r[:199]) + "…"
		}
		return p
	}
	return ""
}
