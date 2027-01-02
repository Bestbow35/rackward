package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

const tsFormat = "2006-01-02T15:04:05.000Z"

func ts(t time.Time) string { return t.UTC().Format(tsFormat) }

func parseTS(s string) time.Time {
	t, err := time.Parse(tsFormat, s)
	if err != nil {
		t, _ = time.Parse(time.RFC3339Nano, s)
	}
	return t
}

func js(v any) string {
	if v == nil {
		return "[]"
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return "[]"
	}
	return string(b)
}

func jsOrNull(v any) any {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return nil
	}
	return string(b)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// InterfaceID is an interface's row ID: "<device>/<name>", or "<device>/mac:<mac>"
// for a MAC-only interface.
func InterfaceID(i *model.Interface) string {
	if i.Name != "" {
		return i.DeviceID + "/" + i.Name
	}
	return i.DeviceID + "/mac:" + i.MAC
}

func addressID(a *model.Address) string { return a.DeviceID + "|" + a.Interface + "|" + a.IP }

// Run is one collector's outcome in a cycle (collector_run row).
type Run struct {
	Collector string
	Started   time.Time
	Finished  time.Time
	OK        bool
	Error     string
	Counts    map[string]int
	// SilentFrom is set when this run and the one before it both failed: when that earlier one started. What was last
	// seen before then, nothing has read since (decision 0115). Only LastRuns fills it.
	SilentFrom time.Time
}

// --- load ---

