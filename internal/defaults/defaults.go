// Package defaults holds the files a new CHASKI_HOME starts with, and keeps the unchanged ones current after an upgrade.
package defaults

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

//go:embed files
var files embed.FS

// manifestName lists the hash of every default as it was last written, which tells a file the user edited or deleted
// from one that is merely old.
const manifestName = ".defaults.json"

// Install puts the prompt and tools into home. Files the user changed or deleted stay that way. A home without
// config.yaml also gets that and an .env to fill in; both belong to the user from then on. created reports this case.
func Install(home string) (created bool, err error) {
	if err := os.MkdirAll(filepath.Join(home, "tools"), 0o755); err != nil {
		return false, err
	}
	if _, err := os.Lstat(filepath.Join(home, "config.yaml")); errors.Is(err, fs.ErrNotExist) {
		created = true
		// config.yaml comes last, so a start that was cut off is repeated.
		for _, f := range [][2]string{{"env", ".env"}, {"config.yaml", "config.yaml"}} {
			if err := writeNew(f[0], filepath.Join(home, f[1])); err != nil {
				return false, err
			}
		}
	} else if err != nil {
		return false, err
	}

	manifestPath := filepath.Join(home, manifestName)
	installed := map[string]string{}
	raw, err := os.ReadFile(manifestPath)
	if err == nil {
		err = json.Unmarshal(raw, &installed)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("read %s: %w", manifestPath, err)
	}
	changed := false
	err = fs.WalkDir(files, "files", func(path string, d fs.DirEntry, err error) error {
		name := strings.TrimPrefix(path, "files/")
		if err != nil || d.IsDir() || name == "env" || name == "config.yaml" {
			return err
		}
		content, err := files.ReadFile(path)
		if err != nil {
			return err
		}
		target, latest := filepath.Join(home, name), hash(content)
		current, err := os.ReadFile(target)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if installed[name] != "" {
				return nil // deleted by the user
			}
		case err != nil:
			return err
		case hash(current) == latest:
			changed = changed || installed[name] != latest
			installed[name] = latest
			return nil
		case hash(current) != installed[name]:
			return nil // edited by the user
		}
		installed[name], changed = latest, true
		return replace(target, content)
	})
	if err != nil || !changed {
		return created, err
	}
	raw, err = json.MarshalIndent(installed, "", "  ")
	if err != nil {
		return false, err
	}
	return created, replace(manifestPath, raw)
}

// writeNew writes an embedded file that may hold secrets, unless there already is one.
func writeNew(name, target string) error {
	content, err := files.ReadFile("files/" + name)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	return errors.Join(err, f.Close())
}

// replace swaps a file in one step, so that a crash never leaves half of it.
func replace(target string, content []byte) error {
	tmp := target + ".new"
	if err := os.WriteFile(tmp, content, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
