package proxmox

import (
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// installOf reads what put a container there from its tags (decision 0183):
// the Proxmox helper scripts tag each one they make, and leave the command
// `update` in it. Their Docker container is left out: what runs in it was put
// there by its owner, and that command doesn't touch it.
func installOf(tags string) *model.Install {
	list := strings.FieldsFunc(strings.ToLower(tags), func(r rune) bool { return r == ';' || r == ',' || r == ' ' })
	if !slices.Contains(list, "community-script") && !slices.Contains(list, "proxmox-helper-scripts") || slices.Contains(list, "docker") {
		return nil
	}
	return &model.Install{By: model.InstallScript}
}
