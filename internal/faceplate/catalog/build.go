package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Upstream locations. Only these are contacted, and only by `make catalog`,
// `rackward catalog update`, or the opt-in online fetch (faceplates.online).
const (
	LibraryRepo = "https://github.com/netbox-community/devicetype-library.git"
	UniFiURL    = "https://static.ui.com/fingerprint/ui/public.json"
)

// rawType is the subset of a device-type YAML file we read.
type rawType struct {
	Manufacturer string  `yaml:"manufacturer"`
	Model        string  `yaml:"model"`
	Slug         string  `yaml:"slug"`
	PartNumber   string  `yaml:"part_number"`
	UHeight      float64 `yaml:"u_height"`
	FrontImage   bool    `yaml:"front_image"`
	RearImage    bool    `yaml:"rear_image"`
	Interfaces   []struct {
		Name     string `yaml:"name"`
		Type     string `yaml:"type"`
		Label    string `yaml:"label"`
		PoEMode  string `yaml:"poe_mode"`
		PoEType  string `yaml:"poe_type"`
		MgmtOnly bool   `yaml:"mgmt_only"`
	} `yaml:"interfaces"`
	ModuleBays []struct {
		Position string   `yaml:"position"`
		Types    []string `yaml:"module_bay_types"`
	} `yaml:"module-bays"`
}

// cageTypes are the cages a transceiver bay can be, slowest first.
var cageTypes = []struct{ bay, port string }{
	{"SFP", "1000base-x-sfp"}, {"SFP+", "10gbase-x-sfpp"}, {"SFP28", "25gbase-x-sfp28"},
	{"QSFP+", "40gbase-x-qsfpp"}, {"QSFP28", "100gbase-x-qsfp28"},
}

// cages are the ports a type lists as transceiver bays instead of interfaces, as
// the library does since December 2026 for some switches. The bay's position is
// the port's number, and the fastest module it takes says which cage it is.
func (r *rawType) cages() []Port {
	named := map[string]bool{}
	for _, i := range r.Interfaces {
		named[i.Name] = true
	}
	var out []Port
	for _, b := range r.ModuleBays {
		port := ""
		for _, c := range cageTypes {
			if slices.Contains(b.Types, c.bay) {
				port = c.port
			}
		}
		if port == "" || b.Position == "" || named[b.Position] {
			continue // a power supply, a fan, or a port that is listed as one too
		}
		named[b.Position] = true
		out = append(out, Port{Name: b.Position, Type: port})
	}
	return out
}

// ParseType parses one device-type YAML file. It returns nil (no error) for a
// type with no physical network ports: nothing to draw.
func ParseType(b []byte) (*DeviceType, error) {
	var r rawType
	if err := yaml.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if r.Manufacturer == "" || r.Model == "" || r.Slug == "" {
		return nil, errors.New("missing manufacturer, model or slug")
	}
	t := &DeviceType{Manufacturer: r.Manufacturer, Model: r.Model, PartNumber: r.PartNumber, Slug: r.Slug,
		UHeight: r.UHeight, FrontImage: r.FrontImage, RearImage: r.RearImage, Interfaces: []Port{}}
	for _, i := range r.Interfaces {
		if Media(i.Type) == "" {
			continue
		}
		t.Interfaces = append(t.Interfaces, Port{Name: i.Name, Type: i.Type, Label: i.Label, PoEMode: i.PoEMode,
			PoEType: i.PoEType, MgmtOnly: i.MgmtOnly})
	}
	t.Interfaces = append(t.Interfaces, r.cages()...)
	if len(t.Interfaces) == 0 {
		return nil, nil
	}
	return t, nil
}

// FromDir parses every device type under root (a checkout's device-types/).
func FromDir(root string) ([]*DeviceType, error) {
	var out []*DeviceType
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || (!strings.HasSuffix(p, ".yaml") && !strings.HasSuffix(p, ".yml")) {
			return nil
		}
		b, err := os.ReadFile(p) //nolint:gosec // walking our own checkout
		if err != nil {
			return err
		}
		t, err := ParseType(b)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if t != nil {
			out = append(out, t)
		}
		return nil
	})
	return out, err
}

// Checkout makes a shallow, sparse clone of the library at ref (commit SHA,
// tag or branch) into dir, with device-types/ only — never the images. It
// needs git on PATH and returns the resolved commit and its date.
func Checkout(ctx context.Context, ref, dir string) (commit, date string, err error) {
	if _, err := exec.LookPath("git"); err != nil {
		return "", "", errors.New("git is not installed (needed to download the device-type library)")
	}
	if !regexp.MustCompile(`^[A-Za-z0-9._/-]{1,100}$`).MatchString(ref) || strings.HasPrefix(ref, "-") {
		return "", "", fmt.Errorf("bad ref %q", ref)
	}
	run := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // fixed binary, validated ref
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(errb.String()))
		}
		return strings.TrimSpace(out.String()), nil
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", "", err
	}
	steps := [][]string{
		{"init", "-q"},
		{"remote", "add", "origin", LibraryRepo},
		{"sparse-checkout", "set", "device-types"},
		{"fetch", "-q", "--depth", "1", "--filter=blob:none", "origin", ref},
		{"checkout", "-q", "FETCH_HEAD"},
	}
	for _, s := range steps {
		if _, err := run(s...); err != nil {
			return "", "", err
		}
	}
	if commit, err = run("rev-parse", "HEAD"); err != nil {
		return "", "", err
	}
	date, err = run("log", "-1", "--format=%cI")
	return commit, date, err
}

