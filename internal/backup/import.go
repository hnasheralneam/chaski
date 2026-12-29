package backup

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"chaski/internal/config"
	"chaski/internal/store"
)

var errNotBackup = errors.New("this is not a complete Chaski backup")

// Check reads a whole backup and says what keeps this version from importing it, if anything.
func Check(path string) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return errNotBackup
	}
	defer z.Close()
	if _, err := readManifest(&z.Reader); err != nil {
		return err
	}
	for _, f := range z.File {
		if _, _, err := split(f.Name); err != nil {
			return err
		}
		r, err := f.Open()
		if err == nil {
			_, err = io.Copy(io.Discard, r) // compares the checksum at the end
			r.Close()
		}
		if err != nil {
			return fmt.Errorf("the backup is damaged: %s: %w", f.Name, err)
		}
	}
	return nil
}

func readManifest(z *zip.Reader) (manifest, error) {
	var m manifest
	f, err := z.Open(manifestName)
	if err != nil {
		return m, errNotBackup
	}
	defer f.Close()
	if err := json.NewDecoder(f).Decode(&m); err != nil || m.Format < 1 {
		return m, errNotBackup
	}
	if m.Format > format {
		return m, store.ErrNewerBackup
	}
	for table := range m.Database.Columns {
		if _, err := fs.Stat(z, "db/"+table); err != nil {
			return m, errNotBackup
		}
	}
	for _, f := range m.Folders {
		if !filepath.IsAbs(f.Path) || f.In == "" || !filepath.IsLocal(filepath.FromSlash(f.In)) || path.Clean(f.In) != f.In || f.In == "." {
			return m, fmt.Errorf("the backup has an unexpected folder %q", f.Path)
		}
	}
	return m, store.CheckDump(m.Database)
}

// split takes the name of an entry apart into its tree and the path in it.
func split(name string) (tree, rel string, err error) {
	if name == manifestName {
		return "", "", nil
	}
	tree, rel, _ = strings.Cut(strings.TrimSuffix(name, "/"), "/")
	if !filepath.IsLocal(filepath.FromSlash(rel)) || !slices.Contains([]string{"home", "workspace", "db", foldersTree}, tree) {
		return "", "", fmt.Errorf("the backup has an unexpected file %q", name)
	}
	return tree, filepath.FromSlash(rel), nil
}

