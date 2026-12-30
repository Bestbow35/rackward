package api

import (
	"context"
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

type withAreas struct {
	*store.Store
	areas []model.StorageArea
}

func (w withAreas) StorageAreas(context.Context) ([]model.StorageArea, error) { return w.areas, nil }

func TestDeviceShares(t *testing.T) {
	st, next := labStore(t)
	id := next.Health[0].DeviceID
	area := func(kind, name, in string, used, free int64) model.StorageArea {
		return model.StorageArea{DeviceID: id, Source: "nas", Kind: kind, Name: name, In: in, Used: used, Available: free}
	}
	unsized := area(model.AreaShare, "plain", "array", 0, 0)
	unsized.Unsized = true
	data := withAreas{st, []model.StorageArea{
		area(model.AreaVolume, "DataVol1", "", 60, 40),
		area(model.AreaVolume, "DataVol2", "", 100, 0),
		area(model.AreaShare, "media", "DataVol1", 50, 40),
		area(model.AreaShare, "backup", "DataVol2", 100, 0),
		unsized,
		{DeviceID: "another", Source: "nas", Kind: model.AreaShare, Name: "elsewhere"},
	}}
	srv := apiServer(t, Deps{Data: data, Auth: AuthConfig{Mode: AuthNone}})
	_, body := do(t, nil, "GET", srv.URL+"/api/devices/"+id, "")
	det := decode[DeviceDetail](t, body)
	got := det.Shares
	if v := det.Volumes; len(v) != 2 || v[0].Name != "DataVol1" || *v[0].Used != 60 || *v[0].Free != 40 || *v[1].Free != 0 {
		t.Errorf("volumes %+v", v)
	}
	if len(got) != 3 || got[0].Name != "media" || got[1].Name != "backup" || got[2].Name != "plain" {
		t.Fatalf("shares %+v", got)
	}
	if *got[0].Used != 50 || *got[0].Free != 40 || got[1].Free == nil || *got[1].Free != 0 || got[2].Used != nil || got[2].Free != nil {
		t.Errorf("sizes %+v", got)
	}
}
