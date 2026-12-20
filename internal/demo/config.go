package demo

import (
	"fmt"
	"path/filepath"

	"github.com/Bestbow35/rackward/internal/config"
)

// configYAML is the demo's whole configuration: short intervals so the
// script shows up within minutes, no login (it listens on loopback unless
// told otherwise), and one alert target that only writes to the log.
const configYAML = `
server:
  listen: "127.0.0.1:8080"
  auth: none
log:
  level: info
# The lab's currency (Power page and Assets, M24).
power:
  currency: "€"
schedule:
  collectors: 30s
  checks: 20s
  health: 30s
  collector_timeout: 10s
  gone_after_cycles: 2
services:
  retry: 10s
  timeout: 5s
# The media stack (decision 0087): the guests of that name. MediaTransport answers for them.
media:
  interval: 30s
  apps:
    - { name: seerr, kind: seerr, url: "http://10.10.1.36:5055", api_key: demo-seerr }
    - { name: sonarr, kind: sonarr, url: "http://10.10.1.41:8989", api_key: demo-sonarr }
    - { name: radarr, kind: radarr, url: "http://10.10.1.40:7878", api_key: demo-radarr }
    - { name: prowlarr, kind: prowlarr, url: "http://10.10.1.37:9696", api_key: demo-prowlarr }
    - { name: flaresolverr, kind: flaresolverr, url: "http://10.10.1.38:8191" }
    - { name: qbittorrent, kind: qbittorrent, url: "http://10.10.1.39:8080" }
    - { name: fileflows, kind: fileflows, url: "http://10.10.1.55:19200" }
    - { name: plex, kind: plex, url: "http://10.10.1.13:32400", api_key: demo-plex }
alerts:
  targets:
    demo-log: "logger://"
  rules:
    - name: everything
      match: { kind: [service_down, guest_stopped, device_down, device_gone, link_down, health_degraded] }
      notify: [demo-log]
      cooldown: 0s
  group_wait: 15s
  recovery_wait: 1m
`

// Config is the demo configuration with its database under dir. No file or
// environment variable is read: the demo runs with no configuration at all.
func Config(dir string) (*config.Config, error) {
	res, err := config.Parse([]byte(configYAML), func(string) (string, bool) { return "", false })
	if err != nil {
		return nil, fmt.Errorf("demo config: %w", err)
	}
	c := res.Config
	c.Storage.Path = filepath.Join(dir, "rackward.db")
	return c, nil
}
