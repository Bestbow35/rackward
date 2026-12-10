package widgets

import (
	"fmt"
	"sort"
	"strconv"
)

var defs = map[string]*Def{}

// register adds a Def to the catalog (each widget file's init).
func register(d *Def) {
	if _, dup := defs[d.Slug]; dup {
		panic("widgets: " + d.Slug + " registered twice")
	}
	defs[d.Slug] = d
}

// All returns every Def, by name.
func All() []*Def {
	out := make([]*Def, 0, len(defs))
	for _, d := range defs {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out
}

// Get returns a Def by slug.
func Get(slug string) (*Def, bool) {
	d, ok := defs[slug]
	return d, ok
}

// ForApp returns the Defs offered for a recognised app (home fingerprint slug).
func ForApp(app string) []*Def {
	var out []*Def
	for _, d := range All() {
		for _, a := range d.Apps {
			if a == app {
				out = append(out, d)
				break
			}
		}
	}
	return out
}

// ForSource returns the Defs that can borrow a source (from = "source" |
// "media") of this kind.
func ForSource(from, kind string) []*Def {
	var out []*Def
	for _, d := range All() {
		if d.borrow(from, kind) != nil {
			out = append(out, d)
		}
	}
	return out
}

func (d *Def) borrow(from, kind string) *Borrow {
	for i := range d.Borrow {
		if d.Borrow[i].From == from && d.Borrow[i].Kind == kind {
			return &d.Borrow[i]
		}
	}
	return nil
}

func itoa(i int) string { return strconv.Itoa(i) }

// check reports a Def that can't work (TestCatalogIsSound).
func (d *Def) check() error {
	if d.Slug == "" || d.Name == "" || d.Upstream == "" {
		return fmt.Errorf("%q: slug, name and upstream are required", d.Slug)
	}
	if len(d.Fields) == 0 && !d.Custom {
		return fmt.Errorf("%s: no fields", d.Slug)
	}
	if d.Internet != (len(d.Calls) > 0) {
		return fmt.Errorf("%s: an internet widget names the hosts it calls (Calls), and only one does", d.Slug)
	}
	if d.Adapter == nil && d.Auth.Kind == AuthSession {
		return fmt.Errorf("%s: a session login needs an adapter", d.Slug)
	}
	seen := map[string]bool{}
	for _, f := range d.Fields {
		if seen[f.Key] {
			return fmt.Errorf("%s: field %s twice", d.Slug, f.Key)
		}
		seen[f.Key] = true
		if f.StoreOnly && (f.StoreValue == nil || len(f.StoreFrom) == 0) {
			return fmt.Errorf("%s.%s: a store-only field needs StoreFrom and StoreValue", d.Slug, f.Key)
		}
		if f.StoreOnly {
			continue
		}
		if f.Label == "" || f.Format == "" || len(f.From) == 0 || (f.Path == "" && f.Value == nil) {
			return fmt.Errorf("%s.%s: label, format, from and a path or value are required", d.Slug, f.Key)
		}
		if d.Adapter == nil {
			for _, n := range f.From {
				if d.endpoint(n) == nil && n != DocGuests && n != DocPools {
					return fmt.Errorf("%s.%s: no endpoint %q", d.Slug, f.Key, n)
				}
			}
		}
	}
	names := map[string]bool{}
	for _, in := range d.Inputs {
		if names[in.Name] || in.Name == "url" || in.Name == "insecure" {
			return fmt.Errorf("%s: input %q twice or reserved", d.Slug, in.Name)
		}
		names[in.Name] = true
	}
	for _, b := range d.Borrow {
		for in := range b.Inputs {
			if !names[in] {
				return fmt.Errorf("%s: borrows into unknown input %q", d.Slug, in)
			}
		}
	}
	return nil
}
