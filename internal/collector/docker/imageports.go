package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/model"
)

// Docker lists no ports for a container on the host's network: nothing is
// published, the program just listens there. Its image usually declares the
// port (EXPOSE), so that is read for such containers (decision 0125).
// /containers/<id>/json is never asked: it holds the container's environment.

// maxImageReads bounds the image reads of one cycle, per host.
const maxImageReads = 100

// hostNetwork reports a container that shares its host's network.
func hostNetwork(c *Container) bool { return c.HostConfig != nil && c.HostConfig.NetworkMode == "host" }

// imageConfig is the one part of GET /images/<id>/json that is decoded.
type imageConfig struct {
	Config *struct {
		ExposedPorts map[string]struct{} `json:"ExposedPorts"` // "33333/tcp"
	} `json:"Config"`
}

// tcpPorts are the TCP ports an image declares, sorted.
func (c imageConfig) tcpPorts() []int {
	if c.Config == nil {
		return nil
	}
	return tcpPorts(c.Config.ExposedPorts)
}

func tcpPorts(exposed map[string]struct{}) []int {
	var out []int
	for k := range exposed {
		num, proto, ok := strings.Cut(k, "/")
		n, err := strconv.Atoi(num)
		if err != nil || n <= 0 || n > 65535 || (ok && !strings.EqualFold(proto, "tcp")) || slices.Contains(out, n) {
			continue
		}
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// imagePorts remembers what images declare, per host (dir). An image's ID is
// a hash of its content, so an answer never changes: each is asked for once.
type imagePorts struct {
	mu   sync.Mutex
	seen map[string]map[string][]int // dir → image ID → TCP ports
}

// askPorts asks one image for the TCP ports it declares.
type askPorts func(ctx context.Context, id string) ([]int, error)

// engineAsk asks a Docker Engine API (or Portainer's proxy of one) at base.
func engineAsk(hc *http.Client, base string) askPorts {
	return func(ctx context.Context, id string) ([]int, error) {
		body, err := httpx.Get(ctx, hc, base+"/images/"+url.PathEscape(id)+"/json")
		if err != nil {
			return nil, err
		}
		var im imageConfig
		if err := json.Unmarshal(body, &im); err != nil {
			return nil, err
		}
		return im.tcpPorts(), nil
	}
}

// fetch adds dir's FileImagePorts to raw: the images of its running
// host-network containers. It returns what couldn't be read ("" = nothing);
// only a cancelled context is an error.
func (p *imagePorts) fetch(ctx context.Context, ask askPorts, dir, hint string, raw collector.Raw) (string, error) {
	var cts []Container
	if err := json.Unmarshal(raw[dir+FileContainers], &cts); err != nil {
		return "", nil // parseHost reports it
	}
	return p.read(ctx, ask, dir, hint, cts, raw)
}

// read is fetch for containers already decoded.
func (p *imagePorts) read(ctx context.Context, ask askPorts, dir, hint string, cts []Container, raw collector.Raw) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var ids []string
	for i := range cts {
		c := &cts[i]
		if hostNetwork(c) && c.ImageID != "" && containerStatus(c.State) == model.StatusUp && !slices.Contains(ids, c.ImageID) {
			ids = append(ids, c.ImageID)
		}
	}
	slices.Sort(ids)
	known := map[string][]int{}
	list := []ImagePorts{}
	missing, asked := "", 0
	for _, id := range ids {
		ports, ok := p.seen[dir][id]
		if !ok {
			if missing != "" || asked >= maxImageReads {
				continue // asked again next cycle
			}
			asked++
			var err error
			var se *httpx.StatusError
			ports, err = ask(ctx, id)
			if errors.As(err, &se) && se.Code == http.StatusNotFound {
				err = nil // removed while its container runs: nothing to learn
			}
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if err != nil {
				missing = fmt.Sprintf("image ports (containers on the host's network): %v", explain(err, hint))
				continue
			}
		}
		known[id] = ports
		list = append(list, ImagePorts{ID: id, TCP: ports})
	}
	if p.seen == nil {
		p.seen = map[string]map[string][]int{}
	}
	p.seen[dir] = known // only what runs now: it can't grow for ever
	if len(list) > 0 {
		b, err := json.Marshal(list)
		if err != nil {
			return "", err
		}
		raw[dir+FileImagePorts] = b
	}
	return missing, nil
}

// portRules is what a host's containers say about each other's ports.
type portRules struct {
	declared map[string][]int  // image ID → TCP ports it declares
	taken    map[int]bool      // published by a running container
	wanted   map[int]int       // how many running host-network containers declare it
	names    map[string]string // container ID and name → name
}

func newPortRules(cts []Container, imgs []ImagePorts) *portRules {
	r := &portRules{declared: map[string][]int{}, taken: map[int]bool{}, wanted: map[int]int{}, names: map[string]string{}}
	for _, im := range imgs {
		r.declared[im.ID] = im.TCP
	}
	for i := range cts {
		c := &cts[i]
		if n := containerName(c); n != "" {
			r.names[c.ID], r.names[n] = n, n
		}
		if containerStatus(c.State) != model.StatusUp {
			continue
		}
		for _, p := range c.Ports {
			if p.PublicPort > 0 && strings.EqualFold(p.Type, "tcp") {
				r.taken[p.PublicPort] = true
			}
		}
		if hostNetwork(c) {
			for _, p := range r.declared[c.ImageID] {
				r.wanted[p]++
			}
		}
	}
	return r
}

// hostPorts are the ports a host-network container's image declares, without
// those that can't be told to be its own: SSH, one another container
// publishes, and one two host-network containers declare.
func (r *portRules) hostPorts(c *Container) []int {
	var out []int
	for _, p := range r.declared[c.ImageID] {
		if p != 22 && !r.taken[p] && r.wanted[p] < 2 {
			out = append(out, p)
		}
	}
	return out
}

// note says why a container without a port to check has none (model.PortNote…).
func (r *portRules) note(c *Container, own bool) string {
	mode := ""
	if c.HostConfig != nil {
		mode = c.HostConfig.NetworkMode
	}
	if mode == "host" {
		return model.PortNoteHostNetwork
	}
	if ref, ok := strings.CutPrefix(mode, "container:"); ok {
		return model.PortNoteShares + r.names[ref]
	}
	udp := false
	for _, p := range c.Ports {
		switch {
		case p.PublicPort > 0 && strings.EqualFold(p.Type, "tcp"):
			return model.PortNoteLoopback // published, and still not reachable
		case (p.PublicPort > 0 || own) && strings.EqualFold(p.Type, "udp"):
			udp = true
		}
	}
	if udp {
		return model.PortNoteUDP
	}
	return model.PortNoteNone
}
