package widgets

import "sort"

// arrQueue is the download queue of Sonarr or Radarr as a list: downloading
// first, then the most done (Homepage's queue/details order). itemsDoc is the
// series or movie list that names each entry by itemKey.
func arrQueue(itemsDoc, itemKey string) func(Docs, *Conf) (any, error) {
	return func(d Docs, _ *Conf) (any, error) {
		q, err := list(d, "queue/details", "")
		if err != nil {
			return nil, err
		}
		titles := map[float64]string{}
		if items, err := list(d, itemsDoc, ""); err == nil {
			for _, m := range objs(items) {
				if id, ok := num(m["id"]); ok {
					titles[id] = str(m, "title")
				}
			}
		}
		type entry struct {
			item Item
			down bool
			left float64
		}
		var es []entry
		for _, m := range objs(q) {
			size, _ := num(m["size"])
			left, _ := num(m["sizeleft"])
			title := ""
			if ep, ok := m["episode"].(map[string]any); ok {
				title = str(ep, "title")
			}
			if id, ok := num(m[itemKey]); ok && titles[id] != "" {
				if title != "" {
					title = titles[id] + " · " + title
				} else {
					title = titles[id]
				}
			}
			if title == "" {
				title = str(m, "title")
			}
			if title == "" {
				title = "Unknown"
			}
			status := str(m, "status")
			if status == "" {
				status = str(m, "trackedDownloadState")
			}
			it := Item{Title: title, Sub: status}
			frac := 1.0
			if size > 0 {
				frac = left / size
				p := (1 - frac) * 100
				it.Progress = &p
			}
			if tl := str(m, "timeleft"); tl != "" {
				it.Sub += " · " + tl
			}
			es = append(es, entry{item: it, down: status == "downloading", left: frac})
		}
		sort.SliceStable(es, func(i, j int) bool {
			if es[i].down != es[j].down {
				return es[i].down
			}
			return es[i].left < es[j].left
		})
		out := make([]Item, 0, len(es))
		for _, e := range es {
			out = append(out, e.item)
		}
		return out, nil
	}
}
