package demo

import (
	"context"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/store"
)

// Assets for the demo (M24, decision 0039), seeded once on a fresh demo
// database: what a user would type in. Dates are relative to the start, so a
// warranty always ends soon (warranty_ending) and one has ended. Invented,
// like the rest of the demo.

// AssetSeed is one asset; Device "" = not an inventory device. Days are
// relative to the day of seeding (negative = in the past); 0 = not set.
type AssetSeed struct {
	Device, Name, Status, Vendor, Model, Seller, Location, Bin string
	Quantity                                                   int
	Cents                                                      int64
	BoughtDays, WarrantyDays, EOLDays                          int
}

// Assets for the demo lab.
var Assets = []AssetSeed{
	{Device: "gw-01", Name: "gw-01", Seller: "Netshop", Cents: 32900, BoughtDays: -700, WarrantyDays: 30, Location: "Rack 01"},
	{Device: "sw-core-01", Name: "sw-core-01", Seller: "Netshop", Cents: 54900, BoughtDays: -1100, WarrantyDays: 17, EOLDays: 900},
	{Device: "sw-agg-01", Name: "sw-agg-01", Seller: "Netshop", Cents: 39900, BoughtDays: -400, WarrantyDays: 330},
	{Device: "sw-desk-01", Name: "sw-desk-01", Seller: "Electronics store", Cents: 2900, BoughtDays: -1500, WarrantyDays: -770, Location: "Office desk"},
	{Device: "pve-01", Name: "pve-01", Seller: "Refurb Servers Ltd", Cents: 129000, BoughtDays: -900, WarrantyDays: 195, EOLDays: 60},
	{Device: "nas-01", Name: "nas-01", Seller: "Refurb Servers Ltd", Cents: 159000, BoughtDays: -250, WarrantyDays: 845},
	{Device: "ap-hall-01", Name: "ap-hall-01", Seller: "Netshop", Cents: 17900, BoughtDays: -600, WarrantyDays: 130, Location: "Hall ceiling"},
	{Device: "ap-office-01", Name: "ap-office-01", Seller: "Netshop", Cents: 17900, BoughtDays: -60, WarrantyDays: 670, Location: "Office ceiling"},
	{Device: "ap-lounge-01", Name: "ap-lounge-01", Seller: "Netshop", Cents: 25900, BoughtDays: -820, WarrantyDays: 910, Location: "Living room"},
	{Device: "sw-access-01", Name: "sw-access-01", Seller: "Netshop", Cents: 19900, BoughtDays: -820, WarrantyDays: 910, Location: "Living room"},
	{Name: "ups-01 (3 kVA)", Vendor: "UPS Co", Model: "Line-Interactive 3000", Seller: "Power shop", Cents: 109000, BoughtDays: -1000,
		WarrantyDays: 95, Location: "Rack 01"},
	{Name: "SFP+ 10G SR module", Status: store.AssetSpare, Vendor: "Optics Inc", Model: "SFP-10G-SR", Seller: "Optics Inc", Quantity: 4,
		Cents: 1900, BoughtDays: -400, Location: "Closet", Bin: "Drawer A"},
	{Name: "16 TB NAS disk", Status: store.AssetSpare, Vendor: "Disk Co", Model: "NAS 16TB 7200", Seller: "Storage shop", Quantity: 1,
		Cents: 18900, BoughtDays: -250, WarrantyDays: 845, Location: "Closet", Bin: "Shelf 2"},
	{Name: "Cat6 patch cable 0.5 m", Status: store.AssetSpare, Quantity: 12, Cents: 250, BoughtDays: -300, Location: "Closet", Bin: "Drawer B"},
	{Name: "Old router", Status: store.AssetRetired, Vendor: "Router Co", Model: "AC1200", Cents: 8900, BoughtDays: -2600, WarrantyDays: -1870},
}

// AssetStore is what SeedAssets writes through (the store).
type AssetStore interface {
	LoadState(ctx context.Context) (*diff.State, error)
	Assets(ctx context.Context) ([]store.Asset, error)
	AddAsset(ctx context.Context, in store.AssetInput, by string, now time.Time) (int64, error)
}

// SeedAssets writes Assets once, on a demo database that has none yet, after
// the first cycle (it needs the devices' IDs).
func SeedAssets(ctx context.Context, st AssetStore, now time.Time) error {
	if list, err := st.Assets(ctx); err != nil || len(list) > 0 {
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
	day := func(n int) string {
		if n == 0 {
			return ""
		}
		return now.Local().AddDate(0, 0, n).Format(time.DateOnly)
	}
	for _, a := range Assets {
		in := store.AssetInput{Name: a.Name, Status: a.Status, Vendor: a.Vendor, Model: a.Model, Seller: a.Seller, Location: a.Location,
			Bin: a.Bin, Quantity: a.Quantity, Purchased: day(a.BoughtDays), WarrantyUntil: day(a.WarrantyDays), EOL: day(a.EOLDays)}
		if a.Cents > 0 {
			c := a.Cents
			in.PriceCents = &c
		}
		if a.Device != "" {
			if id[a.Device] == "" {
				continue
			}
			in.DeviceID = id[a.Device]
		}
		if _, err := st.AddAsset(ctx, in, "demo", now); err != nil {
			return err
		}
	}
	return nil
}
