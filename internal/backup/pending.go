package backup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"
)

// A running Chaski cannot replace its own data, so it leaves the backup here and restarts.
const (
	pendingName = ".import.zip"
	resultName  = ".import-result.json"
)

// Result says how the last import that was started in the browser went.
type Result struct {
	At     time.Time `json:"at"`
	Error  string    `json:"error,omitempty"`
	Before string    `json:"before,omitempty"` // the backup of what was there before
}

// Stage checks a backup and keeps it for the next start to import.
func Stage(r io.Reader, cfg *config.Config, home string) error {
	if _, err := locate(cfg, home); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(home, ".import-*.tmp") // readable by the owner only
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, r)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	if err := Check(tmp.Name()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(home, pendingName))
}

// Pending reports whether a backup waits to be imported.
func Pending(home string) bool {
	_, err := os.Lstat(filepath.Join(home, pendingName))
	return err == nil
}

// ImportPending imports the waiting backup and records the result. It is tried once, unless ctx ends first.
func ImportPending(ctx context.Context, cfg *config.Config, st *store.Store, home, version string) error {
	path := filepath.Join(home, pendingName)
	before, err := Import(ctx, path, cfg, st, home, version)
	if err != nil && ctx.Err() != nil {
		return err
	}
	res := Result{At: time.Now().UTC(), Before: before}
	if err != nil {
		res.Error = err.Error()
	}
	raw, merr := json.Marshal(res)
	return errors.Join(err, merr, os.WriteFile(filepath.Join(home, resultName), raw, 0o600), os.Remove(path))
}

// LastResult returns nil if no import was started in the browser yet.
func LastResult(home string) (*Result, error) {
	raw, err := os.ReadFile(filepath.Join(home, resultName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var res Result
	return &res, json.Unmarshal(raw, &res)
}
