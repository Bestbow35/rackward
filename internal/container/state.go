package container

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Env tells Rackward that it runs under a Supervisor.
const Env = "RACKWARD_CONTAINER"

// Kept is the version that last worked: a copy of its program in the data folder.
type Kept struct {
	Version string    `json:"version"`
	Sum     string    `json:"sha256"`
	At      time.Time `json:"at"`
}

func fileOf(sum string) string { return "rackward-" + sum[:16] }

func (k Kept) file() string { return fileOf(k.Sum) }

// Installed is a release installed from the app (decision 0168). It runs in place of the image's own version while the
// container has the image it was installed over.
type Installed struct {
	Version      string    `json:"version"`
	Sum          string    `json:"sha256"`
	Image        string    `json:"image_sha256"` // the program of that image
	ImageVersion string    `json:"image_version"`
	At           time.Time `json:"at"`
}

// Pending is an installed release that hasn't proved itself yet.
type Pending struct {
	Before *Installed `json:"before,omitempty"` // what to go back to; nil = the image's own version
}

// Failed is the image's version that didn't start.
type Failed struct {
	Version string    `json:"version"`
	Sum     string    `json:"sha256"`
	At      time.Time `json:"at"`
}

// Trying is a new version that hasn't proved itself yet.
type Trying struct {
	Sum    string `json:"sha256"`
	Starts int    `json:"starts"` // that ended without a verdict: the whole container was killed
}

// State is what the Supervisor remembers between starts.
type State struct {
	Good      *Kept      `json:"good,omitempty"`
	Failed    *Failed    `json:"failed,omitempty"`
	Trying    *Trying    `json:"trying,omitempty"`
	Installed *Installed `json:"installed,omitempty"`
	Pending   *Pending   `json:"pending,omitempty"`
	// Held: Good runs in place of the image's own version, which is Failed.
	Held bool `json:"held,omitempty"`
	// Restoring: the database is being put back. Still set at a start, that was cut off.
	Restoring bool `json:"restoring,omitempty"`
	// NotKept says why the running version couldn't be kept: then nothing can be put back after the next update.
	NotKept string `json:"not_kept,omitempty"`
}

// Dir is where the state and the kept version are, for a database at db.
func Dir(db string) string { return filepath.Join(filepath.Dir(db), "versions") }

func stateFile(dir string) string { return filepath.Join(dir, "state.json") }

// ReadState reads the state in dir. None yet is an empty one.
func ReadState(dir string) (State, error) {
	var st State
	b, err := os.ReadFile(stateFile(dir)) // #nosec G304 -- Rackward's own file in its data folder
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return State{}, fmt.Errorf("%s: %w", stateFile(dir), err)
	}
	if st.Good != nil && len(st.Good.Sum) != 64 { // file() cuts it
		st.Good = nil
	}
	if st.Installed != nil && len(st.Installed.Sum) != 64 {
		st.Installed = nil
	}
	if p := st.Pending; p != nil && p.Before != nil && len(p.Before.Sum) != 64 {
		p.Before = nil
	}
	return st, nil
}

func writeState(dir string, st State) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "state-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }() // gone already once renamed
	_, err = f.Write(append(b, '\n'))
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), stateFile(dir))
}

// Status is what the app shows of it.
type Status struct {
	// Failed is set while the version before it runs in its place.
	Failed *FailedStatus `json:"failed,omitempty"`
	// NotKept: why the next update can't be undone by itself.
	NotKept string `json:"not_kept,omitempty"`
	// Image is the version of the container's image, when a release installed from the app runs in its place.
	Image string `json:"image,omitempty"`
}

// FailedStatus is the version that didn't start.
type FailedStatus struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
}

// StatusOf reads the status for a database at db. nil: not running under a Supervisor.
func StatusOf(db string) *Status {
	if os.Getenv(Env) == "" || db == "" {
		return nil
	}
	st, err := ReadState(Dir(db))
	if err != nil {
		return &Status{}
	}
	out := &Status{NotKept: st.NotKept}
	if st.Held && st.Failed != nil {
		out.Failed = &FailedStatus{Version: st.Failed.Version, At: st.Failed.At}
	}
	if st.Installed != nil && !st.Held {
		out.Image = st.Installed.ImageVersion
	}
	return out
}
