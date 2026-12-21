package api

// The folders media apps need (decision 0099): which folder each Proxmox container has mounted, and where the apps keep
// things, so the Media page can show the commands that give a new container the folders it lacks. Reads only.

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// GuestMount is one mount point of a container. Source is a folder on the
// Proxmox host (starts with "/") or a volume only this container has.
type GuestMount struct {
	Key      string `json:"key"` // mp0; "" = a raw lxc.mount.entry line
	Source   string `json:"source"`
	Path     string `json:"path"` // inside the container
	ReadOnly bool   `json:"read_only,omitempty"`
}

// MediaGuest is a Proxmox guest an app may run on.
type MediaGuest struct {
	DeviceID string   `json:"device_id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"` // lxc | vm
	ID       string   `json:"id"`
	HostID   string   `json:"host_id,omitempty"`
	Host     string   `json:"host,omitempty"`
	IPs      []string `json:"ips"`
	// Known: its config was read, so Mounts are all it has. Never for a VM:
	// what is mounted inside one isn't seen.
	Known  bool         `json:"known"`
	Mounts []GuestMount `json:"mounts"`
}

// MediaAppFolders is where one app says it keeps things.
type MediaAppFolders struct {
	App       string   `json:"app"`
	Kind      string   `json:"kind"`
	DeviceID  string   `json:"device_id,omitempty"`
	Downloads []string `json:"downloads"`
	Movies    []string `json:"movies"`
	Shows     []string `json:"tv"`
	Music     []string `json:"music"`
	Books     []string `json:"books"`
}

// MediaFoldersDTO is GET /api/media/folders.
type MediaFoldersDTO struct {
	Guests []MediaGuest      `json:"guests"`
	Apps   []MediaAppFolders `json:"apps"`
}

func (s *server) mediaFolders(w http.ResponseWriter, r *http.Request) {
	md, ok := s.data.(MediaData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "no media store")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	ms, err := md.LoadMedia(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the media apps")
		return
	}
	st, err := s.data.LoadState(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the inventory")
		return
	}
	writeJSON(w, http.StatusOK, MediaFoldersDTO{Guests: mediaGuests(st), Apps: mediaAppFolders(ms.Apps)})
}

func mediaAppFolders(apps []store.MediaApp) []MediaAppFolders {
	out := []MediaAppFolders{}
	for _, a := range apps {
		one := MediaAppFolders{App: a.Name, Kind: a.Kind, DeviceID: a.DeviceID, Downloads: []string{}, Movies: []string{}, Shows: []string{}, Music: []string{}, Books: []string{}}
		if f := a.Folders; f != nil {
			one.Downloads, one.Music = nonNil(f.SavePaths), nonNil(f.Music)
			switch a.Kind {
			case "radarr":
				one.Movies = nonNil(f.Roots)
			case "sonarr":
				one.Shows = nonNil(f.Roots)
			case "lidarr":
				one.Music = nonNil(f.Roots)
			case "chaptarr":
				one.Books = nonNil(f.Roots)
			}
			for _, sec := range f.Sections {
				switch sec.Type {
				case "movie":
					one.Movies = append(one.Movies, sec.Roots...)
				case "show":
					one.Shows = append(one.Shows, sec.Roots...)
				case "book":
					one.Books = append(one.Books, sec.Roots...)
				}
			}
		}
		out = append(out, one)
	}
	return out
}

// mediaGuests lists the Proxmox guests with the mounts in their configs.
func mediaGuests(st *diff.State) []MediaGuest {
	out := []MediaGuest{}
	at := map[string]int{}
	names := map[string]string{}
	for _, d := range st.Devices {
		names[d.ID] = d.Name
	}
	for _, d := range st.Devices {
		if !d.Present || d.GuestKind != model.GuestLXC && d.GuestKind != model.GuestVM {
			continue
		}
		at[d.ID] = len(out)
		out = append(out, MediaGuest{DeviceID: d.ID, Name: d.Name, Kind: string(d.GuestKind), ID: d.GuestID,
			HostID: d.ParentID, Host: names[d.ParentID], IPs: []string{}, Mounts: []GuestMount{}})
	}
	for _, a := range st.Addresses {
		if i, ok := at[a.DeviceID]; ok && !slices.Contains(out[i].IPs, a.IP) {
			out[i].IPs = append(out[i].IPs, a.IP)
		}
	}
	for _, c := range st.Configs {
		if i, ok := at[c.DeviceID]; ok && out[i].Kind == string(model.GuestLXC) && c.Name == "Container config" {
			out[i].Known, out[i].Mounts = true, containerMounts(c.Content)
		}
	}
	return out
}

// containerMounts reads the mount points of a container's config:
// "mp0: /mnt/pve/media,mp=/mnt/media,ro=1", and raw lxc.mount.entry lines.
func containerMounts(text string) []GuestMount {
	out := []GuestMount{}
	for line := range strings.Lines(text) {
		key, val, ok := strings.Cut(strings.TrimSpace(line), ": ")
		if !ok {
			continue
		}
		if key == "lxc" {
			out = append(out, rawMounts(val)...)
			continue
		}
		if n, isMP := strings.CutPrefix(key, "mp"); !isMP || n == "" || strings.Trim(n, "0123456789") != "" {
			continue
		}
		m := GuestMount{Key: key}
		for i, part := range strings.Split(val, ",") {
			k, v, named := strings.Cut(part, "=")
			switch {
			case i == 0 && !named:
				m.Source = part
			case k == "volume":
				m.Source = v
			case k == "mp":
				m.Path = v
			case k == "ro":
				m.ReadOnly = v == "1"
			}
		}
		if m.Source != "" && m.Path != "" {
			out = append(out, m)
		}
	}
	return out
}

// rawMounts reads [["lxc.mount.entry","/mnt/media mnt/media none bind,ro 0 0"]], as Proxmox gives raw lines.
func rawMounts(val string) []GuestMount {
	var lines [][]string
	if json.Unmarshal([]byte(val), &lines) != nil {
		return nil
	}
	var out []GuestMount
	for _, l := range lines {
		if len(l) != 2 || l[0] != "lxc.mount.entry" {
			continue
		}
		f := strings.Fields(l[1])
		if len(f) < 4 || !strings.HasPrefix(f[0], "/") {
			continue
		}
		opts := strings.Split(f[3], ",")
		if slices.Contains(opts, "bind") || slices.Contains(opts, "rbind") {
			out = append(out, GuestMount{Source: f[0], Path: "/" + strings.TrimPrefix(f[1], "/"), ReadOnly: slices.Contains(opts, "ro")})
		}
	}
	return out
}
