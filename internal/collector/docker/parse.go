package docker

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/netip"
	"path"
	"sort"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// reencode decodes an answer into its file's wire type and encodes it again,
// so only the fields Rackward reads are kept.
func reencode(b []byte, file string) ([]byte, error) {
	wt := WireType(file)
	if wt == nil {
		return b, nil
	}
	if err := json.Unmarshal(b, wt); err != nil {
		return nil, fmt.Errorf("answer not understood: %w", err)
	}
	return json.Marshal(wt)
}

// ParseEngine is the docker kind's registered parser.
func ParseEngine(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	warnMissing(snap, raw)
	if _, ok := raw[FileInfo]; !ok {
		return nil, fmt.Errorf("%s missing", FileInfo)
	}
	if _, ok := raw[FileContainers]; !ok {
		return nil, fmt.Errorf("%s missing", FileContainers)
	}
	if err := parseHost(snap, raw, "", "", name); err != nil {
		return nil, err
	}
	// The daemon itself answered with all its containers, stopped ones too: an empty list means there are none.
	snap.GuestsComplete = true
	snap.Sort()
	return snap, nil
}

// ParsePortainer is the portainer kind's registered parser: one host per
// Docker environment that answered.
func ParsePortainer(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, KindPortainer)
	warnMissing(snap, raw)
	var envs []Environment
	if err := unmarshal(raw, FileEnvironments, &envs, true); err != nil {
		return nil, err
	}
	sort.Slice(envs, func(i, j int) bool { return envs[i].ID < envs[j].ID })
	for _, env := range envs {
		dir := envDir(env.ID)
		if !dockerEnv(env.Type) {
			continue
		}
		prefix := strings.TrimSuffix(dir, "/") + ":"
		if _, ok := raw[dir+FileInfo]; !ok {
			snap.Unread = append(snap.Unread, prefix)
			continue // down or not read: listed in _missing.txt
		}
		if err := parseHost(snap, raw, dir, prefix, env.Name); err != nil {
			return nil, err
		}
		whole, err := wholeList(raw, dir)
		if err != nil {
			return nil, err
		}
		if whole {
			snap.GuestLists = append(snap.GuestLists, prefix)
		}
	}
	snap.Sort()
	return snap, nil
}

// wholeList: every container of the Docker host under dir is in its list. Portainer passes on what the host answers, but leaves out
// containers the token may not see or that its settings hide, so the list is held against the number Docker itself gives.
func wholeList(raw collector.Raw, dir string) (bool, error) {
	var info Info
	var cts []Container
	if err := cmp.Or(unmarshal(raw, dir+FileInfo, &info, true), unmarshal(raw, dir+FileContainers, &cts, true)); err != nil {
		return false, err
	}
	return info.Containers != nil && *info.Containers == len(cts), nil
}

func warnMissing(snap *collector.Snapshot, raw collector.Raw) {
	for _, l := range strings.Split(string(raw[FileMissing]), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			snap.Warnf("%s", l)
		}
	}
}

