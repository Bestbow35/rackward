package demo

import (
	"context"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/store"
)

// Address records for the demo (decision 0199), seeded once on a fresh demo
// database: what a user would write down. Invented, like the rest of the demo.

// IPRecordSeed is one record; Device "" = no device.
type IPRecordSeed struct {
	IP, Name, Description, Contact, Status, Device string
}

// IPRecords for the demo lab: addresses nothing discovers, one kept for
// later, descriptions of discovered ones, and two that don't agree with the
// network (decision 0206): access points that changed places, and a planned
// device that is there now.
var IPRecords = []IPRecordSeed{
	{IP: "10.10.0.15", Name: "proxy-vip", Description: "Shared address of the reverse proxies"},
	{IP: "10.10.0.21", Name: "nas-02", Status: store.IPPlanned, Description: "Replaces nas-01 in spring"},
	{IP: "10.10.0.31", Name: "ups-01 (3 kVA)", Description: "Network card of the UPS. Set on the card itself"},
	{IP: "10.10.30.40", Name: "heat-ctl-01", Description: "Heating controller. No API, don't scan it", Contact: "Heating company"},
	{IP: "10.10.0.1", Device: "gw-01", Description: "Internet gateway and firewall"},
	{IP: "10.10.0.2", Device: "sw-core-01", Description: "Core switch, all VLANs"},
	{IP: "10.10.0.10", Device: "pve-01", Description: "Main Proxmox host"},
	{IP: "10.10.0.20", Device: "nas-01", Description: "Media and backups"},
	{IP: "10.10.20.31", Device: "Office printer", Description: "Reserved in DHCP, the drivers use this address"},
	{IP: "10.10.0.8", Device: "ap-lounge-01", Description: "Access point in the living room"},
	{IP: "10.10.30.25", Name: "Door hub", Device: "door-hub-01", Status: store.IPPlanned, Description: "Opens the front door"},
	{IP: "10.10.1.11", Device: "dns-01", Description: "DNS for the whole house: change with care"},
}

// SubnetNames for the demo lab: one its DHCP server calls "dhcp".
var SubnetNames = map[string]string{"10.10.20.0/24": "Clients"}

// IPRecordStore is what SeedIPRecords writes through (the store).
type IPRecordStore interface {
	LoadState(ctx context.Context) (*diff.State, error)
	IPRecords(ctx context.Context) ([]store.IPRecord, error)
	AddIPRecord(ctx context.Context, in store.IPRecordInput, by string, now time.Time) (int64, error)
	NameSubnet(ctx context.Context, cidr, name, by string, now time.Time) error
}

// SeedIPRecords writes IPRecords and SubnetNames once, on a demo database that has none yet,
// after the first cycle (it needs the devices' IDs).
func SeedIPRecords(ctx context.Context, st IPRecordStore, now time.Time) error {
	if list, err := st.IPRecords(ctx); err != nil || len(list) > 0 {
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
	for _, r := range IPRecords {
		if r.Device != "" && id[r.Device] == "" {
			continue
		}
		in := store.IPRecordInput{IP: r.IP, Name: r.Name, Description: r.Description, Contact: r.Contact, Status: r.Status, DeviceID: id[r.Device]}
		if _, err := st.AddIPRecord(ctx, in, "demo", now); err != nil {
			return err
		}
	}
	for cidr, name := range SubnetNames {
		if err := st.NameSubnet(ctx, cidr, name, "demo", now); err != nil {
			return err
		}
	}
	return nil
}
