package scrub

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
)

// recorded is every committed fixture that came from real equipment, with the
// kind whose approval list covers it.
var recorded = map[string]string{
	"easysmart/sg108e-v3":              "tplink_easysmart",
	"easysmart/sg108pe-v3":             "tplink_easysmart",
	"edgeos/3.0.1":                     "edgeos",
	"gate":                             KindKey,
	"media/stack":                      "media",
	"openwrt/24.10":                    "openwrt",
	"proxmox/9.2":                      "proxmox",
	"snmp/apc-smx3000":                 "snmp",
	"snmp/centec-v530-24t8x-6.0.1":     "snmp",
	"snmp/edgeos-3.0.1":                "snmp",
	"snmp/esxi-6.7u3":                  "snmp",
	"snmp/esxi-8.0u3":                  "snmp",
	"snmp/fortigate-120g-8.0.3":        "snmp",
	"snmp/fortiswitch-124g-8.0.0":      "snmp",
	"snmp/fortiswitch-124g-fpoe-8.0.0": "snmp",
	"snmp/swos-2.18":                   "snmp",
	"snmp/ex2200c-12.3-01":             "snmp",
	"snmp/ex2200c-12.3-02":             "snmp",
	"swos/2.18":                        "swos",
	"truenas/25.10":                    "truenas",
	"unifi/unifi-os":                   "unifi",
}

// handWritten are the fixtures written from vendors' documentation whose names
// don't say "synthetic" (widgets: M32's synthetic answers, every name invented;
// homeimport: M36's invented Homepage config).
// Nothing recorded belongs here.
var handWritten = []string{
	"backupapps", "backup_status/borg", "backup_status/rackward", "backup_status/restic", "caddy", "cloudflare", "config",
	"home", "homeimport", "npm", "qnap/5.2", "synology/7.2", "traefik", "unraid/7.2", "widgets",
}

// Everything committed from a real device holds only what has been approved.
func TestRecordedFixturesApproved(t *testing.T) {
	for dir, kind := range recorded {
		files, err := collector.ReadRaw(filepath.Join("../../testdata", dir))
		if err != nil {
			t.Fatal(err)
		}
		bad, err := Unapproved(kind, files)
		if err != nil {
			t.Fatal(err)
		}
		if len(bad) > 0 {
			t.Errorf("testdata/%s holds %d things nobody approved (internal/scrub/approved/%s.txt):\n%s",
				dir, len(bad), kind, strings.Join(bad[:min(len(bad), 20)], "\n"))
		}
	}
}

// A new fixture directory is one or the other before it can be committed.
func TestEveryFixtureDirIsClassified(t *testing.T) {
	kinds, err := os.ReadDir("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range kinds {
		if !k.IsDir() {
			continue
		}
		dirs := []string{k.Name()}
		if _, whole := recorded[k.Name()]; !whole && !slices.Contains(handWritten, k.Name()) {
			sub, err := os.ReadDir(filepath.Join("../../testdata", k.Name()))
			if err != nil {
				t.Fatal(err)
			}
			dirs = nil
			for _, s := range sub {
				switch {
				case s.IsDir() && s.Name() != "raw": // raw/ is gitignored
					dirs = append(dirs, k.Name()+"/"+s.Name())
				case !s.IsDir() && s.Name() != ".gitkeep" && s.Name() != "README.md":
					t.Errorf("testdata/%s/%s: a loose file nobody classified", k.Name(), s.Name())
				}
			}
		}
		for _, d := range dirs {
			if _, ok := recorded[d]; !ok && !strings.Contains(d, "/synthetic") && !slices.Contains(handWritten, d) {
				t.Errorf("testdata/%s: say whether it was recorded (it then needs approval) or written by hand (approve_test.go)", d)
			}
		}
	}
}

func TestUnapprovedRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		kind, file, body, want string
	}{
		"a new word":      {"proxmox", "nodes/dev-01/storage.json", `{"data":[{"storage":"smiths-photos"}]}`, "smiths-photos"},
		"a new field":     {"proxmox", "nodes/dev-01/storage.json", `{"data":[{"owner":"dev-01"}]}`, ".data[].owner"},
		"a new key":       {"proxmox", "nodes/dev-01/storage.json", `{"data":[],"smiths":1}`, ".smiths"},
		"a new file":      {"proxmox", "nodes/dev-01/smiths.json", `{}`, "smiths.json"},
		"an address":      {"proxmox", "nodes/dev-01/storage.json", `{"data":[{"storage":"192.168.9.9"}]}`, "real address"},
		"a MAC":           {"proxmox", "nodes/dev-01/storage.json", `{"data":[{"storage":"0a:00:27:00:00:01"}]}`, "real MAC"},
		"a record ID":     {"proxmox", "nodes/dev-01/storage.json", `{"data":[{"storage":"3b1c9a52-7d4e-4f0a-9c11-2ab3cd45ef67"}]}`, "3b1c9a52"},
		"a SwitchOS name": {"swos", "link.b", `{nm:['` + "736d69746873" + `']}`, "smiths"},
		"an SNMP name":    {"snmp", "walk.txt", `.1.3.6.1.2.1.1.5.0 s "smiths-switch"` + "\n", "smiths-switch"},
		"free text":       {"media", "dev-01/app/version.txt", "smiths media box\n", "smiths media box"},
	} {
		bad, err := Unapproved(tc.kind, collector.Raw{tc.file: []byte(tc.body)})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.Join(bad, "\n"), tc.want) {
			t.Errorf("%s: %q not refused: %q", name, tc.want, bad)
		}
	}
	// A kind nobody has reviewed has no list.
	if _, err := Unapproved("nosuchkind", nil); err == nil {
		t.Error("a kind without an approval list is refused")
	}
}
