package swos

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/configs"
	"github.com/Bestbow35/rackward/internal/model"
)

// FileBackup is the switch's backup file (M20, decision 0035): the same file
// System › Backup downloads, every setting the switch restores from. A GET.
// It holds the admin password (.pwd.b) and the SNMP community: Fetch masks
// both before anything else sees the file.
const FileBackup = "backup.swb"

// ConfigName names the switch's config.
const ConfigName = "SwitchOS backup"

// secretFields are the backup's secrets: section → field.
var secretFields = map[string]map[string]bool{
	".pwd.b": {"pwd": true},
	"snmp.b": {"com": true},
}

// MaskBackup masks the secrets in a backup file and returns it re-encoded
// (the same format, so it still reads as a backup, minus the secrets).
func MaskBackup(b []byte) ([]byte, int, error) {
	v, err := parseBackup(b)
	if err != nil {
		return nil, 0, err
	}
	n := 0
	for i := range v.Fields {
		sec := &v.Fields[i]
		for j := range sec.Value.Fields {
			f := &sec.Value.Fields[j]
			if !secretFields[sec.Key][f.Key] && !configs.IsSecret(f.Key) {
				continue
			}
			if f.Value.Kind == KindString && len(f.Value.Str) > 0 && !strings.HasPrefix(string(f.Value.Str), configs.MaskPrefix) {
				f.Value.Str = []byte(configs.Mask(sec.Key+"."+f.Key, string(f.Value.Str)))
				n++
			}
		}
	}
	return EncodeBackup(&v), n, nil
}

func parseBackup(b []byte) (Value, error) {
	v, err := ParseBackup(b)
	if err != nil {
		return Value{}, fmt.Errorf("%s: %w", FileBackup, err)
	}
	return v, nil
}

// ParseBackup parses a backup file: the data files' documents, each under
// its file name ("link.b:{…},sys.b:{…}"), as one object.
func ParseBackup(b []byte) (Value, error) {
	return ParseB(append(append([]byte("{"), b...), '}'))
}

// EncodeBackup is ParseBackup's inverse (byte for byte).
func EncodeBackup(v *Value) []byte {
	enc := v.Encode()
	return enc[1 : len(enc)-1]
}

// portMasks are the per-port bitmask fields (bit i = port i+1), shown as
// port lists.
var portMasks = map[string]map[string]bool{
	"link.b": {"en": true, "blkp": true, "an": true, "dpxc": true, "fctc": true, "fctr": true},
	"rstp.b": {"ena": true},
	"fwd.b":  {"lck": true, "lckf": true, "imr": true, "omr": true, "mrto": true, "fmc": true},
	"sys.b":  {"pdsc": true, "allp": true, "dtrp": true},
	"vlan.b": {"mbr": true},
	"host.b": {"prt": false},
}

// ipFields are little-endian IPv4 fields.
var ipFields = map[string]bool{"ip": true, "gw": true, "dns": true}

// RenderBackup renders a (masked) backup as text: one [section] per data
// file, one line per setting, per-port arrays one line per port, port masks
// as port lists, strings as text.
func RenderBackup(b []byte) (string, error) {
	v, err := parseBackup(b)
	if err != nil {
		return "", err
	}
	ports := 0
	if l, ok := v.Get("link.b"); ok {
		if nm, ok := l.Get("nm"); ok && nm.Kind == KindArray {
			ports = len(nm.Items)
		}
	}
	var out strings.Builder
	for _, sec := range v.Fields {
		fmt.Fprintf(&out, "[%s]\n", sec.Key)
		switch sec.Value.Kind {
		case KindObject:
			for _, f := range sec.Value.Fields {
				renderField(&out, sec.Key, f, ports)
			}
		case KindArray:
			for i, it := range sec.Value.Items {
				var parts []string
				for _, f := range it.Fields {
					parts = append(parts, f.Key+"="+scalar(sec.Key, f.Key, &f.Value))
				}
				fmt.Fprintf(&out, "%d: %s\n", i+1, strings.Join(parts, " "))
			}
			if len(sec.Value.Items) == 0 {
				out.WriteString("(none)\n")
			}
		default:
			fmt.Fprintf(&out, "= %s\n", scalar(sec.Key, "", &sec.Value))
		}
	}
	return out.String(), nil
}

func renderField(out *strings.Builder, sec string, f Field, ports int) {
	if strings.HasPrefix(f.Key, "fp") && sec == "fwd.b" {
		if n, err := strconv.Atoi(f.Key[2:]); err == nil && f.Value.Kind == KindInt {
			fmt.Fprintf(out, "Port%d forwards to = %s\n", n, portList(f.Value.Int))
			return
		}
	}
	if f.Value.Kind == KindArray && ports > 0 && len(f.Value.Items) == ports {
		for i := range f.Value.Items {
			fmt.Fprintf(out, "%s Port%d = %s\n", f.Key, i+1, scalar(sec, f.Key, &f.Value.Items[i]))
		}
		return
	}
	fmt.Fprintf(out, "%s = %s\n", f.Key, scalar(sec, f.Key, &f.Value))
}

func scalar(sec, key string, v *Value) string {
	switch v.Kind {
	case KindInt:
		switch {
		case portMasks[sec][key]:
			return portList(v.Int)
		case ipFields[key]:
			if s := v.IPv4LE(); s != "" {
				return s
			}
		}
		return strconv.FormatUint(v.Int, 10)
	case KindString:
		if t := v.Text(); printable(v.Str) {
			return "'" + t + "'"
		}
		if m := v.MAC(); m != "" {
			return m
		}
		return fmt.Sprintf("0x%x", v.Str)
	case KindArray:
		parts := make([]string, len(v.Items))
		for i := range v.Items {
			parts[i] = scalar(sec, key, &v.Items[i])
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case KindObject:
		var parts []string
		for _, f := range v.Fields {
			parts = append(parts, f.Key+"="+scalar(sec, f.Key, &f.Value))
		}
		return "{" + strings.Join(parts, " ") + "}"
	}
	return ""
}

func printable(b []byte) bool {
	for _, c := range b {
		if (c < 0x20 || c > 0x7e) && c != 0xff {
			return false
		}
	}
	return true
}

// portList is a port bitmask as "ports 1-4, 7" ("none").
func portList(m uint64) string {
	var parts []string
	for i := 0; i < 64; {
		if m&(1<<i) == 0 {
			i++
			continue
		}
		j := i
		for j+1 < 64 && m&(1<<(j+1)) != 0 {
			j++
		}
		if i == j {
			parts = append(parts, strconv.Itoa(i+1))
		} else {
			parts = append(parts, fmt.Sprintf("%d-%d", i+1, j+1))
		}
		i = j + 1
	}
	switch {
	case len(parts) == 0:
		return "none"
	case len(parts) == 1 && !strings.Contains(parts[0], "-"):
		return "port " + parts[0]
	}
	return "ports " + strings.Join(parts, ", ")
}

// parseConfig adds the switch's config from its backup file, if read.
func parseConfig(snap *collector.Snapshot, raw collector.Raw, key string) error {
	b, ok := raw[FileBackup]
	if !ok {
		return nil
	}
	text, err := RenderBackup(b)
	if err != nil {
		return err
	}
	snap.Configs = append(snap.Configs, model.ConfigFile{DeviceKey: key, Source: snap.Collector, Name: ConfigName, Format: "ini", Ext: ".txt",
		Content: text, Masked: strings.Count(text, configs.MaskPrefix)})
	return nil
}