// parseHost adds one Docker host (the files under dir) to snap: the host as
// an observed device, its containers as guests. Keys start with prefix.
func parseHost(snap *collector.Snapshot, raw collector.Raw, dir, prefix, fallback string) error {
	var info Info
	if err := unmarshal(raw, dir+FileInfo, &info, true); err != nil {
		return err
	}
	var cts []Container
	if err := unmarshal(raw, dir+FileContainers, &cts, true); err != nil {
		return err
	}
	if info.Containers != nil && *info.Containers > 0 && len(cts) == 0 {
		snap.Warnf("%s: Docker has %d containers, but this login may see none of them", cmp.Or(info.Name, fallback), *info.Containers)
	}
	var imgs []Image
	if err := unmarshal(raw, dir+FileImages, &imgs, false); err != nil {
		return err
	}
	var nets []Network
	if err := unmarshal(raw, dir+FileNetworks, &nets, false); err != nil {
		return err
	}

	// The host: observed (Docker says its name, not its NICs or serial), so
	// it merges with the VM, LXC or server that has its address and never
	// overrides what that device's own source says.
	hostKey := prefix + "host"
	host := model.Device{Key: hostKey, Kind: model.KindServer, Name: info.Name, Hostname: info.Name,
		OS: info.OperatingSystem, Observed: true, Status: model.StatusUp, Source: snap.Kind}
	if host.Name == "" {
		host.Name = fallback
	}
	for _, l := range strings.Split(string(raw[dir+FileHost]), "\n") {
		l = strings.TrimSpace(l)
		a, err := netip.ParseAddr(l)
		if err != nil {
			if l != "" && host.Hostname == "" {
				host.Hostname = l
			}
			continue
		}
		if a.IsLoopback() || a.IsUnspecified() {
			continue // identifies nothing (Portainer reached at localhost)
		}
		ip := a.Unmap().String()
		if host.MgmtIP == "" {
			host.MgmtIP = ip
		}
		snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: hostKey, IP: ip, Source: snap.Kind})
	}
	snap.Devices = append(snap.Devices, host)

	var declared []ImagePorts
	if err := unmarshal(raw, dir+FileImagePorts, &declared, false); err != nil {
		return err
	}
	rules := newPortRules(cts, declared)

	byID := map[string]Image{}
	for _, im := range imgs {
		byID[im.ID] = im
	}
	driver := map[string]string{} // network name or ID → driver
	for _, n := range nets {
		driver[n.Name], driver[n.ID] = n.Driver, n.Driver
	}

	seenName := map[string]bool{}
	for _, c := range cts {
		name := containerName(&c)
		if name == "" || seenName[name] {
			continue
		}
		seenName[name] = true
		key := prefix + "ct:" + name
		g := model.Device{Key: key, Kind: model.KindOther, Name: name, ParentKey: hostKey,
			GuestKind: model.GuestContainer, GuestID: name, Status: containerStatus(c.State), Source: snap.Kind}
		g.Image, g.ImageDigest = imageOf(c, byID)
		g.HomeLabels, g.Install = c.Labels.Split(snap.Kind == Kind || snap.Kind == KindPortainer) // Docker's own list; a manager may leave labels out
		up := g.Status == model.StatusUp

		// Its own LAN address: a macvlan / ipvlan network puts it on the LAN
		// with an address (and, for macvlan, a MAC) of its own. Bridge and
		// overlay addresses are private to the host and identify nothing.
		own := false
		if c.NetworkSettings != nil && !hostNetwork(&c) {
			names := make([]string, 0, len(c.NetworkSettings.Networks))
			for n := range c.NetworkSettings.Networks {
				names = append(names, n)
			}
			sort.Strings(names)
			for _, n := range names {
				ep := c.NetworkSettings.Networks[n]
				d := driver[n]
				if d == "" {
					d = driver[ep.NetworkID]
				}
				ip, err := netip.ParseAddr(ep.IPAddress)
				if (d != "macvlan" && d != "ipvlan") || err != nil {
					continue
				}
				own = true
				snap.Interfaces = append(snap.Interfaces, model.Interface{DeviceKey: key, Name: n, Kind: model.IfVirtual,
					MAC: model.MustMAC(ep.MacAddress), OperUp: up, Source: snap.Kind})
				snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: key, Interface: n, IP: ip.Unmap().String(),
					Source: snap.Kind})
			}
		}

		// Ports: published on the host (probed there, at those ports only),
		// or, with an address of its own, the ones it exposes. TCP only;
		// a port bound to the host's loopback can't be reached from here.
		// On the host's network Docker lists none: what the image declares.
		seen := map[int]bool{}
		hint := func(port, inner int) {
			if port <= 0 || port > 65535 || seen[port] {
				return
			}
			seen[port] = true
			snap.Services = append(snap.Services, model.Service{DeviceKey: key, Port: port, Inner: inner, Source: snap.Kind})
		}
		for _, p := range c.Ports {
			if !strings.EqualFold(p.Type, "tcp") {
				continue
			}
			port, inner := p.PublicPort, 0
			if port == 0 && own {
				port = p.PrivatePort
			} else if port != p.PrivatePort {
				inner = p.PrivatePort
			}
			if a, err := netip.ParseAddr(p.IP); err == nil && a.IsLoopback() {
				continue
			}
			hint(port, inner)
		}
		if up && hostNetwork(&c) {
			for _, port := range rules.hostPorts(&c) {
				hint(port, 0)
			}
		}
		if up && len(seen) == 0 {
			g.PortNote = rules.note(&c, own)
		}
		snap.Guests = append(snap.Guests, g)

		// Its health check (Docker HEALTHCHECK), when it has one and runs.
		snap.HealthRead = append(snap.HealthRead, key)
		if st, reason, ok := healthOf(c.Status); ok && up {
			h := model.Health{DeviceKey: key, Kind: model.HealthContainer, Name: name, Status: st, Source: snap.Kind}
			if reason != "" {
				h.Reasons = []string{reason}
			}
			snap.Health = append(snap.Health, h)
		}
	}
	return nil
}

