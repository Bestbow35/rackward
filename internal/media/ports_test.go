package media

import (
	"slices"
	"testing"

	"github.com/Bestbow35/rackward/internal/checks"
)

// An app is only suggested when discovery tries its port: the default port of every app the setup form has a guide for.
func TestDiscoveryTriesEveryAppsPort(t *testing.T) {
	for app, port := range map[string]int{
		"seerr": 5055, "sonarr": 8989, "radarr": 7878, "lidarr": 8686, "chaptarr": 8789, "prowlarr": 9696, "bazarr": 6767,
		"sabnzbd": 8080, "sabnzbd (community script)": 7777, "qbittorrent": 8090, "flaresolverr": 8191, "fileflows": 19200,
		"plex": 32400, "emby and jellyfin": 8096, "tofa": 33333, "navidrome": 4533, "audiobookshelf": 13378, "holyarrs": 6262,
	} {
		if !slices.ContainsFunc(checks.DefaultPorts, func(p checks.Port) bool { return p.Port == port && !p.TCP }) {
			t.Errorf("%s: port %d isn't scanned", app, port)
		}
	}
}
