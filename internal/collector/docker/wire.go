package docker

import (
	"path"
	"strconv"
)

// Wire types: the fields Rackward reads from the Docker Engine API and from
// Portainer. Fetch re-encodes every answer through them, so nothing else
// (labels, which some apps take settings and secrets from, mounts, commands)
// is ever kept, and the fixture scrubber uses them to prune recordings. The
// one exception is Homepage's own labels (homepage.*), minus any that carry a
// credential (HomeLabels, M36).

// Info is GET /info.
type Info struct {
	ID              string `json:"ID,omitempty" scrub:"serial"`
	Name            string `json:"Name" scrub:"name"` // the host's hostname
	OperatingSystem string `json:"OperatingSystem,omitempty"`
	OSType          string `json:"OSType,omitempty"`
	Architecture    string `json:"Architecture,omitempty"`
	KernelVersion   string `json:"KernelVersion,omitempty"`
	ServerVersion   string `json:"ServerVersion,omitempty"`
	NCPU            int    `json:"NCPU,omitempty"`
	MemTotal        int64  `json:"MemTotal,omitempty"`
	Containers      *int   `json:"Containers,omitempty"` // how many there are, stopped ones too
}

// Container is one entry of GET /containers/json?all=1.
type Container struct {
	ID      string   `json:"Id"`
	Names   []string `json:"Names"` // "/plex": an app name, like its image; not scrubbed (as Unraid's)
	Image   string   `json:"Image"` // the reference it was started with; "sha256:…" once the tag moved on
	ImageID string   `json:"ImageID,omitempty"`
	State   string   `json:"State"`            // created | running | paused | restarting | removing | exited | dead
	Status  string   `json:"Status,omitempty"` // "Up 2 hours (healthy)", "Exited (0) 3 days ago"
	Ports   []Port   `json:"Ports"`
	// Labels keeps only homepage.* labels without a credential (HomeLabels).
	Labels     HomeLabels `json:"Labels,omitempty" scrub:"label"`
	HostConfig *struct {
		NetworkMode string `json:"NetworkMode,omitempty"`
	} `json:"HostConfig,omitempty"`
	NetworkSettings *struct {
		Networks map[string]Endpoint `json:"Networks,omitempty"`
	} `json:"NetworkSettings,omitempty"`
}

// Port is a container port, published on the host when PublicPort is set.
type Port struct {
	IP          string `json:"IP,omitempty"` // the host address it's bound to: "0.0.0.0", "::", "127.0.0.1"
	PrivatePort int    `json:"PrivatePort"`
	PublicPort  int    `json:"PublicPort,omitempty"`
	Type        string `json:"Type"` // tcp | udp | sctp
}

// Endpoint is a container's place on one network.
type Endpoint struct {
	NetworkID  string `json:"NetworkID,omitempty"`
	IPAddress  string `json:"IPAddress,omitempty"`
	MacAddress string `json:"MacAddress,omitempty"`
}

// Image is one entry of GET /images/json.
type Image struct {
	ID          string   `json:"Id"`
	RepoTags    []string `json:"RepoTags,omitempty"`
	RepoDigests []string `json:"RepoDigests,omitempty"` // "nginx@sha256:…"
	Digest      string   `json:"Digest,omitempty"`      // Podman only: which of the RepoDigests the registry's tag has
}

// ImagePorts is the TCP ports one image declares: all that is kept of
// GET /images/<id>/json (its configuration also holds an environment).
type ImagePorts struct {
	ID  string `json:"Id"`
	TCP []int  `json:"TCP,omitempty"`
}

// Network is one entry of GET /networks.
type Network struct {
	ID     string `json:"Id"`
	Name   string `json:"Name"`
	Driver string `json:"Driver"` // bridge | host | null | macvlan | ipvlan | overlay
}

// --- Portainer ---

// Status is GET /api/system/status (/api/status before 2.18).
type Status struct {
	Version string `json:"Version"`
}

// Environment is one entry of GET /api/endpoints.
type Environment struct {
	ID     int    `json:"Id"`
	Name   string `json:"Name" scrub:"name"`
	Type   int    `json:"Type"`          // 1 Docker, 2 Agent, 4 Edge agent; 3 Azure, 5–7 Kubernetes
	URL    string `json:"URL,omitempty"` // "tcp://10.0.0.30:9001", "unix:///var/run/docker.sock", "" (edge)
	Status int    `json:"Status"`        // 1 up, 2 down
}

// Environment types Rackward reads (Docker ones).
const (
	envDocker    = 1
	envAgent     = 2
	envEdgeAgent = 4
)

// WireType returns the wire type for a raw file of either kind.
func WireType(file string) any {
	switch path.Base(file) {
	case FileInfo:
		return &Info{}
	case FileContainers:
		return &[]Container{}
	case FileImages:
		return &[]Image{}
	case FileImagePorts:
		return &[]ImagePorts{}
	case FileNetworks:
		return &[]Network{}
	case FileStatus:
		return &Status{}
	case FileEnvironments:
		return &[]Environment{}
	}
	return nil
}

// envDir is where one Portainer environment's files go: "env/3/".
func envDir(id int) string { return "env/" + strconv.Itoa(id) + "/" }
