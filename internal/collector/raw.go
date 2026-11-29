package collector

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ParseFunc parses raw bodies recorded from a collector of one kind.
type ParseFunc func(name string, raw Raw) (*Snapshot, error)

var parsers = map[string]ParseFunc{}

// RegisterParser makes a kind's parser available for replaying recordings
// without a config entry (rackward probe -replay, fixture tests).
func RegisterParser(kind string, f ParseFunc) {
	regMu.Lock()
	defer regMu.Unlock()
	parsers[kind] = f
}

// ParserFor returns the replay parser for kind.
func ParserFor(kind string) (ParseFunc, bool) {
	regMu.Lock()
	defer regMu.Unlock()
	f, ok := parsers[kind]
	return f, ok
}

// ReadRaw loads every file under dir into a Raw (keys are slash-separated
// relative paths). Hidden files and README.md are skipped.
func ReadRaw(dir string) (Raw, error) {
	raw := Raw{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if p != dir && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || name == "README.md" {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p) //nolint:gosec // operator-chosen recording directory
		if err != nil {
			return err
		}
		raw[filepath.ToSlash(rel)] = b
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("%s: no recorded files", dir)
	}
	return raw, nil
}

// WriteRaw writes raw under dir, creating directories (mode 0700 / 0600:
// unscrubbed captures hold real addresses).
func WriteRaw(dir string, raw Raw) error {
	for _, k := range raw.Files() {
		if k == "" || strings.Contains(k, "..") || filepath.IsAbs(k) {
			return errors.New("raw: unsafe file name " + k)
		}
		p := filepath.Join(dir, filepath.FromSlash(k))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(p, raw[k], 0o600); err != nil {
			return err
		}
	}
	return nil
}
