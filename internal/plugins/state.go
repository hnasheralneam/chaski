package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

type stateFile struct {
	Disabled []string `json:"disabled"`
}

func loadState(path string) (map[string]bool, error) {
	out := map[string]bool{}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	var sf stateFile
	if err := json.Unmarshal(raw, &sf); err != nil {
		// Guessing would turn on plugins the user turned off.
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	for _, id := range sf.Disabled {
		out[id] = true
	}
	return out, nil
}

func saveState(path string, disabled []string) error {
	raw, err := json.MarshalIndent(stateFile{Disabled: disabled}, "", "  ")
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
