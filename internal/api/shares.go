package api

import (
	"cmp"
	"context"
	"slices"

	"github.com/Bestbow35/rackward/internal/model"
)

// FolderDTO is one shared folder or dataset of a NAS. Sizes are in bytes and
// left out when the NAS doesn't say them.
type FolderDTO struct {
	Name string `json:"name"`
	// In is the volume, array or pool it is on, when known. Shares on one
	// volume share its free space.
	In     string `json:"in,omitempty"`
	Source string `json:"source"`
	Used   *int64 `json:"used,omitempty"`
	Free   *int64 `json:"free,omitempty"`
}

type storageData interface {
	StorageAreas(ctx context.Context) ([]model.StorageArea, error)
}

// shares lists a device's shared folders and datasets, by where they are and
// name, and the volumes, arrays and pools they are on. A failure leaves them
// out.
func (s *server) shares(ctx context.Context, device string) (folders, volumes []FolderDTO) {
	data, ok := s.data.(storageData)
	if !ok {
		return nil, nil
	}
	areas, err := data.StorageAreas(ctx)
	if err != nil {
		s.log.Warn("api: device shares", "err", err)
		return nil, nil
	}
	// Volumes, arrays and pools with no room left: a share on one has 0 free,
	// which is otherwise how "not said" looks.
	full := map[string]bool{}
	for _, a := range areas {
		if a.DeviceID == device && a.Holder() && !a.Unsized && a.Available == 0 {
			full[a.Source+"|"+a.Name] = true
		}
	}
	on := map[string]bool{}
	for _, a := range areas {
		if a.DeviceID != device || (a.Kind != model.AreaShare && a.Kind != model.AreaDataset) {
			continue
		}
		x := FolderDTO{Name: a.Name, In: a.In, Source: a.Source}
		if !a.Unsized {
			x.Used = &a.Used
		}
		if a.Available > 0 || a.Kind == model.AreaDataset || full[a.Source+"|"+a.In] {
			x.Free = &a.Available
		}
		folders = append(folders, x)
		on[a.Source+"|"+a.In] = true
	}
	for _, a := range areas {
		if a.DeviceID == device && a.Holder() && !a.Unsized && on[a.Source+"|"+a.Name] {
			volumes = append(volumes, FolderDTO{Name: a.Name, Source: a.Source, Used: &a.Used, Free: &a.Available})
		}
	}
	slices.SortStableFunc(folders, func(a, b FolderDTO) int { return cmp.Or(cmp.Compare(a.In, b.In), cmp.Compare(a.Name, b.Name)) })
	return folders, volumes
}