// Import replaces the installation with a backup. Chaski must not be running on it. What was there before goes to a
// backup of its own, whose path is returned; folders outside the workspace are not in it, as they stay as they are. After an error, everything is as it was.
func Import(ctx context.Context, path string, cfg *config.Config, st *store.Store, home, version string) (before string, err error) {
	at, err := locate(cfg, home)
	if err != nil {
		return "", err
	}
	if err := Check(path); err != nil {
		return "", err
	}
	if err := Recover(home); err != nil {
		return "", err
	}
	dirs := []string{at.home, at.workspace}
	for _, dir := range dirs { // left over if an earlier import was cut off
		removeTree(filepath.Join(dir, stageName))
		removeTree(filepath.Join(dir, oldName))
	}

	if err := os.MkdirAll(filepath.Join(at.home, "backups"), 0o700); err != nil {
		return "", err
	}
	before = filepath.Join(at.home, "backups", "before-import-"+time.Now().Format("2006-01-02-150405.000")+".zip")
	if err := exportFile(ctx, before, cfg, st, home, version, false); err != nil {
		return "", fmt.Errorf("back up the current data first: %w", err)
	}
	undone := true
	defer func() {
		if err != nil && undone { // nothing changed, so there is nothing to go back to
			_ = os.Remove(before)
			before = ""
		}
	}()

	z, err := zip.OpenReader(path)
	if err != nil {
		return before, err
	}
	defer z.Close()
	m, err := readManifest(&z.Reader)
	if err != nil {
		return before, err
	}
	defer func() {
		for _, dir := range dirs {
			removeTree(filepath.Join(dir, stageName))
		}
	}()
	for i, tree := range []string{"home", "workspace"} {
		if err := extract(ctx, &z.Reader, tree, filepath.Join(dirs[i], stageName), nil); err != nil {
			return before, err
		}
	}
	unpack, moves := m.place(cfg.Workspace.Path, m.unpackDir())
	if slices.Contains(slices.Collect(maps.Values(unpack)), true) {
		dir := filepath.Join(at.workspace, stageName, m.unpackDir())
		if err := extract(ctx, &z.Reader, foldersTree, dir, func(rel string) bool {
			root, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
			return !unpack[root]
		}); err != nil {
			return before, err
		}
	}
	if m.Workspace != "" {
		moves = append(moves, store.Move{From: m.Workspace, To: cfg.Workspace.Path})
	}
	if err := adopt(at.home); err != nil {
		return before, err
	}

	open := func(table string) (io.ReadCloser, error) { return z.Open("db/" + table) }
	err = st.Restore(ctx, m.Database, open, moves, func() error {
		// The home goes first and comes back last: its journal says that an import is under way.
		if err := at.swap(at.home); err != nil {
			return err
		}
		return at.swap(at.workspace)
	})
	if err != nil {
		if back := at.undo(); back != nil {
			undone = false
			err = errors.Join(err, back)
		}
		return before, err
	}
	// From here on, Recover must not bring the old files back.
	finished := filepath.Join(at.home, stageName, oldName)
	if err := os.Rename(filepath.Join(at.home, oldName), finished); err != nil {
		undone = false
		return before, err
	}
	removeTree(filepath.Join(at.workspace, oldName))
	return before, nil
}

// extract unpacks one tree, without what skip names. os.Root keeps every file inside dir, and links come last so that nothing is written
// through them.
func extract(ctx context.Context, z *zip.Reader, tree, dir string, skip func(rel string) bool) error {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var links, folders []*zip.File
	for _, f := range z.File {
		in, rel, err := split(f.Name)
		if err != nil {
			return err
		}
		if in != tree || skip != nil && skip(rel) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		switch mode := f.Mode(); {
		case mode.IsDir():
			folders = append(folders, f)
			err = root.MkdirAll(rel, 0o755)
		case mode&fs.ModeSymlink != 0:
			links = append(links, f)
		case mode.IsRegular():
			err = extractFile(root, f, rel)
		}
		if err != nil {
			return err
		}
	}
	for _, f := range links {
		_, rel, _ := split(f.Name)
		r, err := f.Open()
		if err != nil {
			return err
		}
		target, err := io.ReadAll(io.LimitReader(r, 64<<10))
		r.Close()
		if err != nil {
			return err
		}
		if err := root.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
			return err
		}
		if err := root.Symlink(string(target), rel); err != nil {
			return err
		}
	}
	// A folder may be read-only, so its mode is set once it is full, and after those inside it.
	for _, f := range slices.Backward(folders) {
		_, rel, _ := split(f.Name)
		if err := root.Chmod(rel, f.Mode().Perm()); err != nil {
			return err
		}
	}
	return nil
}

func extractFile(root *os.Root, f *zip.File, rel string) error {
	if err := root.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
		return err
	}
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	if err := errors.Join(err, w.Chmod(f.Mode().Perm()), w.Close()); err != nil {
		return err
	}
	return root.Chtimes(rel, f.Modified, f.Modified)
}

