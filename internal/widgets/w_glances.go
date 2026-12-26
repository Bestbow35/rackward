// Widget "glances", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/glances/widget.js, component.jsx and metrics/*.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine. Homepage shows one metric per widget with
// a chart; here every metric is a field of one widget, without the charts.

package widgets

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

// glancesDoc unwraps a list: Glances 5 answers {"data": [...], "_key": ...}
// where 3 and 4 answer the list itself.
func glancesDoc(v any) any {
	if m, ok := v.(map[string]any); ok {
		if a, ok := m["data"].([]any); ok {
			return a
		}
	}
	return v
}

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		v := defaultStr(conf.In("version"), "4")
		docs := Docs{}
		for _, n := range need {
			x, err := c.GetJSON(ctx, "/api/"+v+"/"+n, nil)
			var se *httpx.StatusError
			if errors.As(err, &se) && se.Code == http.StatusNotFound {
				return nil, fmt.Errorf("nothing at /api/%s/%s: set API version to the number your Glances version starts with", v, n)
			}
			if err != nil {
				return nil, err
			}
			docs[n] = glancesDoc(x)
		}
		return docs, nil
	})
	// item finds the entry of a plugin's list named by the input (Glances'
	// own "key" field says which field names it).
	item := func(d Docs, plugin, input string, c *Conf, keys ...string) (map[string]any, error) {
		name := c.In(input)
		if name == "" {
			return nil, fmt.Errorf("set the %s to show", input)
		}
		a, err := list(d, plugin, "")
		if err != nil {
			return nil, err
		}
		for _, m := range objs(a) {
			if k := str(m, "key"); k != "" && toString(m[k]) == name {
				return m, nil
			}
			for _, k := range keys {
				if toString(m[k]) == name {
					return m, nil
				}
			}
		}
		return nil, fmt.Errorf("%s %q not found", input, name)
	}
	rate := func(plugin, input string, keys []string, v3, v4 string, bits bool) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			m, err := item(d, plugin, input, c, keys...)
			if err != nil {
				return nil, err
			}
			k := v4
			if c.In("version") == "3" {
				k = v3
			}
			b, _ := num(m[k])
			t, _ := num(m["time_since_update"])
			if t <= 0 || c.In("version") == "5" { // 5 gives rates per second already
				t = 1
			}
			if bits {
				return b * 8 / t, nil
			}
			return b / t, nil
		}
	}
	fsItem := func(d Docs, c *Conf) (map[string]any, error) {
		return item(d, "fs", "fs", c, "mnt_point", "device_name")
	}
	ql, sys, mem := []string{"quicklook"}, []string{"system"}, []string{"mem"}
	register(&Def{
		Slug: "glances", Info: true, Name: "Glances", Apps: []string{"glances"},
		Upstream: up("glances", "widget.js", "component.jsx", "metrics/*.jsx"),
		Auth:     Auth{Kind: AuthBasic, Optional: true},
		Inputs: []Input{userInput, passInput, versionInput("4", "3", "4", "5"),
			{Name: "network", Label: "Interface", Type: "text", Help: "For the network blocks, like eth0."},
			{Name: "disk", Label: "Disk", Type: "text", Help: "For the disk blocks, like sda."},
			{Name: "fs", Label: "Mount point", Type: "text", Help: "For the file system blocks, like /."},
			{Name: "sensor", Label: "Sensor", Type: "text", Help: "For the temperature block: the sensor's label, like Package id 0."},
			{Name: "gpu", Label: "GPU", Type: "text", Help: "For the GPU blocks: its ID, like nvidia0."}},
		Adapter: adapter,
		Fields: []Field{
			{Key: "cpu", Label: "CPU", Format: FPercent, Default: true, From: ql, Path: "cpu"},
			{Key: "mem", Label: "Memory", Format: FPercent, Default: true, From: ql, Path: "mem"},
			{Key: "swap", Label: "Swap", Format: FPercent, From: ql, Path: "swap"},
			{Key: "cpu_name", Label: "CPU model", Format: FText, From: ql, Path: "cpu_name"},
			{Key: "hostname", Label: "Host", Format: FText, From: sys, Path: "hostname"},
			{Key: "os", Label: "OS", Format: FText, From: sys, Value: func(d Docs, _ *Conf) (any, error) {
				return joinSub(toString(get(d, "system", "linux_distro")), toString(get(d, "system", "os_version"))), nil
			}},
			{Key: "mem_used", Label: "Memory used", Format: FBytes, From: mem, Path: "used"},
			{Key: "mem_total", Label: "Memory", Format: FBytes, From: mem, Path: "total"},
			{Key: "net_rx", Label: "Received", Format: FBitRate, From: []string{"network"},
				Value: rate("network", "network", []string{"interface_name"}, "rx", "bytes_recv", true)},
			{Key: "net_tx", Label: "Sent", Format: FBitRate, From: []string{"network"},
				Value: rate("network", "network", []string{"interface_name"}, "tx", "bytes_sent", true)},
			{Key: "disk_read", Label: "Read", Format: FByteRate, From: []string{"diskio"},
				Value: rate("diskio", "disk", []string{"disk_name"}, "read_bytes", "read_bytes", false)},
			{Key: "disk_write", Label: "Write", Format: FByteRate, From: []string{"diskio"},
				Value: rate("diskio", "disk", []string{"disk_name"}, "write_bytes", "write_bytes", false)},
			{Key: "fs_used", Label: "Disk used", Format: FPercent, From: []string{"fs"}, Value: func(d Docs, c *Conf) (any, error) {
				m, err := fsItem(d, c)
				if err != nil {
					return nil, err
				}
				size, _ := num(m["size"])
				free, _ := num(m["free"])
				return pct(size-free, size), nil
			}},
			{Key: "fs_free", Label: "Disk free", Format: FBytes, From: []string{"fs"}, Value: func(d Docs, c *Conf) (any, error) {
				m, err := fsItem(d, c)
				if err != nil {
					return nil, err
				}
				return m["free"], nil
			}},
			{Key: "temp", Label: "Temperature", Format: FTemp, From: []string{"sensors"}, Value: func(d Docs, c *Conf) (any, error) {
				m, err := item(d, "sensors", "sensor", c, "label")
				if err != nil {
					return nil, err
				}
				return m["value"], nil
			}},
			{Key: "gpu_proc", Label: "GPU", Format: FPercent, From: []string{"gpu"}, Value: func(d Docs, c *Conf) (any, error) {
				m, err := item(d, "gpu", "gpu", c, "gpu_id")
				if err != nil {
					return nil, err
				}
				return m["proc"], nil
			}},
			{Key: "gpu_mem", Label: "GPU memory", Format: FPercent, From: []string{"gpu"}, Value: func(d Docs, c *Conf) (any, error) {
				m, err := item(d, "gpu", "gpu", c, "gpu_id")
				if err != nil {
					return nil, err
				}
				return m["mem"], nil
			}},
			{Key: "processes", Label: "Top processes", Format: FList, From: []string{"processlist"}, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := list(d, "processlist", "")
				if err != nil {
					return nil, err
				}
				ps := objs(a)
				cpu := func(m map[string]any) float64 { f, _ := num(m["cpu_percent"]); return f }
				sort.SliceStable(ps, func(i, j int) bool { return cpu(ps[i]) > cpu(ps[j]) })
				items := []Item{}
				for _, p := range ps {
					items = append(items, Item{Title: str(p, "name"), Sub: fmt.Sprintf("%.1f %% CPU", cpu(p))})
				}
				return items, nil
			}},
			{Key: "containers", Label: "Containers", Format: FList, From: []string{"containers"}, Value: func(d Docs, c *Conf) (any, error) {
				a, err := list(d, "containers", "")
				if err != nil {
					return nil, err
				}
				status := "status"
				if c.In("version") == "3" {
					status = "Status"
				}
				items := []Item{}
				for _, m := range objs(a) {
					cpu, ok := num(m["cpu_percent"]) // Glances 5
					if !ok {
						cpu, _ = num(get(Docs{"m": m}, "m", "cpu.total"))
					}
					items = append(items, Item{Title: str(m, "name"), Sub: joinSub(str(m, status), fmt.Sprintf("%.1f %% CPU", cpu))})
				}
				return items, nil
			}},
		},
		Guide: Guide{
			Needs: "Glances running in web server mode (glances -w, port 61208), and its username and password if it has them.",
			Steps: []string{"Run glances -w (or the glances/glances container). Glances 5 listens on its own machine only: start it with glances -w -B 0.0.0.0. The container listens on every address already.",
				"Set API version to the number your Glances version starts with: 5 for Glances 5.",
				"If it has a password, enter glances (or the user name you set) and the password.",
				"For the network, disk, file system, sensor and GPU blocks, set which one to show: the names are on Glances' own page."},
			ReadOnly: "Rackward sends only GET requests to Glances' REST API.",
			Failures: []string{"HTTP 401: Glances has a password and it's missing or wrong.",
				"\"nothing at /api/4/…\": the API version doesn't match. After an update from Glances 4 to 5, set it to 5.",
				"Connection refused after an update to Glances 5: it listens on 127.0.0.1 unless started with -B 0.0.0.0.", "\"… not found\": the name set isn't one Glances lists."},
		},
	})
}