// --- UniFi public catalog ---

type uiDevice struct {
	SKU        string   `json:"sku"`
	SysID      string   `json:"sysid"`
	SysIDs     []string `json:"sysids"`
	Shortnames []string `json:"shortnames"`
	DeviceType string   `json:"deviceType"`
	Product    struct {
		Name string `json:"name"`
	} `json:"product"`
	UniFi struct {
		Network struct {
			Model string `json:"model"`
		} `json:"network"`
	} `json:"unifi"`
}

var codeRe = regexp.MustCompile(`^[A-Z0-9]{3,16}$`)

// UniFiTableFrom derives the code → SKU table from Ubiquiti's public device
// catalog (decision 0003). Codes: the controller's own model code, hyphen-free
// short names (G7LT, USMINI), and for access points "UAP" + sysid (UAPA693).
// A code that maps to two different SKUs is left out rather than guessed. Only
// this derived table is shipped, never the raw file.
func UniFiTableFrom(raw []byte) (UniFiTable, error) {
	var doc struct {
		Version string     `json:"version"`
		Devices []uiDevice `json:"devices"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return UniFiTable{}, fmt.Errorf("unifi catalog: %w", err)
	}
	if len(doc.Devices) == 0 {
		return UniFiTable{}, errors.New("unifi catalog: no devices")
	}
	models := map[string]UniFiModel{}
	bad := map[string]bool{}
	add := func(code string, m UniFiModel) {
		code = strings.ToUpper(strings.TrimSpace(code))
		if !codeRe.MatchString(code) || bad[code] {
			return
		}
		if old, ok := models[code]; ok && old.SKU != m.SKU {
			delete(models, code)
			bad[code] = true
			return
		}
		models[code] = m
	}
	for _, d := range doc.Devices {
		if d.SKU == "" {
			continue
		}
		m := UniFiModel{SKU: d.SKU, Name: d.Product.Name}
		add(d.UniFi.Network.Model, m)
		for _, s := range d.Shortnames {
			if !strings.Contains(s, "-") {
				add(s, m)
			}
		}
		if d.DeviceType == "access-point" {
			for _, id := range append([]string{d.SysID}, d.SysIDs...) {
				if id != "" {
					add("UAP"+id, m)
				}
			}
		}
	}
	return UniFiTable{Version: doc.Version, Models: models}, nil
}

// FetchUniFi downloads Ubiquiti's public device catalog (≤ 8 MB).
func FetchUniFi(ctx context.Context, client *http.Client) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, UniFiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "rackward-catalog")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unifi catalog: %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

// Generate builds a complete catalog (types + UniFi table) at ref and writes
// it to outDir. Used by `make catalog` (gen/) and `rackward catalog update`.
func Generate(ctx context.Context, ref, outDir, workDir, by string) (*Source, error) {
	commit, date, err := Checkout(ctx, ref, workDir)
	if err != nil {
		return nil, err
	}
	types, err := FromDir(filepath.Join(workDir, "device-types"))
	if err != nil {
		return nil, err
	}
	raw, err := FetchUniFi(ctx, &http.Client{Timeout: 90 * time.Second})
	if err != nil {
		return nil, err
	}
	unifi, err := UniFiTableFrom(raw)
	if err != nil {
		return nil, err
	}
	src := Source{Repo: LibraryRepo, Commit: commit, CommitDate: date, UniFiURL: UniFiURL, UniFiHash: unifi.Version,
		GeneratedBy: by}
	if err := Write(outDir, &File{Source: src, Types: types}, unifi); err != nil {
		return nil, err
	}
	src.Types = len(types)
	return &src, nil
}

// Write stores a catalog in dir: devicetypes.json.gz, unifi-models.json, SOURCE.
func Write(dir string, f *File, unifi UniFiTable) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := Encode(&buf, f); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, TypesFile), buf.Bytes(), 0o644); err != nil { //nolint:gosec // public data
		return err
	}
	ub, err := json.MarshalIndent(unifi, "", " ") // map keys are sorted by encoding/json
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, UniFiFile), append(ub, '\n'), 0o644); err != nil { //nolint:gosec // public data
		return err
	}
	src := fmt.Sprintf("devicetype-library %s\ncommit %s (%s)\ntypes %d (with physical ports)\n"+
		"unifi catalog %s version %s, %d model codes\nlicense: devicetype-library is CC0; only a derived code→SKU table is kept from the UniFi catalog\n",
		f.Source.Repo, f.Source.Commit, f.Source.CommitDate, len(f.Types), f.Source.UniFiURL, unifi.Version, len(unifi.Models))
	return os.WriteFile(filepath.Join(dir, SourceFile), []byte(src), 0o644) //nolint:gosec // public data
}
