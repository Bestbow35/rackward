package exposure

import "github.com/Bestbow35/rackward/internal/model"

// KindMesh is a network behind a machine of a private network, or the
// internet through one, that the others of that network may use (decision
// 0178). The internet can't reach it, so it isn't in Collect's list.
const KindMesh = "mesh"

// Private lists what the machines of private networks may reach through one
// of them: approved routes and exit nodes. RouterID is the known device that
// opens it.
func Private(nets []model.PrivateNet) []Item {
	out := []Item{}
	for _, n := range nets {
		for _, m := range n.Machines {
			add := func(what, label string) {
				out = append(out, Item{Key: KindMesh + "|" + n.Source + "|" + m.Name + "|" + what, Kind: KindMesh, Source: n.Source,
					RouterID: m.DeviceID, Label: label + " through " + m.Name, Via: "private network " + n.Source})
			}
			for _, r := range m.Routes {
				add(r, r)
			}
			if m.ExitNode {
				add("exit", "the internet")
			}
		}
	}
	return out
}
