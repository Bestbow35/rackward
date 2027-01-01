package api

import (
	"bytes"
	"context"
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/ipam"
	"github.com/Bestbow35/rackward/internal/store"
)

// The IP addresses page (M16, decision 0031) and what people write down about
// an address (decision 0199), and the names they give subnets (decision 0200).

// IPRecordData is the slice of the store the address records and subnet names need.
type IPRecordData interface {
	IPRecords(ctx context.Context) ([]store.IPRecord, error)
	AddIPRecord(ctx context.Context, in store.IPRecordInput, by string, now time.Time) (int64, error)
	UpdateIPRecord(ctx context.Context, id int64, in store.IPRecordInput, by string, now time.Time) error
	DeleteIPRecord(ctx context.Context, id int64) error
	SubnetNames(ctx context.Context) (map[string]string, error)
	NameSubnet(ctx context.Context, cidr, name, by string, now time.Time) error
	SetSubnetVLAN(ctx context.Context, cidr string, vlan int, by string, now time.Time) error
}

func (s *server) buildIPAM(ctx context.Context) (*ipam.Report, error) {
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	var records []store.IPRecord
	var names map[string]string
	if rd, ok := s.data.(IPRecordData); ok {
		if records, err = rd.IPRecords(ctx); err != nil {
			return nil, err
		}
		if names, err = rd.SubnetNames(ctx); err != nil {
			return nil, err
		}
	}
	return ipam.Build(st, records, names, time.Now()), nil
}

// GET /api/ipam: subnets, addresses with their records, free ranges,
// conflicts and the VLAN matrix. A program gets a record's name and status
// only: descriptions and contacts are for the people who use the page.
func (s *server) ipam(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	rep, err := s.buildIPAM(ctx)
	if err != nil {
		s.log.Error("api: ipam", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the inventory")
		return
	}
	if byProgram(r) {
		rep.Trim()
	}
	writeJSON(w, http.StatusOK, rep)
}

// ipColumns are the export's columns, in order.
var ipColumns = []string{"Address", "Name", "Description", "Who to ask", "Use", "Record", "Device", "Interface", "MAC", "Subnet",
	"Subnet name", "VLAN", "Known from", "Last seen"}

// GET /api/ipam.csv: every address the page lists, one row each. Not readable
// with a token: it has the descriptions and contacts.
func (s *server) ipamCSV(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	rep, err := s.buildIPAM(ctx)
	if err != nil {
		s.log.Error("api: ipam export", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the inventory")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="rackward-addresses-`+time.Now().UTC().Format(time.DateOnly)+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(addressesCSV(rep))
}

func addressesCSV(rep *ipam.Report) []byte {
	var b bytes.Buffer
	b.WriteString("\uFEFF")
	cw := csv.NewWriter(&b)
	cw.UseCRLF = true
	_ = cw.Write(ipColumns)
	add := func(ips []ipam.IP, cidr, name, vlan string) {
		for i := range ips {
			x := &ips[i]
			if !x.Active && len(x.Devices) == 0 && x.Record == nil {
				continue // an expired lease of a device nobody knows
			}
			row := addressRow(x)
			row[9], row[10], row[11] = cidr, name, vlan
			for i, c := range row {
				row[i] = csvCell(c)
			}
			_ = cw.Write(row)
		}
	}
	for i := range rep.Subnets {
		sub := &rep.Subnets[i]
		vlan := ""
		if sub.VLAN > 0 {
			vlan = strconv.Itoa(sub.VLAN)
		}
		add(sub.IPs, sub.CIDR, sub.Name, vlan)
	}
	add(rep.Outside, "", "", "")
	cw.Flush()
	return b.Bytes()
}

// addressRow is one address in ipColumns' order, without its subnet.
func addressRow(x *ipam.IP) []string {
	row := make([]string, len(ipColumns))
	row[0], row[4], row[12] = x.IP, x.Use, strings.Join(x.Sources, "; ")
	var names, ifaces []string
	for _, d := range x.Devices {
		names = append(names, d.Name)
		if d.Interface != "" {
			ifaces = append(ifaces, d.Interface)
		}
	}
	if x.Lease != nil {
		row[8] = x.Lease.MAC
	}
	if r := x.Record; r != nil {
		row[1], row[2], row[3], row[5] = r.Name, r.Description, r.Contact, strings.ReplaceAll(r.Status, "_", " ")
		if r.Virtual {
			row[5] += ", virtual"
		}
		if len(names) == 0 && r.DeviceName != "" {
			names = append(names, r.DeviceName)
		}
		if len(ifaces) == 0 && r.Interface != "" {
			ifaces = append(ifaces, r.Interface)
		}
		if row[8] == "" {
			row[8] = r.MAC
		}
		row[12] = strings.TrimPrefix(row[12]+"; by hand", "; ")
	}
	row[6], row[7] = strings.Join(names, "; "), strings.Join(ifaces, "; ")
	if row[1] == "" && len(names) > 0 {
		row[1] = names[0]
	}
	if x.LastSeen != nil {
		row[13] = x.LastSeen.UTC().Format(time.RFC3339)
	}
	return row
}

func (s *server) ipRecords(w http.ResponseWriter) (IPRecordData, bool) {
	rd, ok := s.data.(IPRecordData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store has no address records")
	}
	return rd, ok
}

func ipRecordID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "no such address record")
		return 0, false
	}
	return id, true
}

// POST /api/ip-records
func (s *server) addIPRecord(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.ipRecords(w)
	if !ok {
		return
	}
	var in store.IPRecordInput
	if !decodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	id, err := rd.AddIPRecord(ctx, in, requestUser(r), time.Now())
	if err != nil {
		s.manualError(w, "save the address", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// PUT /api/ip-records/{id}
func (s *server) putIPRecord(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.ipRecords(w)
	if !ok {
		return
	}
	id, ok := ipRecordID(w, r)
	if !ok {
		return
	}
	var in store.IPRecordInput
	if !decodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := rd.UpdateIPRecord(ctx, id, in, requestUser(r), time.Now()); err != nil {
		s.manualError(w, "save the address", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/subnet-vlans: the VLAN a subnet is on (decision 0208); 0 takes it back.
func (s *server) putSubnetVLAN(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.ipRecords(w)
	if !ok {
		return
	}
	var in struct {
		CIDR string `json:"cidr"`
		VLAN int    `json:"vlan"`
	}
	if !decodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := rd.SetSubnetVLAN(ctx, in.CIDR, in.VLAN, requestUser(r), time.Now()); err != nil {
		s.manualError(w, "save the VLAN", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/ip-records/{id}: only what was written down goes.
func (s *server) deleteIPRecord(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.ipRecords(w)
	if !ok {
		return
	}
	id, ok := ipRecordID(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := rd.DeleteIPRecord(ctx, id); err != nil {
		s.manualError(w, "remove the record", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/ip-subnets: the name of a subnet; an empty one gives it its
// sources' name back.
func (s *server) nameSubnet(w http.ResponseWriter, r *http.Request) {
	rd, ok := s.ipRecords(w)
	if !ok {
		return
	}
	var in struct {
		CIDR string `json:"cidr"`
		Name string `json:"name"`
	}
	if !decodeStrict(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := rd.NameSubnet(ctx, in.CIDR, in.Name, requestUser(r), time.Now()); err != nil {
		s.manualError(w, "save the name", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
