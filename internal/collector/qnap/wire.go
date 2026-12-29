package qnap

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Wire types: the CGI answers, only the fields the parser reads. The NAS
// answers in XML; Fetch decodes it into these and keeps them as JSON, so a
// recording never holds the session ID, login tokens or anything unread, and
// the fixture scrubber works on them as on any JSON source. Shaped after the
// answers recorded by python-qnapstats and ha-qnap; volumes, pools and trunks
// also against a TS-864eU on QTS 5.2.11 (decision 0183).

// System is manaRequest.cgi?subfunc=sysinfo.
type System struct {
	Model    string  `json:"model"`
	OS       string  `json:"os,omitempty"` // "QuTS hero"; QTS sends no name
	Version  string  `json:"version"`
	Number   string  `json:"number,omitempty"`
	Build    string  `json:"build,omitempty"`
	Hostname string  `json:"hostname,omitempty" scrub:"host"`
	Serial   string  `json:"serial,omitempty" scrub:"serial"`
	CPUUsage string  `json:"cpu_usage,omitempty"`    // "12.8 %"
	MemTotal string  `json:"total_memory,omitempty"` // MB
	MemFree  string  `json:"free_memory,omitempty"`
	Uptime   Uptime  `json:"uptime"`
	NICs     []NIC   `json:"nics,omitempty"`
	Trunks   []Trunk `json:"trunks,omitempty"`
}

// Uptime is how long the NAS has been running.
type Uptime struct {
	Days    string `json:"days,omitempty"`
	Hours   string `json:"hours,omitempty"`
	Minutes string `json:"minutes,omitempty"`
	Seconds string `json:"seconds,omitempty"`
}

// NIC is one network port: the sysinfo answer's numbered fields (eth_mac1 …).
type NIC struct {
	Index  int    `json:"index"`
	Name   string `json:"name,omitempty"`
	Label  string `json:"label,omitempty"`
	Status string `json:"status,omitempty"` // "1": link up
	MAC    string `json:"mac,omitempty"`
	IP     string `json:"ip,omitempty"`
	Mask   string `json:"mask,omitempty"`
}

// Trunk is ports bundled into one (bonding_list). The NAS then repeats the
// trunk's address and MAC on every member.
type Trunk struct {
	Name    string   `json:"name"`
	Label   string   `json:"label,omitempty"`
	Status  string   `json:"status,omitempty"` // "1": up
	IP      string   `json:"ip,omitempty"`
	Mask    string   `json:"mask,omitempty"`
	Members []string `json:"members,omitempty"` // NIC names
}

// Update is sys/sysRequest.cgi?subfunc=firm_update.
type Update struct {
	NewVersion string `json:"new_version,omitempty"`
}

// Usage is chartReq.cgi?chart_func=disk_usage: the volumes, and how full
// each is with the shared folders on it.
type Usage struct {
	Volumes []Volume    `xml:"volumeList>volume" json:"volumes"`
	Sizes   []VolumeUse `xml:"volumeUseList>volumeUse" json:"sizes"`
}

// Volume is a volume's name and state.
type Volume struct {
	ID     string `xml:"volumeValue" json:"id"`
	Label  string `xml:"volumeLabel" json:"label,omitempty" scrub:"label"`
	Status string `xml:"volumeStatus" json:"status,omitempty"`
}

// VolumeUse is a volume's size in bytes.
type VolumeUse struct {
	ID      string   `xml:"volumeValue" json:"id"`
	Total   string   `xml:"total_size" json:"total"`
	Free    string   `xml:"free_size" json:"free"`
	Folders []Folder `xml:"folder_element" json:"folders,omitempty"`
}

// Folder is one shared folder on a volume.
type Folder struct {
	Name string `xml:"sharename" json:"name" scrub:"label"`
	Used string `xml:"used_size" json:"used"`
	Type string `xml:"type" json:"type,omitempty"` // "system": QNAP's reserved space
}

// Disks is disk/qsmart.cgi?func=all_hd_data.
type Disks struct {
	Disks []Disk `xml:"Disk_Info>entry" json:"disks"`
}

// Disk is one drive bay.
type Disk struct {
	Alias    string `xml:"Disk_Alias" json:"alias,omitempty"`
	Number   string `xml:"HDNo" json:"number"`
	Status   string `xml:"Disk_Status" json:"status,omitempty"`
	Health   string `xml:"Health" json:"health,omitempty"`
	Model    string `xml:"Model" json:"model,omitempty"`
	Serial   string `xml:"Serial" json:"serial,omitempty" scrub:"serial"`
	Capacity string `xml:"Capacity" json:"capacity,omitempty"` // "931.51 GB"
	TempC    string `xml:"Temperature>oC" json:"temp_c,omitempty"`
	SSD      string `xml:"hd_is_ssd" json:"ssd,omitempty"`
}

// Pools is what disk/disk_manage.cgi says about the storage pools and which
// volume sits on which.
type Pools struct {
	Pools   []Pool       `json:"pools"`
	Volumes []VolumePool `json:"volumes,omitempty"`
}

// Pool is one storage pool (func=extra_get&Pool_Info=1).
type Pool struct {
	ID       string `xml:"poolID" json:"id"`
	Status   string `xml:"pool_status" json:"status,omitempty"`
	Capacity string `xml:"capacity_bytes" json:"capacity,omitempty"`
	Used     string `xml:"allocated_bytes" json:"allocated,omitempty"`
	Free     string `xml:"freesize_bytes" json:"free,omitempty"`
}

