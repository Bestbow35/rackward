package faceplate

import (
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/faceplate/catalog"
)

// A look is how a model's front looks (decision 0083), as words:
// the finish colour, then "desk" for a desktop box rather than a rack unit,
// "screen" for a display at the left, and "center" or "right" for where the
// ports sit ("white desk center", "silver screen right").
var (
	finishes  = []string{"black", "graphite", "steel", "blue", "teal", "green", "red", "purple", "beige", "grey", "silver", "white"}
	lookWords = []string{"desk", "screen", "left", "center", "right"}
)

// CheckLook validates the drawing preset used by both faceplates and gear.
func CheckLook(look string) error {
	for i, w := range strings.Fields(look) {
		if i == 0 && !slices.Contains(finishes, w) {
			return fmt.Errorf("look: %q is not a finish (%s)", w, strings.Join(finishes, ", "))
		}
		if i > 0 && !slices.Contains(lookWords, w) {
			return fmt.Errorf("look: %q is not one of %s", w, strings.Join(lookWords, ", "))
		}
	}
	return nil
}

// Looks are the built-in looks (faceplates/_looks.yaml): by catalog slug, and
// a finish per maker for the models that aren't listed.
type Looks struct {
	vendors map[string]string // lower-case maker → look
	models  map[string]string // slug → look
}

// ParseLooks parses _looks.yaml. A model may be listed once.
func ParseLooks(b []byte) (Looks, error) {
	var f struct {
		Vendors map[string]string `yaml:"vendors"`
		Looks   []struct {
			Look   string   `yaml:"look"`
			Models []string `yaml:"models"`
		} `yaml:"looks"`
	}
	l := Looks{vendors: map[string]string{}, models: map[string]string{}}
	if err := yaml.Unmarshal(b, &f); err != nil {
		return l, err
	}
	for v, look := range f.Vendors {
		if err := CheckLook(look); err != nil {
			return l, fmt.Errorf("vendors.%s: %w", v, err)
		}
		l.vendors[strings.ToLower(v)] = look
	}
	for i, g := range f.Looks {
		if err := CheckLook(g.Look); err != nil {
			return l, fmt.Errorf("looks[%d]: %w", i, err)
		}
		for _, m := range g.Models {
			if _, dup := l.models[m]; dup {
				return l, fmt.Errorf("looks[%d]: %s is listed twice", i, m)
			}
			l.models[m] = g.Look
		}
	}
	return l, nil
}

// find is the look of a model: its own, else its maker's finish; "" if neither
// is known. With only the maker's, small says the model looks like a desktop box.
func (l Looks) find(slug, maker string, small bool) string {
	if look := l.models[slug]; look != "" {
		return look
	}
	look := l.vendors[strings.ToLower(maker)]
	if look != "" && small {
		look += " desk"
	}
	return look
}

// desktopSize guesses a model no picture was read for: no rack height, or 1U with
// so few network ports that it is most likely a desktop box. Taller ones are
// rack units whatever their ports (a 2U server has two).
func desktopSize(t *catalog.DeviceType) bool {
	if t == nil {
		return false
	}
	_, ports := splitMgmt(t)
	return t.UHeight == 0 || (t.UHeight < 2 && len(ports) <= 10)
}