// containerName is a container's name without Docker's leading slash.
func containerName(c *Container) string {
	if len(c.Names) == 0 {
		return ""
	}
	return strings.TrimPrefix(c.Names[0], "/")
}

// containerStatus maps Docker's state. A container that keeps restarting is
// down: it isn't serving between restarts.
func containerStatus(s string) model.Status {
	switch strings.ToLower(s) {
	case "running":
		return model.StatusUp
	case "exited", "dead", "created", "paused", "restarting", "removing":
		return model.StatusDown
	}
	return model.StatusUnknown
}

// healthOf reads the health check's result from the container's status line
// ("Up 2 hours (healthy)"): Docker's list carries no other form of it.
func healthOf(status string) (model.HealthStatus, string, bool) {
	s := strings.ToLower(status)
	switch {
	case strings.Contains(s, "(unhealthy)"):
		return model.HealthDegraded, "health check failing", true
	case strings.Contains(s, "(healthy)"):
		return model.HealthOK, "", true
	case strings.Contains(s, "(health: starting)"):
		return model.HealthUnknown, "health check starting", true
	}
	return "", "", false
}

// imageOf is the image reference a container runs and its registry digest.
// Docker shows the image ID instead of the reference once the tag has moved
// on to a newer image: the image's own tag is used then.
func imageOf(c Container, byID map[string]Image) (ref, digest string) {
	ref = c.Image
	im, ok := byID[c.ImageID]
	if strings.HasPrefix(ref, "sha256:") && ok {
		ref = ""
		for _, t := range im.RepoTags {
			if t != "<none>:<none>" {
				ref = t
				break
			}
		}
	}
	if !ok || len(im.RepoDigests) == 0 {
		return ref, ""
	}
	// The digest of the repository the reference names, else the first. Podman lists two per image, one for all
	// processors and one for this machine's, and says in Digest which one it pulled: that's what a registry answers for the tag.
	pick := im.RepoDigests[0]
	want := repoOf(ref)
	found := false
	for _, d := range im.RepoDigests {
		repo, dg, _ := strings.Cut(d, "@")
		if repo != want {
			continue
		}
		if !found {
			pick, found = d, true
		}
		if dg == im.Digest {
			pick = d
			break
		}
	}
	if _, dg, ok := strings.Cut(pick, "@"); ok {
		digest = dg
	}
	return ref, digest
}

// repoOf is an image reference without its tag or digest:
// "ghcr.io/org/app:1.2" → "ghcr.io/org/app", "localhost:5000/app" stays.
func repoOf(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		ref = ref[:i]
	}
	return ref
}

// unmarshal decodes raw[file] into v; a missing file is an error only when required.
func unmarshal(raw collector.Raw, file string, v any, required bool) error {
	b, ok := raw[file]
	if !ok {
		if required {
			return fmt.Errorf("%s missing", file)
		}
		return nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", path.Clean(file), err)
	}
	return nil
}
