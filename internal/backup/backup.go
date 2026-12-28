// Package backup moves a whole installation in one zip file: the database, the settings with their keys, tools,
// plugins, and the workspace.
package backup

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"
)

const (
	format       = 1
	manifestName = "manifest.json"
	stageName    = ".chaski-import" // new files, before they are moved into place
	oldName      = ".chaski-old"    // the files they replace, until the import is done
)

type manifest struct {
	Format    int        `json:"format"`
	Version   string     `json:"version"`
	CreatedAt time.Time  `json:"created_at"`
	Workspace string     `json:"workspace"` // its path on the machine the backup is from
	Database  store.Dump `json:"database"`
}

// folders are the two trees in a backup, without symbolic links in their paths.
type folders struct{ home, workspace string }

func locate(cfg *config.Config, home string) (folders, error) {
	if cfg.Server.Managed {
		return folders{}, config.ErrManaged
	}
	if filepath.Clean(cfg.Workspace.ConfigDir) != filepath.Clean(home) {
		return folders{}, errors.New("backups need workspace.config_dir to be the folder of config.yaml")
	}
	if err := os.MkdirAll(cfg.Workspace.Path, 0o755); err != nil {
		return folders{}, err
	}
	h, err := filepath.EvalSymlinks(home)
	if err != nil {
		return folders{}, err
	}
	w, err := filepath.EvalSymlinks(cfg.Workspace.Path)
	if err != nil {
		return folders{}, err
	}
	// Everything in the workspace is packed, and replaced by an import, so it must be a folder of its own.
	user, _ := os.UserHomeDir()
	if within(h, w) || w == user || w == "/" {
		return folders{}, fmt.Errorf("the workspace %s also holds files that are not Chaski's; set workspace.path to a folder of its own for backups", w)
	}
	return folders{h, w}, nil
}

// within reports whether path is dir or lies in it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}

// staysHere names what a home keeps to itself: logs, earlier backups, and files of an update or import under way.
func staysHere(name string) bool {
	return name == "logs" || name == "backups" || strings.HasPrefix(name, ".update-") || strings.HasPrefix(name, ".import") || temporary(name)
}

func temporary(name string) bool { return name == stageName || name == oldName }

// FileName is the name to save a new backup under.
func FileName() string { return "chaski-" + time.Now().Format("2006-01-02-150405") + ".zip" }

// Export writes a backup to w. The installation may be in use. After an error, what was written is not a valid zip.
func Export(ctx context.Context, w io.Writer, cfg *config.Config, st *store.Store, home, version string) error {
	at, err := locate(cfg, home)
	if err != nil {
		return err
	}
	z := zip.NewWriter(w)
	m := manifest{Format: format, Version: version, CreatedAt: time.Now().UTC(), Workspace: cfg.Workspace.Path}
	m.Database, err = st.Dump(ctx, func(table string) (io.Writer, error) { return z.Create("db/" + table) })
	if err != nil {
		return err
	}

	vars, err := config.ReadDotEnv(filepath.Join(at.home, ".env"))
	if err != nil {
		return err
	}
	exportedEnv := make(map[string]string, len(vars))
	var env strings.Builder
	for _, name := range slices.Sorted(maps.Keys(vars)) {
		if vars[name] != "" && !config.MachineEnv(name) {
			exportedEnv[name] = vars[name]
			fmt.Fprintf(&env, "%s=%s\n", name, vars[name])
		}
	}

	raw, err := os.ReadFile(filepath.Join(at.home, "config.yaml"))
	if err != nil {
		return err
	}
	if raw, err = cfg.PortableYAML(raw, exportedEnv); err != nil {
		return err
	}
	if err := writeEntry(z, "home/config.yaml", raw); err != nil {
		return err
	}
	if err := writeEntry(z, "home/.env", []byte(env.String())); err != nil {
		return err
	}

	err = addTree(ctx, z, at.home, "home", func(rel, path string) bool {
		return rel == "config.yaml" || rel == ".env" || staysHere(rel) || path == at.workspace
	})
	if err != nil {
		return err
	}
	if err := addTree(ctx, z, at.workspace, "workspace", func(rel, _ string) bool { return temporary(rel) }); err != nil {
		return err
	}
	if raw, err = json.MarshalIndent(m, "", "  "); err != nil {
		return err
	}
	if err := writeEntry(z, manifestName, raw); err != nil {
		return err
	}
	return z.Close()
}

// ExportFile writes a backup to a new file that only the owner can read, since it holds keys and logins.
func ExportFile(ctx context.Context, path string, cfg *config.Config, st *store.Store, home, version string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	err = errors.Join(Export(ctx, f, cfg, st, home, version), f.Close())
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

func writeEntry(z *zip.Writer, name string, data []byte) error {
	h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()}
	h.SetMode(0o600)
	w, err := z.CreateHeader(h)
	if err == nil {
		_, err = w.Write(data)
	}
	return err
}

// addTree adds a folder. Files that go away meanwhile are left out, as are sockets and the like.
func addTree(ctx context.Context, z *zip.Writer, dir, prefix string, skip func(rel, path string) bool) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path != dir {
			return nil
		}
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if skip(rel, path) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		err = addFile(z, path, prefix+"/"+filepath.ToSlash(rel), d)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
}

func addFile(z *zip.Writer, path, name string, d fs.DirEntry) error {
	info, err := d.Info()
	if err != nil {
		return err
	}
	mode := info.Mode()
	if !mode.IsRegular() && !mode.IsDir() && mode&fs.ModeSymlink == 0 {
		return nil
	}
	h, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	h.Name = name
	switch {
	case mode.IsDir():
		h.Name += "/"
		_, err = z.CreateHeader(h)
		return err
	case mode&fs.ModeSymlink != 0:
		target, err := os.Readlink(path)
		if err != nil {
			return err
		}
		w, err := z.CreateHeader(h)
		if err == nil {
			_, err = io.WriteString(w, target)
		}
		return err
	}
	f, err := os.Open(path) // before the header, so that a file that is gone leaves no entry
	if err != nil {
		return err
	}
	defer f.Close()
	h.Method = zip.Deflate
	w, err := z.CreateHeader(h)
	if err == nil {
		_, err = io.Copy(w, f)
	}
	return err
}
