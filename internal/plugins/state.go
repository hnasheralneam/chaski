package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// state is what the user decided about the plugins, by plugin ID.
type state struct {
	disabled map[string]bool
	approved map[string]Grant
	// preinstalled plugins came from the organization. They are remembered after the user removes them.
	preinstalled map[string]bool
}

func (s state) clone() state {
	out := state{disabled: maps.Clone(s.disabled), approved: maps.Clone(s.approved), preinstalled: maps.Clone(s.preinstalled)}
	if out.disabled == nil {
		out.disabled = map[string]bool{}
	}
	if out.approved == nil {
		out.approved = map[string]Grant{}
	}
	if out.preinstalled == nil {
		out.preinstalled = map[string]bool{}
	}
	return out
}

type stateFile struct {
	Disabled     []string         `json:"disabled"`
	Approved     map[string]Grant `json:"approved,omitempty"`
	Preinstalled []string         `json:"preinstalled,omitempty"`
}

func loadState(path string) (state, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return state{}.clone(), nil
	}
	if err != nil {
		return state{}, err
	}
	var sf stateFile
	if err := json.Unmarshal(raw, &sf); err != nil {
		// Guessing would turn on plugins the user turned off.
		return state{}, fmt.Errorf("parse %s: %w", path, err)
	}
	out := state{approved: sf.Approved}.clone()
	for _, id := range sf.Disabled {
		out.disabled[id] = true
	}
	for _, id := range sf.Preinstalled {
		out.preinstalled[id] = true
	}
	return out, nil
}

func saveState(path string, s state) error {
	raw, err := json.MarshalIndent(stateFile{
		Disabled:     append([]string{}, slices.Sorted(maps.Keys(s.disabled))...),
		Approved:     s.approved,
		Preinstalled: slices.Sorted(maps.Keys(s.preinstalled)),
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(append(raw, '\n'))
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
