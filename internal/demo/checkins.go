package demo

import (
	"context"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// CheckInStore is what SeedCheckIns writes through (the store).
type CheckInStore interface {
	LoadState(ctx context.Context) (*diff.State, error)
	CheckIns(ctx context.Context) ([]model.CheckIn, error)
	CreateCheckIn(ctx context.Context, in store.CheckInInput, hash, by string, now time.Time) (int64, error)
	RecordCheckIn(ctx context.Context, hash, status string, code int, now time.Time, tell func(was model.CheckIn) *model.Event) ([]model.Event, error)
	SaveRestoreTest(ctx context.Context, key, tested, note, by string, now time.Time) error
}

// SeedCheckIns writes two scripts with a check-in link (decision 0157) and one
// tried restore, once on a fresh demo database: a weekly script that called
// this morning, and a daily one that went silent.
func SeedCheckIns(ctx context.Context, st CheckInStore, now time.Time) error {
	if list, err := st.CheckIns(ctx); err != nil || len(list) > 0 {
		return err
	}
	state, err := st.LoadState(ctx)
	if err != nil {
		return err
	}
	const day = 24 * 60
	for _, x := range []struct {
		name, device string
		every, late  int
		ago          time.Duration
	}{
		{"Certificates to the NAS", "proxy-01", 7 * day, day, 5 * time.Hour},
		{"Photos to the USB disk", "", day, 180, 76 * time.Hour},
	} {
		in := store.CheckInInput{Name: x.name, EveryMin: x.every, LateMin: x.late}
		for i := range state.Devices {
			if x.device != "" && state.Devices[i].Name == x.device {
				in.DeviceID = state.Devices[i].ID
			}
		}
		hash := "demo:" + x.name // no secret has this hash: nobody can call it
		if _, err := st.CreateCheckIn(ctx, in, hash, "", now.Add(-30*24*time.Hour)); err != nil {
			return err
		}
		if _, err := st.RecordCheckIn(ctx, hash, model.BackupOK, 0, now.Add(-x.ago), func(model.CheckIn) *model.Event { return nil }); err != nil {
			return err
		}
	}
	return st.SaveRestoreTest(ctx, "demo-truenas|truenas", now.Local().AddDate(0, 0, -40).Format(time.DateOnly),
		"One photo album from the bucket, 4 minutes", "", now)
}
