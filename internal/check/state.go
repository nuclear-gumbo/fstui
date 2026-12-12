// SPDX-License-Identifier: GPL-3.0-or-later

package check

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/nuclear-gumbo/fstui/internal/statedir"
)

// StateName is the state file, in the directory fstui check is given
// (check/ in the state directory).
const StateName = "state.json"

const stateVersion = 1

// State is what fstui check remembers between runs: the last kernel
// event it looked at and the boot it belongs to, and the problems open
// at the last run, by key, for --new. State files of fstui before 0.12
// also hold what was told to channels; that is ignored.
type State struct {
	Version int `json:"version"`
	// Boot is the kernel's boot ID: event IDs start again after a reboot.
	Boot      string          `json:"boot"`
	LastEvent uint64          `json:"last_event"`
	Open      map[string]Open `json:"open,omitempty"`
}

// Open is a problem as it was at the last run: its state (what must
// change for it to be new again, problem.Problem's) and its text.
type Open struct {
	State string `json:"state"`
	Text  string `json:"text"`
}

// LoadState reads the state file in dir; a missing file is an empty
// state, as on the first run.
func LoadState(dir string) (State, error) {
	s := State{Version: stateVersion}
	if err := statedir.Check(dir); errors.Is(err, fs.ErrNotExist) {
		return s, nil
	} else if err != nil {
		return s, fmt.Errorf("state: %w", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, StateName)) //nolint:gosec // in fstui's own private directory
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("state: %w", err)
	}
	var got State
	if err := json.Unmarshal(b, &got); err != nil || got.Version != stateVersion {
		return s, fmt.Errorf("state: %s is not a state file of this fstui; it is replaced on the next run", filepath.Join(dir, StateName))
	}
	return got, nil
}

// Save writes the state to dir.
func (s State) Save(dir string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	if err := statedir.WriteFile(dir, StateName, b); err != nil {
		return fmt.Errorf("state: %w", err)
	}
	return nil
}