// LoadState reads the whole stored inventory.
func (s *Store) LoadState(ctx context.Context) (*diff.State, error) {
	st := &diff.State{}
	err := s.each(ctx, "devices", `SELECT id, COALESCE(correlate_id,''), kind, name, hostname, vendor, model,
		model_code, serial, os, os_version, mgmt_ip, chassis_id, macs, COALESCE(parent_device_id,''), guest_kind,
		guest_id, status, image, image_digest, home_labels, port_note, install, attached_id, reported_name, reported_kind, observed, source, sources, manual_fields, present,
		missing_cycles, unlisted, first_seen, last_seen FROM device ORDER BY id`, func(rows *sql.Rows) error {
		var d diff.Device
		var macs, sources, manual, first, last, kind, status, gk, labels, install string
		var observed, present, unlisted int
		if err := rows.Scan(&d.ID, &d.CorrelateID, &kind, &d.Name, &d.Hostname, &d.Vendor, &d.Model, &d.ModelCode,
			&d.Serial, &d.OS, &d.OSVersion, &d.MgmtIP, &d.ChassisID, &macs, &d.ParentID, &gk, &d.GuestID,
			&status, &d.Image, &d.ImageDigest, &labels, &d.PortNote, &install, &d.AttachedID, &d.ReportedName, &d.ReportedKind, &observed, &d.Source, &sources, &manual, &present, &d.Missing, &unlisted,
			&first, &last); err != nil {
			return err
		}
		d.Kind, d.Status, d.GuestKind = model.DeviceKind(kind), model.Status(status), model.GuestKind(gk)
		d.Observed, d.Present, d.Unlisted = observed == 1, present == 1, unlisted == 1
		_ = json.Unmarshal([]byte(macs), &d.MACs)
		_ = json.Unmarshal([]byte(sources), &d.Sources)
		_ = json.Unmarshal([]byte(manual), &d.ManualFields)
		if labels != "" && labels != "{}" {
			_ = json.Unmarshal([]byte(labels), &d.HomeLabels)
		}
		if install != "" {
			_ = json.Unmarshal([]byte(install), &d.Install)
		}
		d.FirstSeen, d.LastSeen = parseTS(first), parseTS(last)
		st.Devices = append(st.Devices, d)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "interfaces", `SELECT device_id, name, label, aliases, mac, kind, port_index, speed_mbps,
		oper_up, poe_watts, native_vlan, tagged_vlans, vlan_all, bond_parent, bridge, lacp_partner, lacp_partner_port,
		COALESCE(dom,''), source FROM interface ORDER BY id`, func(rows *sql.Rows) error {
		var i model.Interface
		var aliases, tagged, dom, kind string
		var up, all int
		if err := rows.Scan(&i.DeviceID, &i.Name, &i.Label, &aliases, &i.MAC, &kind, &i.PortIndex, &i.SpeedMbps,
			&up, &i.PoEWatts, &i.NativeVLAN, &tagged, &all, &i.BondParent, &i.Bridge, &i.LACPPartner,
			&i.LACPPartnerPort, &dom, &i.Source); err != nil {
			return err
		}
		i.Kind, i.OperUp, i.VLANAll = model.InterfaceKind(kind), up == 1, all == 1
		_ = json.Unmarshal([]byte(aliases), &i.Aliases)
		_ = json.Unmarshal([]byte(tagged), &i.TaggedVLANs)
		if dom != "" {
			i.DOM = &model.DOM{}
			_ = json.Unmarshal([]byte(dom), i.DOM)
		}
		st.Interfaces = append(st.Interfaces, i)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if st.Removed, err = s.loadRemovedMACs(ctx); err != nil {
		return nil, err
	}
	err = s.each(ctx, "addresses", `SELECT device_id, interface, ip, prefix_len, vlan, source FROM address ORDER BY id`,
		func(rows *sql.Rows) error {
			var a model.Address
			if err := rows.Scan(&a.DeviceID, &a.Interface, &a.IP, &a.PrefixLen, &a.VLAN, &a.Source); err != nil {
				return err
			}
			st.Addresses = append(st.Addresses, a)
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "service hints", `SELECT device_id, port, protocol, url, addr, inner_port, source FROM service_hint
		ORDER BY device_id, port, protocol`, func(rows *sql.Rows) error {
		var v model.Service
		if err := rows.Scan(&v.DeviceID, &v.Port, &v.Protocol, &v.URL, &v.Addr, &v.Inner, &v.Source); err != nil {
			return err
		}
		st.Services = append(st.Services, v)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "routes", `SELECT source, proxy, name, host, path, port, protocol, backend, login, tls, enabled, COALESCE(device_id,'')
		FROM route ORDER BY source, host, path, port, protocol, backend`, func(rows *sql.Rows) error {
		var r model.Route
		var tlsOn, en int
		if err := rows.Scan(&r.Source, &r.Proxy, &r.Name, &r.Host, &r.Path, &r.Port, &r.Protocol, &r.Backend, &r.Login, &tlsOn, &en, &r.DeviceID); err != nil {
			return err
		}
		r.TLS, r.Enabled = tlsOn == 1, en == 1
		st.Routes = append(st.Routes, r)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "routers", `SELECT `+routerCols+` FROM router ORDER BY source`, func(rows *sql.Rows) error {
		r, err := scanRouter(rows)
		if err != nil {
			return err
		}
		st.Routers = append(st.Routers, r)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "dns servers", `SELECT source, kind, COALESCE(device_id,''), data FROM dns_server ORDER BY source`,
		func(rows *sql.Rows) error {
			x, err := scanDNS(rows)
			if err != nil {
				return err
			}
			st.DNS = append(st.DNS, x)
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "links", `SELECT id, a_device_id, a_interface, a_bond, b_device_id, b_interface, b_bond,
		source, confidence, evidence, sources, status, missing_cycles, speed_mbps, first_seen, last_seen FROM link ORDER BY id`,
		func(rows *sql.Rows) error {
			var l diff.Link
			var src, evidence, sources, first, last string
			if err := rows.Scan(&l.ID, &l.A.DeviceID, &l.A.Interface, &l.A.Bond, &l.B.DeviceID, &l.B.Interface,
				&l.B.Bond, &src, &l.Confidence, &evidence, &sources, &l.Status, &l.Missing, &l.SpeedMbps, &first, &last); err != nil {
				return err
			}
			l.Source = model.LinkSource(src)
			_ = json.Unmarshal([]byte(evidence), &l.Evidence)
			_ = json.Unmarshal([]byte(sources), &l.Sources)
			l.FirstSeen, l.LastSeen = parseTS(first), parseTS(last)
			st.Links = append(st.Links, l)
			return nil
		})
	if err != nil {
		return nil, err
	}
	if err := loadHealth(ctx, s, st); err != nil {
		return nil, err
	}
	err = s.each(ctx, "exposures", `SELECT key, kind, source, label, since, last_seen, missing_cycles FROM exposure ORDER BY key`,
		func(rows *sql.Rows) error {
			var x diff.Exposure
			var since, last string
			if err := rows.Scan(&x.Key, &x.Kind, &x.Source, &x.Label, &since, &last, &x.Missing); err != nil {
				return err
			}
			x.Since, x.LastSeen = parseTS(since), parseTS(last)
			st.Exposures = append(st.Exposures, x)
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "backups", `SELECT data FROM backup_info ORDER BY key`, func(rows *sql.Rows) error {
		var data string
		if err := rows.Scan(&data); err != nil {
			return err
		}
		var b model.BackupInfo
		if err := json.Unmarshal([]byte(data), &b); err != nil {
			return err
		}
		st.Backups = append(st.Backups, b)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if st.Storage, err = s.StorageAreas(ctx); err != nil {
		return nil, err
	}
	err = s.each(ctx, "backup states", `SELECT key, status, since, first_seen FROM backup_state ORDER BY key`,
		func(rows *sql.Rows) error {
			var x diff.BackupState
			var since, first string
			if err := rows.Scan(&x.Key, &x.Status, &since, &first); err != nil {
				return err
			}
			x.Since, x.FirstSeen = parseTS(since), parseTS(first)
			st.BackupStates = append(st.BackupStates, x)
			return nil
		})
	if err != nil {
		return nil, err
	}
	if st.IgnoredBackups, err = s.ignoredBackups(ctx); err != nil {
		return nil, err
	}
	if st.CheckIns, err = s.CheckIns(ctx); err != nil {
		return nil, err
	}
	if st.AcceptedExposures, err = s.acceptedExposures(ctx); err != nil {
		return nil, err
	}
	if st.FineOff, err = s.fineOff(ctx); err != nil {
		return nil, err
	}
	if st.AcceptedHealth, err = s.acceptedHealth(ctx); err != nil {
		return nil, err
	}
	st.AcceptHealth()
	err = s.each(ctx, "updates", `SELECT data FROM update_info ORDER BY key`, func(rows *sql.Rows) error {
		var data string
		if err := rows.Scan(&data); err != nil {
			return err
		}
		var u model.UpdateInfo
		if err := json.Unmarshal([]byte(data), &u); err != nil {
			return err
		}
		st.Updates = append(st.Updates, u)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if st.Versions, err = s.versions(ctx, ""); err != nil {
		return nil, err
	}
	if st.Configs, err = s.loadConfigs(ctx); err != nil {
		return nil, err
	}
	if st.Power, err = s.loadPower(ctx); err != nil {
		return nil, err
	}
	if st.Usage, err = s.loadUsage(ctx); err != nil {
		return nil, err
	}
	if st.WiFi, err = s.loadWiFi(ctx); err != nil {
		return nil, err
	}
	if st.Clusters, err = s.loadClusters(ctx); err != nil {
		return nil, err
	}
	if st.PrivateNets, err = s.loadPrivateNets(ctx); err != nil {
		return nil, err
	}
	if st.Blockers, err = s.loadBlockers(ctx); err != nil {
		return nil, err
	}
	if st.ManualWiFi, err = s.loadManualWiFi(ctx); err != nil {
		return nil, err
	}
	if st.NASPorts, err = s.loadNASPorts(ctx, st.Devices); err != nil {
		return nil, err
	}
	if st.SubnetVLANs, st.VirtualIPs, err = s.loadAddressMarks(ctx); err != nil {
		return nil, err
	}
	err = s.each(ctx, "exposure sources", `SELECT source FROM exposure_source ORDER BY source`, func(rows *sql.Rows) error {
		var src string
		if err := rows.Scan(&src); err != nil {
			return err
		}
		st.ExposureSources = append(st.ExposureSources, src)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "ip conflicts", `SELECT ip, device_ids, since, last_seen, missing_cycles FROM ip_conflict ORDER BY ip`,
		func(rows *sql.Rows) error {
			var c diff.Conflict
			var ids, since, last string
			if err := rows.Scan(&c.IP, &ids, &since, &last, &c.Missing); err != nil {
				return err
			}
			_ = json.Unmarshal([]byte(ids), &c.DeviceIDs)
			c.Since, c.LastSeen = parseTS(since), parseTS(last)
			st.Conflicts = append(st.Conflicts, c)
			return nil
		})
	if err != nil {
		return nil, err
	}
	return st, nil
}

// each runs a query and calls scan for every row.
func (s *Store) each(ctx context.Context, what, q string, scan func(*sql.Rows) error, args ...any) error {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("store: load %s: %w", what, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return fmt.Errorf("store: load %s: %w", what, err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: load %s: %w", what, err)
	}
	return nil
}

func missingIDs(ctx context.Context, tx *sql.Tx, table string, keep map[string]bool) ([]string, error) {
	q := "SELECT id FROM " + table //nolint:gosec // table names are constants
	if table == "device" || table == "interface" || table == "link" {
		q += " WHERE source <> 'manual'" // manual rows belong to the API (manual.go)
	}
	rows, err := tx.QueryContext(ctx, q) //nolint:gosec // table names are constants
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var drop []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if !keep[id] {
			drop = append(drop, id)
		}
	}
	return drop, rows.Err()
}

// --- save ---

// Lockable device columns: never overwritten by discovery when listed in the
// row's manual_fields (the list itself is only changed by SetManualFields).
var lockable = []string{"kind", "name", "hostname", "vendor", "model", "model_code", "serial", "os",
	"os_version", "mgmt_ip", "chassis_id", "macs", "parent_device_id", "guest_kind", "guest_id", "status"}

var deviceCols = append(append([]string{"id", "correlate_id"}, lockable...),
	"image", "image_digest", "home_labels", "port_note", "install", "attached_id", "reported_name", "reported_kind", "observed", "source", "sources", "present", "missing_cycles", "unlisted",
	"first_seen", "last_seen")

// Content columns: a change bumps updated_at (tracking columns alone don't).
var deviceContent = append(append([]string{}, lockable...), "image", "image_digest", "attached_id", "reported_name", "reported_kind", "observed", "source", "present")

var deviceUpsert = func() string {
	var set, changed []string
	for _, c := range deviceCols[1:] {
		if slices.Contains(lockable, c) {
			lk := c
			if c == "guest_id" {
				lk = "guest_kind" // guest kind + id lock together
			}
			set = append(set, fmt.Sprintf("%s = CASE WHEN EXISTS (SELECT 1 FROM json_each(device.manual_fields) WHERE value = '%s') THEN device.%s ELSE excluded.%s END", c, lk, c, c))
			continue
		}
		set = append(set, fmt.Sprintf("%s = excluded.%s", c, c))
	}
	for _, c := range deviceContent {
		changed = append(changed, fmt.Sprintf("device.%s IS NOT excluded.%s", c, c))
	}
	set = append(set, "updated_at = CASE WHEN "+strings.Join(changed, " OR ")+
		" THEN strftime('%Y-%m-%dT%H:%M:%fZ', 'now') ELSE device.updated_at END")
	ph := strings.TrimSuffix(strings.Repeat("?, ", len(deviceCols)), ", ")
	return "INSERT INTO device (" + strings.Join(deviceCols, ", ") + ") VALUES (" + ph +
		") ON CONFLICT (id) DO UPDATE SET " + strings.Join(set, ", ")
}()

// SaveCycle writes one scheduler cycle in a single transaction: the next
// inventory state, its events and the collector runs. It returns the events
// with their IDs.
func (s *Store) SaveCycle(ctx context.Context, next *diff.State, events []model.Event, runs []Run) ([]model.Event, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// Parents and children are written in one go; check FKs at commit.
	if _, err := tx.ExecContext(ctx, `PRAGMA defer_foreign_keys = ON`); err != nil {
		return nil, err
	}

	// Manual devices, interfaces and links (M8) are written only by the API:
	// a cycle neither upserts nor deletes them, so an edit made while a cycle
	// runs is never lost or brought back. Those that exist now count as known.
	manualIDs, err := manualDeviceIDs(ctx, tx)
	if err != nil {
		return nil, err
	}
	removed, err := removedMeanwhile(ctx, tx, next)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for i := range next.Devices {
		if next.Devices[i].Source != model.SourceManual && !removed[next.Devices[i].ID] {
			known[next.Devices[i].ID] = true
		}
	}
	for id := range manualIDs {
		known[id] = true
	}
	for i := range next.Devices {
		d := &next.Devices[i]
		if d.Source == model.SourceManual {
			if err := saveSeen(ctx, tx, d); err != nil {
				return nil, err
			}
			continue
		}
		if removed[d.ID] {
			continue
		}
		parent := any(nil)
		if d.ParentID != "" && known[d.ParentID] {
			parent = d.ParentID
		}
		cid := any(nil)
		if d.CorrelateID != "" {
			cid = d.CorrelateID
		}
		status := string(d.Status)
		if status == "" {
			status = string(model.StatusUnknown)
		}
		// The user's name and type are in the row, behind their locks. The state may be older than
		// a change or a reset done while the cycle ran, so only what the source says is written.
		name, devKind := d.SourceName(), string(d.SourceKind())
		if _, err := tx.ExecContext(ctx, deviceUpsert, d.ID, cid, devKind, name, d.Hostname, d.Vendor,
			d.Model, d.ModelCode, d.Serial, d.OS, d.OSVersion, d.MgmtIP, d.ChassisID, js(d.MACs), parent,
			string(d.GuestKind), d.GuestID, status, d.Image, d.ImageDigest, labelsJSON(d.HomeLabels), d.PortNote, installJSON(d.Install), d.AttachedID, name, devKind, b2i(d.Observed), d.Source,
			js(d.Sources),
			b2i(d.Present), d.Missing, b2i(d.Unlisted), ts(d.FirstSeen), ts(d.LastSeen)); err != nil {
			return nil, fmt.Errorf("store: device %s: %w", d.ID, err)
		}
	}
	// Gone devices stay in the state (and keep their history); one dropped from
	// it on purpose, a deleted guest, app or UniFi device (decisions 0048, 0124, 0128), is removed.
	if err := s.dropDevices(ctx, tx, known); err != nil {
		return nil, err
	}
	if err := saveRemovedMACs(ctx, tx, next.Removed); err != nil {
		return nil, err
	}

	ifs := map[string]bool{}
	for i := range next.Interfaces {
		x := &next.Interfaces[i]
		id := InterfaceID(x)
		if ifs[id] || !known[x.DeviceID] || x.Source == model.SourceManual || manualIDs[x.DeviceID] {
			continue
		}
		ifs[id] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO interface (id, device_id, name, label, aliases, mac, kind,
			port_index, speed_mbps, oper_up, poe_watts, native_vlan, tagged_vlans, vlan_all, bond_parent, bridge, lacp_partner,
			lacp_partner_port, dom, source) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET
			label = CASE WHEN EXISTS (SELECT 1 FROM json_each(interface.manual_fields) WHERE value = 'label') THEN interface.label ELSE excluded.label END,
			aliases = excluded.aliases, mac = excluded.mac, kind = excluded.kind, port_index = excluded.port_index,
			speed_mbps = excluded.speed_mbps, oper_up = excluded.oper_up, poe_watts = excluded.poe_watts,
			native_vlan = excluded.native_vlan, tagged_vlans = excluded.tagged_vlans, vlan_all = excluded.vlan_all,
			bond_parent = excluded.bond_parent,
			bridge = excluded.bridge, lacp_partner = excluded.lacp_partner, lacp_partner_port = excluded.lacp_partner_port,
			dom = excluded.dom, source = excluded.source,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			WHERE interface.label IS NOT excluded.label OR interface.aliases IS NOT excluded.aliases
			   OR interface.mac IS NOT excluded.mac OR interface.kind IS NOT excluded.kind
			   OR interface.port_index IS NOT excluded.port_index OR interface.speed_mbps IS NOT excluded.speed_mbps
			   OR interface.oper_up IS NOT excluded.oper_up OR interface.poe_watts IS NOT excluded.poe_watts
			   OR interface.native_vlan IS NOT excluded.native_vlan OR interface.tagged_vlans IS NOT excluded.tagged_vlans
			   OR interface.vlan_all IS NOT excluded.vlan_all
			   OR interface.bond_parent IS NOT excluded.bond_parent OR interface.bridge IS NOT excluded.bridge
			   OR interface.lacp_partner IS NOT excluded.lacp_partner OR interface.lacp_partner_port IS NOT excluded.lacp_partner_port
			   OR interface.dom IS NOT excluded.dom OR interface.source IS NOT excluded.source`,
			id, x.DeviceID, x.Name, x.Label, js(x.Aliases), x.MAC, string(x.Kind), x.PortIndex, x.SpeedMbps,
			b2i(x.OperUp), x.PoEWatts, x.NativeVLAN, js(x.TaggedVLANs), b2i(x.VLANAll), x.BondParent, x.Bridge, x.LACPPartner,
			x.LACPPartnerPort, jsOrNull(x.DOM), x.Source); err != nil {
			return nil, fmt.Errorf("store: interface %s: %w", id, err)
		}
	}
	if err := deleteMissing(ctx, tx, "interface", ifs); err != nil {
		return nil, err
	}

	addrs := map[string]bool{}
	for i := range next.Addresses {
		a := &next.Addresses[i]
		id := addressID(a)
		if addrs[id] || !known[a.DeviceID] {
			continue
		}
		addrs[id] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO address (id, device_id, interface, ip, prefix_len, vlan, source)
			VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO UPDATE SET prefix_len = excluded.prefix_len,
			vlan = excluded.vlan, source = excluded.source, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			WHERE address.prefix_len IS NOT excluded.prefix_len OR address.vlan IS NOT excluded.vlan
			   OR address.source IS NOT excluded.source`,
			id, a.DeviceID, a.Interface, a.IP, a.PrefixLen, a.VLAN, a.Source); err != nil {
			return nil, fmt.Errorf("store: address %s: %w", id, err)
		}
	}
	if err := deleteMissing(ctx, tx, "address", addrs); err != nil {
		return nil, err
	}

	// Service hints: small, rewritten whole.
	if _, err := tx.ExecContext(ctx, `DELETE FROM service_hint`); err != nil {
		return nil, fmt.Errorf("store: service hints: %w", err)
	}
	for _, v := range next.Services {
		if !known[v.DeviceID] || v.Port <= 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO service_hint (device_id, port, protocol, url, addr, inner_port, source)
			VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, v.DeviceID, v.Port, v.Protocol, v.URL, v.Addr, v.Inner, v.Source); err != nil {
			return nil, fmt.Errorf("store: service hint: %w", err)
		}
	}

	// Routes (M11): small, rewritten whole.
	if _, err := tx.ExecContext(ctx, `DELETE FROM route`); err != nil {
		return nil, fmt.Errorf("store: routes: %w", err)
	}
	for _, r := range next.Routes {
		var dev any
		if r.DeviceID != "" && known[r.DeviceID] {
			dev = r.DeviceID
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO route (source, proxy, name, host, path, port, protocol, backend, login, tls, enabled, device_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, r.Source, r.Proxy, r.Name, r.Host, r.Path, r.Port, r.Protocol, r.Backend, r.Login,
			b2i(r.TLS), b2i(r.Enabled), dev); err != nil {
			return nil, fmt.Errorf("store: route: %w", err)
		}
	}

	// Routers (M13): one row per source, rewritten whole.
	if _, err := tx.ExecContext(ctx, `DELETE FROM router`); err != nil {
		return nil, fmt.Errorf("store: routers: %w", err)
	}
	for _, r := range next.Routers {
		var dev any
		if r.DeviceID != "" && known[r.DeviceID] {
			dev = r.DeviceID
		}
		var upnp any
		if r.UPnP != nil {
			upnp = js(r.UPnP)
		}
		servers := r.VPNServers
		if servers == nil {
			servers = []model.VPNServer{}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO router (source, kind, device_id, networks, leases, forwards, peers, missing,
			vpn_servers, upnp) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, r.Source, r.Kind, dev,
			js(r.Networks), js(r.Leases), js(r.Forwards), js(r.Peers), js(r.Missing), js(servers), upnp); err != nil {
			return nil, fmt.Errorf("store: router: %w", err)
		}
	}

	// DNS / DHCP servers (M15): one row per source, rewritten whole.
	if _, err := tx.ExecContext(ctx, `DELETE FROM dns_server`); err != nil {
		return nil, fmt.Errorf("store: dns servers: %w", err)
	}
	for _, x := range next.DNS {
		var dev any
		if x.DeviceID != "" && known[x.DeviceID] {
			dev = x.DeviceID
		}
		data := x
		data.DeviceID, data.Source, data.Kind = "", "", ""
		if _, err := tx.ExecContext(ctx, `INSERT INTO dns_server (source, kind, device_id, data) VALUES (?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, x.Source, x.Kind, dev, js(data)); err != nil {
			return nil, fmt.Errorf("store: dns server: %w", err)
		}
	}

	lks := map[string]bool{}
	for i := range next.Links {
		l := &next.Links[i]
		if lks[l.ID] || !known[l.A.DeviceID] || !known[l.B.DeviceID] || l.Source == model.LinkManual {
			continue
		}
		lks[l.ID] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO link (id, a_device_id, a_interface, a_bond, b_device_id,
			b_interface, b_bond, source, confidence, evidence, sources, status, missing_cycles, first_seen, last_seen)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO UPDATE SET
			a_device_id = excluded.a_device_id, a_interface = excluded.a_interface, a_bond = excluded.a_bond,
			b_device_id = excluded.b_device_id, b_interface = excluded.b_interface, b_bond = excluded.b_bond,
			source = excluded.source, confidence = excluded.confidence, evidence = excluded.evidence,
			sources = excluded.sources, status = excluded.status, missing_cycles = excluded.missing_cycles,
			first_seen = excluded.first_seen, last_seen = excluded.last_seen,
			updated_at = CASE WHEN link.status IS NOT excluded.status OR link.source IS NOT excluded.source
			    OR link.confidence IS NOT excluded.confidence THEN strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			    ELSE link.updated_at END`,
			l.ID, l.A.DeviceID, l.A.Interface, l.A.Bond, l.B.DeviceID, l.B.Interface, l.B.Bond, string(l.Source),
			l.Confidence, js(l.Evidence), js(l.Sources), l.Status, l.Missing, ts(l.FirstSeen), ts(l.LastSeen)); err != nil {
			return nil, fmt.Errorf("store: link %s: %w", l.ID, err)
		}
	}
	if err := deleteMissing(ctx, tx, "link", lks); err != nil {
		return nil, err
	}
	if err := saveHealth(ctx, tx, next.Health, known); err != nil {
		return nil, err
	}
	if err := saveStorageDays(ctx, tx, next, known); err != nil {
		return nil, err
	}
	if err := saveSuggestions(ctx, tx, next.Suggestions, known); err != nil {
		return nil, err
	}

	// Exposures (M17): small, rewritten whole.
	if _, err := tx.ExecContext(ctx, `DELETE FROM exposure`); err != nil {
		return nil, fmt.Errorf("store: exposures: %w", err)
	}
	for _, x := range next.Exposures {
		if _, err := tx.ExecContext(ctx, `INSERT INTO exposure (key, kind, source, label, since, last_seen, missing_cycles)
			VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, x.Key, x.Kind, x.Source, x.Label, ts(x.Since),
			ts(x.LastSeen), x.Missing); err != nil {
			return nil, fmt.Errorf("store: exposure: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM exposure_source`); err != nil {
		return nil, fmt.Errorf("store: exposure sources: %w", err)
	}
	for _, src := range next.ExposureSources {
		if _, err := tx.ExecContext(ctx, `INSERT INTO exposure_source (source) VALUES (?) ON CONFLICT DO NOTHING`, src); err != nil {
			return nil, fmt.Errorf("store: exposure source: %w", err)
		}
	}

	// Backups (M18): one row per system, rewritten whole.
	if _, err := tx.ExecContext(ctx, `DELETE FROM backup_info`); err != nil {
		return nil, fmt.Errorf("store: backups: %w", err)
	}
	for _, b := range next.Backups {
		if _, err := tx.ExecContext(ctx, `INSERT INTO backup_info (key, source, data) VALUES (?, ?, ?)
			ON CONFLICT DO NOTHING`, b.Key(), b.Source, js(b)); err != nil {
			return nil, fmt.Errorf("store: backup: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM backup_state`); err != nil {
		return nil, fmt.Errorf("store: backup states: %w", err)
	}
	for _, x := range next.BackupStates {
		if _, err := tx.ExecContext(ctx, `INSERT INTO backup_state (key, status, since, first_seen) VALUES (?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, x.Key, x.Status, ts(x.Since), ts(x.FirstSeen)); err != nil {
			return nil, fmt.Errorf("store: backup state: %w", err)
		}
	}

	// NAS storage areas (decision 0046): small, rewritten whole.
	if _, err := tx.ExecContext(ctx, `DELETE FROM storage_area`); err != nil {
		return nil, fmt.Errorf("store: storage: %w", err)
	}
	for _, a := range next.Storage {
		if _, err := tx.ExecContext(ctx, `INSERT INTO storage_area (key, source, data) VALUES (?, ?, ?)
			ON CONFLICT DO NOTHING`, a.Key(), a.Source, js(a)); err != nil {
			return nil, fmt.Errorf("store: storage area: %w", err)
		}
	}

	// Updates and versions (M19): small, rewritten whole.
	if _, err := tx.ExecContext(ctx, `DELETE FROM update_info`); err != nil {
		return nil, fmt.Errorf("store: updates: %w", err)
	}
	for _, u := range next.Updates {
		if _, err := tx.ExecContext(ctx, `INSERT INTO update_info (key, source, data) VALUES (?, ?, ?)
			ON CONFLICT DO NOTHING`, u.Key(), u.Source, js(u)); err != nil {
			return nil, fmt.Errorf("store: update: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM version_state`); err != nil {
		return nil, fmt.Errorf("store: versions: %w", err)
	}
	for _, v := range next.Versions {
		if _, err := tx.ExecContext(ctx, `INSERT INTO version_state (key, device_id, kind, name, version, digest, since)
			VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, v.Key, v.DeviceID, v.Kind, v.Name, v.Version, v.Digest,
			ts(v.Since)); err != nil {
			return nil, fmt.Errorf("store: version: %w", err)
		}
	}

	// Power (M21): readings, rewritten whole; fresh ones added to the rollups.
	if err := savePower(ctx, tx, next); err != nil {
		return nil, err
	}
	// Wi-Fi (M23): access points' radios and clients, rewritten whole.
	if err := saveUsage(ctx, tx, next); err != nil {
		return nil, err
	}
	if err := saveWiFi(ctx, tx, next); err != nil {
		return nil, err
	}
	if err := saveClusters(ctx, tx, next); err != nil {
		return nil, err
	}
	if err := saveBlockers(ctx, tx, next); err != nil {
		return nil, err
	}
	if err := savePrivateNets(ctx, tx, next); err != nil {
		return nil, err
	}

	// Configs (M20): the latest of each, and every new version.
	if err := saveConfigs(ctx, tx, next); err != nil {
		return nil, err
	}

	// IP conflicts (M16): small, rewritten whole.
	if _, err := tx.ExecContext(ctx, `DELETE FROM ip_conflict`); err != nil {
		return nil, fmt.Errorf("store: ip conflicts: %w", err)
	}
	for _, c := range next.Conflicts {
		if _, err := tx.ExecContext(ctx, `INSERT INTO ip_conflict (ip, device_ids, since, last_seen, missing_cycles)
			VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, c.IP, js(c.DeviceIDs), ts(c.Since), ts(c.LastSeen),
			c.Missing); err != nil {
			return nil, fmt.Errorf("store: ip conflict: %w", err)
		}
	}

	out, err := insertEvents(ctx, tx, events)
	if err != nil {
		return nil, err
	}

	for _, r := range runs {
		var errText any
		if r.Error != "" {
			errText = r.Error
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO collector_run (collector, started_at, finished_at, ok, error, counts)
			VALUES (?, ?, ?, ?, ?, ?)`, r.Collector, ts(r.Started), ts(r.Finished), b2i(r.OK), errText,
			jsOrNull(r.Counts)); err != nil {
			return nil, fmt.Errorf("store: collector_run: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: commit: %w", err)
	}
	return out, nil
}

// deleteMissing removes rows of table whose id is not in keep.
func deleteMissing(ctx context.Context, tx *sql.Tx, table string, keep map[string]bool) error {
	drop, err := missingIDs(ctx, tx, table, keep)
	if err != nil {
		return err
	}
	for _, id := range drop {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE id = ?", id); err != nil { //nolint:gosec // constant table
			return fmt.Errorf("store: delete %s %s: %w", table, id, err)
		}
	}
	return nil
}

// SetManualFields locks (or, with an empty list, unlocks) device fields
// against discovery. Used by manual edits (M3 PUT /api/devices/{id}).
func (s *Store) SetManualFields(ctx context.Context, deviceID string, fields []string) error {
	for _, f := range fields {
		if !slices.Contains(lockable, f) {
			return fmt.Errorf("store: field %q can't be locked", f)
		}
	}
	res, err := s.db.ExecContext(ctx, `UPDATE device SET manual_fields = ?,
		updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, js(fields), deviceID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// MaxDeviceName is the longest name a user can give a device, in characters.
const MaxDeviceName = 100

// RenameDevice gives a device the user's name and locks it against discovery.
// "", or the name its source reports, takes the source's name back and unlocks
// it (decision 0142).
func (s *Store) RenameDevice(ctx context.Context, id, name string) error {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > MaxDeviceName || strings.ContainsFunc(name, unicode.IsControl) {
		return invalid("name: at most %d characters, on one line", MaxDeviceName)
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var source, reported, manual string
		err := tx.QueryRowContext(ctx, `SELECT source, reported_name, manual_fields FROM device WHERE id = ?`, id).
			Scan(&source, &reported, &manual)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("store: rename device: %w", err)
		}
		var locked []string
		_ = json.Unmarshal([]byte(manual), &locked)
		if source == model.SourceManual {
			if name == "" {
				return invalid("name: required for a device added by hand")
			}
		} else {
			locked = slices.DeleteFunc(locked, func(f string) bool { return f == "name" })
			if name == "" || name == reported {
				name = reported
			} else {
				locked = append(locked, "name")
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE device SET name = ?, manual_fields = ?,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, name, js(locked), id); err != nil {
			return fmt.Errorf("store: rename device: %w", err)
		}
		return nil
	})
}

// RetypeKinds are the kinds a user can say a discovered device is: those of a
// device added by hand, without the switch that no source can see.
var RetypeKinds = slices.DeleteFunc(slices.Clone(ManualKinds), func(k model.DeviceKind) bool { return k == model.KindUnmanaged })

// SetDeviceKind says what kind of device a discovered one is and locks that
// against discovery. "", or the kind its source reports, takes the source's
// back and unlocks it (decision 0209).
func (s *Store) SetDeviceKind(ctx context.Context, id string, kind model.DeviceKind) error {
	if kind != "" && !slices.Contains(RetypeKinds, kind) {
		return invalid("kind: one of %v", RetypeKinds)
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var source, guest, manual string
		var reported model.DeviceKind
		err := tx.QueryRowContext(ctx, `SELECT source, guest_kind, reported_kind, manual_fields FROM device WHERE id = ?`, id).
			Scan(&source, &guest, &reported, &manual)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return fmt.Errorf("store: change a device's type: %w", err)
		case source == model.SourceManual:
			return invalid("kind: this device was added by hand: edit it instead")
		case guest != "":
			return invalid("kind: this is a %s: its host says so", guest)
		}
		var locked []string
		_ = json.Unmarshal([]byte(manual), &locked)
		locked = slices.DeleteFunc(locked, func(f string) bool { return f == "kind" })
		if kind == "" || kind == reported {
			kind = reported
		} else {
			locked = append(locked, "kind")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE device SET kind = ?, manual_fields = ?,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, string(kind), js(locked), id); err != nil {
			return fmt.Errorf("store: change a device's type: %w", err)
		}
		// What the network hangs on can't be fine when it's off (decision 0190).
		if !diff.CanBeOff(&model.Device{Kind: kind}) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM guest_fine_off WHERE device_id = ?`, id); err != nil {
				return fmt.Errorf("store: change a device's type: %w", err)
			}
		}
		return nil
	})
}

// ErrNotFound is returned when a row doesn't exist.
var ErrNotFound = errors.New("store: not found")

// EventQuery filters Events.
type EventQuery struct {
	Limit    int   // default 100
	BeforeID int64 // page backwards: only events with id < BeforeID
	AfterID  int64 // only events with id > AfterID
	DeviceID string
	Kinds    []string
	Subject  string // exact subject ("version:os:<device>")
	// DeviceIDs matches any of several devices (a host and its guests); Since
	// keeps events after that time (M29).
	DeviceIDs []string
	Since     time.Time
}

// EventCount is how often one kind of event happened, by device, and by
// subject for health items.
type EventCount struct {
	Kind     model.EventKind
	DeviceID string
	Subject  string // "" unless "health:…"
	N        int
}

// EventCounts counts the events since a time (decision 0122).
func (s *Store) EventCounts(ctx context.Context, since time.Time) ([]EventCount, error) {
	var out []EventCount
	err := s.each(ctx, "event counts", `SELECT kind, COALESCE(device_id,''),
			CASE WHEN subject LIKE 'health:%' THEN subject ELSE '' END, count(*)
		FROM event WHERE ts > ? GROUP BY 1, 2, 3`, func(rows *sql.Rows) error {
		var c EventCount
		var kind string
		if err := rows.Scan(&kind, &c.DeviceID, &c.Subject, &c.N); err != nil {
			return err
		}
		c.Kind = model.EventKind(kind)
		out = append(out, c)
		return nil
	}, ts(since))
	return out, err
}

// Events returns events, newest first.
func (s *Store) Events(ctx context.Context, q EventQuery) ([]model.Event, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 100
	}
	where, args := []string{"1=1"}, []any{}
	if q.BeforeID > 0 {
		where, args = append(where, "id < ?"), append(args, q.BeforeID)
	}
	if q.AfterID > 0 {
		where, args = append(where, "id > ?"), append(args, q.AfterID)
	}
	if q.DeviceID != "" {
		where, args = append(where, "device_id = ?"), append(args, q.DeviceID)
	}
	if q.Subject != "" {
		where, args = append(where, "subject = ?"), append(args, q.Subject)
	}
	if len(q.DeviceIDs) > 0 {
		where = append(where, "device_id IN ("+strings.TrimSuffix(strings.Repeat("?, ", len(q.DeviceIDs)), ", ")+")")
		for _, d := range q.DeviceIDs {
			args = append(args, d)
		}
	}
	if !q.Since.IsZero() {
		where, args = append(where, "ts > ?"), append(args, ts(q.Since))
	}
	if len(q.Kinds) > 0 {
		where = append(where, "kind IN ("+strings.TrimSuffix(strings.Repeat("?, ", len(q.Kinds)), ", ")+")")
		for _, k := range q.Kinds {
			args = append(args, k)
		}
	}
	args = append(args, q.Limit)
	q2 := `SELECT id, ts, kind, COALESCE(device_id,''), COALESCE(link_id,''), COALESCE(CAST(service_id AS TEXT),''), subject, summary,
		COALESCE(before,''), COALESCE(after,'') FROM event WHERE ` + strings.Join(where, " AND ") + ` ORDER BY id DESC LIMIT ?`
	var out []model.Event
	err := s.each(ctx, "events", q2, func(rows *sql.Rows) error {
		var e model.Event
		var t, kind, before, after string
		if err := rows.Scan(&e.ID, &t, &kind, &e.DeviceID, &e.LinkID, &e.ServiceID, &e.Subject, &e.Summary, &before, &after); err != nil {
			return err
		}
		e.TS, e.Kind = parseTS(t), model.EventKind(kind)
		if before != "" {
			_ = json.Unmarshal([]byte(before), &e.Before)
		}
		if after != "" {
			_ = json.Unmarshal([]byte(after), &e.After)
		}
		out = append(out, e)
		return nil
	}, args...)
	return out, err
}

// LastRuns returns the most recent collector_run per collector. The table keeps every run, so each collector's last one
// is looked up in the index instead of grouping them all.
func (s *Store) LastRuns(ctx context.Context) ([]Run, error) {
	var out []Run
	err := s.each(ctx, "collector runs", `WITH RECURSIVE k(name) AS (
			SELECT min(collector) FROM collector_run
			UNION ALL
			SELECT (SELECT min(collector) FROM collector_run WHERE collector > k.name) FROM k WHERE k.name IS NOT NULL)
		SELECT r.collector, r.started_at, COALESCE(r.finished_at,''), r.ok, COALESCE(r.error,''), COALESCE(r.counts,''),
			CASE WHEN r.ok = 0 THEN COALESCE((SELECT CASE WHEN p.ok = 0 THEN p.started_at END FROM collector_run p
				WHERE p.collector = r.collector AND p.started_at < r.started_at
				ORDER BY p.started_at DESC LIMIT 1), '') ELSE '' END
		FROM k JOIN collector_run r ON r.id = (SELECT id FROM collector_run WHERE collector = k.name
			ORDER BY started_at DESC, id DESC LIMIT 1)
		ORDER BY r.collector`, func(rows *sql.Rows) error {
		var r Run
		var start, fin, counts, silent string
		var ok int
		if err := rows.Scan(&r.Collector, &start, &fin, &ok, &r.Error, &counts, &silent); err != nil {
			return err
		}
		r.Started, r.Finished, r.OK = parseTS(start), parseTS(fin), ok == 1
		if silent != "" {
			r.SilentFrom = parseTS(silent)
		}
		if counts != "" {
			_ = json.Unmarshal([]byte(counts), &r.Counts)
		}
		out = append(out, r)
		return nil
	})
	return out, err
}

// installJSON is how a guest was put there as stored ("" for not known).
func installJSON(in *model.Install) string {
	if in == nil {
		return ""
	}
	return js(in)
}

// labelsJSON is a container's homepage.* labels as stored ("{}" for none).
func labelsJSON(m map[string]string) string {
	if len(m) == 0 {
		return "{}"
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}