// adopt gives the unpacked config.yaml and .env this machine's address, database, token, and folders.
func adopt(home string) error {
	stage := filepath.Join(home, stageName)
	own, err := os.ReadFile(filepath.Join(home, "config.yaml"))
	if err != nil {
		return err
	}
	imported, err := os.ReadFile(filepath.Join(stage, "config.yaml"))
	if err != nil {
		return errNotBackup
	}
	merged, err := config.AdoptYAML(imported, own)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, "config.yaml"), merged, 0o600); err != nil {
		return err
	}

	mine, err := config.ReadDotEnv(filepath.Join(home, ".env"))
	if err != nil {
		return err
	}
	vars, err := config.ReadDotEnv(filepath.Join(stage, ".env"))
	if err != nil {
		return err
	}
	for name := range vars {
		if config.MachineEnv(name) {
			delete(vars, name)
		}
	}
	for name, v := range mine {
		if config.MachineEnv(name) {
			vars[name] = v
		}
	}
	var b strings.Builder
	b.WriteString("# From an imported backup. The database address, access token, and CHASKI_ and DESKTOP_ values are this machine's own.\n")
	for _, name := range slices.Sorted(maps.Keys(vars)) {
		fmt.Fprintf(&b, "%s=%s\n", name, vars[name])
	}
	return os.WriteFile(filepath.Join(stage, ".env"), []byte(b.String()), 0o600)
}

const (
	journalName = ".chaski-journal" // in the home's old files: which folders an import is changing
	swappedName = ".chaski-swapped" // in a folder's old files: all of them are there
)

// keeps reports whether an entry at the top of a folder stays through an import.
func (at folders) keeps(dir, name string) bool {
	if dir == at.workspace {
		return temporary(name)
	}
	return staysHere(name) || within(at.workspace, filepath.Join(at.home, name))
}

// swap moves the files of dir aside and the unpacked ones into their place.
func (at folders) swap(dir string) error {
	stage, old := filepath.Join(dir, stageName), filepath.Join(dir, oldName)
	if err := os.Mkdir(old, 0o700); err != nil {
		return err
	}
	if dir == at.home {
		raw, err := json.Marshal(at.workspace)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(old, journalName), raw, 0o600); err != nil {
			return err
		}
	}
	if err := at.move(dir, dir, old); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(old, swappedName), nil, 0o600); err != nil {
		return err
	}
	return at.move(dir, stage, dir)
}

func (at folders) move(dir, from, to string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if at.keeps(dir, e.Name()) {
			continue
		}
		if err := os.Rename(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (at folders) undo() error {
	if err := at.putBack(at.workspace); err != nil {
		return err
	}
	return at.putBack(at.home)
}

// putBack undoes swap, also one that was cut off, and can itself be repeated.
func (at folders) putBack(dir string) error {
	old := filepath.Join(dir, oldName)
	moved, err := os.ReadDir(old)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(old, swappedName)); err == nil {
		imported, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range imported {
			if !at.keeps(dir, e.Name()) {
				removeTree(filepath.Join(dir, e.Name()))
			}
		}
		if err := os.Remove(filepath.Join(old, swappedName)); err != nil {
			return err
		}
	}
	for _, e := range moved {
		if e.Name() == journalName || e.Name() == swappedName {
			continue
		}
		if err := os.Rename(filepath.Join(old, e.Name()), filepath.Join(dir, e.Name())); err != nil {
			return fmt.Errorf("put back %s: %w", e.Name(), err)
		}
	}
	return os.RemoveAll(old)
}

// Recover puts the files back that an import had moved aside when it was cut off. The database needs nothing, as its
// part was never committed. It must run before anything reads the home.
func Recover(home string) error {
	raw, err := os.ReadFile(filepath.Join(home, oldName, journalName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(raw) == 0 { // it stopped before it moved anything
		return os.RemoveAll(filepath.Join(home, oldName))
	}
	var at folders
	if err := json.Unmarshal(raw, &at.workspace); err != nil {
		return fmt.Errorf("read the journal of the import that was cut off: %w", err)
	}
	if at.home, err = filepath.EvalSymlinks(home); err != nil {
		return err
	}
	return at.undo()
}

// removeTree also removes read-only folders, such as those of Go's module cache.
func removeTree(path string) {
	if os.RemoveAll(path) == nil {
		return
	}
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	if err := os.RemoveAll(path); err != nil {
		log.Printf("remove %s: %v", path, err)
	}
}
