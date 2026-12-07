package demo

import (
	"context"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/store"
)

// Notes, runbooks and credentials locations for the demo (M22, decision
// 0037), seeded once on a fresh demo database: what a user would type in.
// Invented, like the rest of the demo.

// NoteSeed is one note; Device "" = the whole lab. In Body, {{name}} is the
// ID of the demo device of that name (so [[device:{{pve-01}}|pve-01]] links
// it). ReviewEvery is months (0 = never); WrittenDaysAgo backdates a note, so
// a review date can already have passed.
type NoteSeed struct {
	Device, Kind, Title, Body string
	ReviewEvery               int
	WrittenDaysAgo            int
}

// Notes for the demo lab.
var Notes = []NoteSeed{
	{"", "runbook", "Power cut: bringing the lab back", `When the power comes back after ups-01 ran flat:

1. Wait for **ups-01** to charge to 50 % before starting anything big.
2. Check that *gw-01* has a WAN address (the ISP box takes about 3 minutes); see [[Internet and DNS]].
3. Power on [[device:{{nas-01}}|nas-01]], then [[device:{{pve-01}}|pve-01]]: it mounts its backups from the NAS. Then follow [[Boot pve-01 after a failure]].
4. Open Rackward's map and wait until every switch is green.

- [ ] Guests with ` + "`onboot`" + ` started on their own
- [ ] Media and the wiki answer (Services page)

> The desk switch is on a smart plug: if it stays dark, switch the plug on in its app.`, 6, 0},
	{"", "note", "Internet and DNS", `ISP: fibre, static address. The router at the ISP's end is in bridge mode.

| What | Where |
|---|---|
| Router login | gw-01's credentials location |
| DNS | dns-01 (Pi-hole-like), fallback 10.10.0.1 |
| Domain registrar | the password manager, item "registrar" |

If the lab is down because of a power cut, start with [[Power cut: bringing the lab back]].`, 3, 130},
	{"gw-01", "runbook", "Restore the router", `1. Factory-reset it and connect a laptop to port 2.
2. Restore the last config backup (Monitoring › Configs keeps a masked copy: put the secrets back from the password manager).
3. Re-create the port forwards listed on the Exposure page.`, 0, 0},
	{"sw-core-01", "note", "Uplinks", "Port 26 goes to gw-01, Port 25 to sw-agg-01 (10G), Port 17 to sw-access-01 in the living room. Spare SFP+ modules are in the drawer under the rack. Cabling rules for new devices: [[Rack move checklist]] (not written yet).", 0, 0},
	{"pve-01", "runbook", "Boot pve-01 after a failure", `1. Check the controller (BMC) shows no hardware fault.
2. Power on; the host starts its guests in their own order (see *Boot order*).
3. If a guest won't start, look at its task log in the Proxmox UI.

Part of [[Power cut: bringing the lab back]]; the disks are looked after in [[Replace a failed disk in tank]].`, 0, 0},
	{"nas-01", "runbook", "Replace a failed disk in tank", `1. Find the disk on the Health page (serial and bay).
2. Offline it in the NAS UI, swap the drive, then **Replace**.
3. Wait for the resilver to finish before rebooting anything.

[[device:{{pve-01}}|pve-01]] keeps its backups here, so tell it before the disk goes offline.`, 0, 0},
}

// Credentials are where each device's login is kept (never the secret).
var Credentials = map[string]string{
	"gw-01":      "Password manager › Lab › gw-01 admin",
	"sw-core-01": "Password manager › Lab › switches",
	"pve-01":     "Password manager › Lab › pve-01 root (and the iLO entry)",
	"nas-01":     "Password manager › Lab › nas-01 admin",
	"ups-01":     "Sticker inside the UPS's front cover",
}

// NoteStore is what SeedNotes writes through (the store).
type NoteStore interface {
	LoadState(ctx context.Context) (*diff.State, error)
	NoteList(ctx context.Context, q store.NoteQuery) ([]store.Note, error)
	CredentialRefs(ctx context.Context) ([]store.CredentialRef, error)
	AddNote(ctx context.Context, in store.NoteInput, by string, now time.Time) (int64, error)
	SetCredentialRef(ctx context.Context, subject, location, by string, now time.Time) error
}

// SeedNotes writes Notes and Credentials once, on a demo database that has
// none yet, after the first cycle (it needs the devices' IDs).
func SeedNotes(ctx context.Context, st NoteStore, now time.Time) error {
	if ns, err := st.NoteList(ctx, store.NoteQuery{}); err != nil || len(ns) > 0 {
		return err
	}
	if cs, err := st.CredentialRefs(ctx); err != nil || len(cs) > 0 {
		return err
	}
	state, err := st.LoadState(ctx)
	if err != nil {
		return err
	}
	id := map[string]string{}
	for _, d := range state.Devices {
		id[d.Name] = d.ID
	}
	var pairs []string
	for name, devID := range id {
		pairs = append(pairs, "{{"+name+"}}", devID)
	}
	ids := strings.NewReplacer(pairs...)
	for _, n := range Notes {
		subject := ""
		if n.Device != "" {
			if id[n.Device] == "" {
				continue
			}
			subject = "device:" + id[n.Device]
		}
		every := n.ReviewEvery
		at := now.AddDate(0, 0, -n.WrittenDaysAgo)
		if _, err := st.AddNote(ctx, store.NoteInput{Subject: subject, Kind: n.Kind, Title: n.Title, Body: ids.Replace(n.Body), ReviewEvery: &every}, "demo", at); err != nil {
			return err
		}
	}
	for name, loc := range Credentials {
		if id[name] != "" {
			if err := st.SetCredentialRef(ctx, "device:"+id[name], loc, "demo", now); err != nil {
				return err
			}
		}
	}
	return nil
}