// VolumePool is a volume's row in func=extra_get&extra_vol_index=1.
type VolumePool struct {
	Volume string `xml:"vol_no" json:"volume"`
	Pool   string `xml:"poolID" json:"pool"`
	Thin   string `xml:"thin_volume" json:"thin,omitempty"` // "yes" or "no"; QTS doesn't send it
	Type   string `xml:"lv_type" json:"type,omitempty"`     // "qnap_thin", "qnap_thick"
}

// thin: the volume's room comes out of the pool as it fills.
func (v VolumePool) thin() bool { return v.Thin == "yes" || v.Type == "qnap_thin" }

// thick: the volume has all its room already.
func (v VolumePool) thick() bool { return v.Thin == "no" || v.Type == "qnap_thick" }

// poolRows is every disk_manage.cgi answer read here.
type poolRows[T any] struct {
	Rows []T `xml:"row"`
}

type poolAnswer struct {
	Index poolRows[Pool] `xml:"Pool_Index"`
}

type volumeAnswer struct {
	Index poolRows[VolumePool] `xml:"Volume_Index"`
}

// errDenied: the NAS answered authPassed 0 to a read. Right after a login
// that means the account may not read this.
var errDenied = errors.New("the account isn't allowed to read this")

// decodeXML reads one CGI answer into v.
func decodeXML(b []byte, v any) error {
	var head struct {
		XMLName    xml.Name `xml:"QDocRoot"`
		AuthPassed string   `xml:"authPassed"`
	}
	if err := xml.Unmarshal(b, &head); err != nil {
		return errors.New("not a QNAP answer")
	}
	if strings.TrimSpace(head.AuthPassed) == "0" {
		return errDenied
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("not a QNAP answer: %w", err)
	}
	return nil
}

type element struct {
	XMLName xml.Name
	Value   string `xml:",chardata"`
}

// systemFrom reads the sysinfo answer. Its ports are numbered elements, not
// a list, so the fields are collected by name.
func systemFrom(b []byte) (*System, error) {
	var a struct {
		Model    string `xml:"model>displayModelName"`
		OS       string `xml:"firmware>name"`
		Version  string `xml:"firmware>version"`
		Number   string `xml:"firmware>number"`
		Build    string `xml:"firmware>build"`
		Hostname string `xml:"hostname"`
		Root     struct {
			Fields []element `xml:",any"`
			Trunks []struct {
				Name    string `xml:"ifname"`
				Label   string `xml:"dname"`
				Status  string `xml:"if_status"`
				IP      string `xml:"if_ip"`
				Mask    string `xml:"if_mask"`
				Members struct {
					All []element `xml:",any"`
				} `xml:"if_member_info"`
			} `xml:"bonding_list>bonding_info"`
		} `xml:"func>ownContent>root"`
	}
	if err := decodeXML(b, &a); err != nil {
		return nil, err
	}
	f := map[string]string{}
	for _, e := range a.Root.Fields {
		f[e.XMLName.Local] = strings.TrimSpace(e.Value)
	}
	if strings.TrimSpace(a.Model) == "" || len(f) == 0 {
		return nil, errors.New("no system information in the answer: the account needs to be an administrator or have the System Monitoring role (setup guide §6d)")
	}
	s := &System{Model: a.Model, OS: a.OS, Version: a.Version, Number: a.Number, Build: a.Build,
		Hostname: f["server_name"], Serial: f["serial_number"], CPUUsage: f["cpu_usage"],
		MemTotal: f["total_memory"], MemFree: f["free_memory"],
		Uptime: Uptime{Days: f["uptime_day"], Hours: f["uptime_hour"], Minutes: f["uptime_min"], Seconds: f["uptime_sec"]}}
	if s.Hostname == "" {
		s.Hostname = a.Hostname
	}
	for _, t := range a.Root.Trunks {
		x := Trunk{Name: strings.TrimSpace(t.Name), Label: strings.TrimSpace(t.Label), Status: strings.TrimSpace(t.Status),
			IP: strings.TrimSpace(t.IP), Mask: strings.TrimSpace(t.Mask)}
		for _, m := range t.Members.All {
			x.Members = append(x.Members, strings.TrimSpace(m.Value))
		}
		if x.Name != "" {
			s.Trunks = append(s.Trunks, x)
		}
	}
	n, _ := strconv.Atoi(f["nic_cnt"])
	for i := 1; i <= min(n, maxNICs); i++ {
		x := strconv.Itoa(i)
		if _, ok := f["eth_status"+x]; !ok {
			continue // some models count more ports than they describe
		}
		s.NICs = append(s.NICs, NIC{Index: i, Name: f["ifname"+x], Label: f["dname"+x], Status: f["eth_status"+x],
			MAC: f["eth_mac"+x], IP: f["eth_ip"+x], Mask: f["eth_mask"+x]})
	}
	return s, nil
}

func updateFrom(b []byte) (*Update, error) {
	var a struct {
		Content *struct {
			NewVersion string `xml:"newVersion"`
		} `xml:"func>ownContent"`
	}
	if err := decodeXML(b, &a); err != nil {
		return nil, err
	}
	if a.Content == nil {
		return nil, errors.New("no update information in the answer")
	}
	return &Update{NewVersion: strings.TrimSpace(a.Content.NewVersion)}, nil
}

// WireType is the JSON type of each raw file, for the fixture scrubber.
func WireType(file string) any {
	switch file {
	case FileSystem:
		return &System{}
	case FileUpdate:
		return &Update{}
	case FileVolumes:
		return &Usage{}
	case FileDisks:
		return &Disks{}
	case FilePools:
		return &Pools{}
	}
	return nil
}

func encode(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	return append(b, '\n'), err
}
