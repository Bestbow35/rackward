package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/updates"
)

// nvdPage is how many CVEs one NVD request returns; nvdMaxPages caps them.
const (
	nvdPage     = 500
	nvdMaxPages = 8
)

// CVEs reads every CVE NVD lists for a product (cpe = "<part>:<vendor>:<product>"),
// with the versions each affects. Only the product is sent, never the
// version that runs: versions are matched here.
func (f *Fetcher) CVEs(ctx context.Context, cpe string, wait func(context.Context) error) ([]updates.CVE, error) {
	part, vp, _ := strings.Cut(cpe, ":")
	prefix := "cpe:2.3:" + part + ":" + vp + ":"
	var out []updates.CVE
	for page := range nvdMaxPages {
		if page > 0 && wait != nil {
			if err := wait(ctx); err != nil {
				return nil, err
			}
		}
		q := url.Values{}
		q.Set("virtualMatchString", "cpe:2.3:"+cpe)
		q.Set("resultsPerPage", strconv.Itoa(nvdPage))
		q.Set("startIndex", strconv.Itoa(page*nvdPage))
		hdr := map[string]string{}
		if f.NVDKey != "" {
			hdr["apiKey"] = f.NVDKey
		}
		b, _, err := f.get(ctx, or(f.NVD, "https://services.nvd.nist.gov")+"/rest/json/cves/2.0?"+q.Encode(), hdr)
		if err != nil {
			return nil, err
		}
		var r nvdAnswer
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, fmt.Errorf("nvd %s: %w", cpe, err)
		}
		for _, v := range r.Vulnerabilities {
			if c, ok := v.CVE.convert(prefix); ok {
				out = append(out, c)
			}
		}
		if (page+1)*nvdPage >= r.Total {
			break
		}
	}
	return out, nil
}

type nvdAnswer struct {
	Total           int `json:"totalResults"`
	Vulnerabilities []struct {
		CVE nvdCVE `json:"cve"`
	} `json:"vulnerabilities"`
}

type nvdMetric struct {
	Type string `json:"type"`
	Data struct {
		Score    float64 `json:"baseScore"`
		Severity string  `json:"baseSeverity"`
	} `json:"cvssData"`
	Severity string `json:"baseSeverity"` // CVSS v2 has it here
}

type nvdCVE struct {
	ID           string `json:"id"`
	Status       string `json:"vulnStatus"`
	Descriptions []struct {
		Lang  string `json:"lang"`
		Value string `json:"value"`
	} `json:"descriptions"`
	Metrics struct {
		V40 []nvdMetric `json:"cvssMetricV40"`
		V31 []nvdMetric `json:"cvssMetricV31"`
		V30 []nvdMetric `json:"cvssMetricV30"`
		V2  []nvdMetric `json:"cvssMetricV2"`
	} `json:"metrics"`
	Configurations []struct {
		Nodes []struct {
			CPEMatch []struct {
				Vulnerable     bool   `json:"vulnerable"`
				Criteria       string `json:"criteria"`
				StartIncluding string `json:"versionStartIncluding"`
				StartExcluding string `json:"versionStartExcluding"`
				EndIncluding   string `json:"versionEndIncluding"`
				EndExcluding   string `json:"versionEndExcluding"`
			} `json:"cpeMatch"`
		} `json:"nodes"`
	} `json:"configurations"`
}

// convert keeps what Rackward matches on: the product's vulnerable version
// ranges, the score and a one-line summary. Rejected CVEs are dropped.
func (c nvdCVE) convert(prefix string) (updates.CVE, bool) {
	if strings.EqualFold(c.Status, "Rejected") {
		return updates.CVE{}, false
	}
	out := updates.CVE{ID: c.ID}
	for _, d := range c.Descriptions {
		if d.Lang == "en" {
			out.Summary = d.Value
			if r := []rune(out.Summary); len(r) > 240 {
				out.Summary = string(r[:239]) + "…"
			}
			break
		}
	}
	for _, ms := range [][]nvdMetric{c.Metrics.V40, c.Metrics.V31, c.Metrics.V30, c.Metrics.V2} {
		if m, ok := pickMetric(ms); ok {
			out.Score, out.Severity = m.Data.Score, strings.ToUpper(or(m.Data.Severity, m.Severity))
			break
		}
	}
	for _, cfg := range c.Configurations {
		for _, n := range cfg.Nodes {
			for _, m := range n.CPEMatch {
				if !m.Vulnerable || !strings.HasPrefix(m.Criteria, prefix) {
					continue
				}
				r := updates.Range{StartIncluding: m.StartIncluding, StartExcluding: m.StartExcluding,
					EndIncluding: m.EndIncluding, EndExcluding: m.EndExcluding}
				if f := strings.Split(m.Criteria, ":"); len(f) > 5 && f[5] != "*" && f[5] != "-" {
					r.Version = strings.ReplaceAll(f[5], `\`, "")
					if len(f) > 6 && f[6] != "*" && f[6] != "-" { // an update qualifier: "7.15" + "rc1"
						r.Version += "-" + f[6]
					}
				}
				out.Ranges = append(out.Ranges, r)
			}
		}
	}
	return out, len(out.Ranges) > 0
}

// pickMetric prefers NVD's own ("Primary") score over a CNA's.
func pickMetric(ms []nvdMetric) (nvdMetric, bool) {
	for _, m := range ms {
		if m.Type == "Primary" {
			return m, true
		}
	}
	if len(ms) > 0 {
		return ms[0], true
	}
	return nvdMetric{}, false
}
