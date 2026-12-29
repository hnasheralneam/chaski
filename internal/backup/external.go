package backup

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"chaski/internal/store"
)

const foldersTree = "folders"

// folder is one outside the workspace that sessions, schedules, or sites use.
type folder struct {
	Path string `json:"path"` // as the database names it
	In   string `json:"in"`   // where its files are in the folders/ tree; one inside another is packed once, with that one
}

// root is the packed folder that f lies in.
func (f folder) root() string {
	name, _, _ := strings.Cut(f.In, "/")
	return name
}

// external sorts the folders the database names into those to pack, by their real path, and says why others stay out.
func (at folders) external(paths []string) (list []folder, roots map[string]string, skipped []string) {
	roots = map[string]string{}
	user, _ := os.UserHomeDir()
	if real, err := filepath.EvalSymlinks(user); err == nil {
		user = real
	}
	type found struct{ path, real string }
	var all []found
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			continue
		}
		real, err := filepath.EvalSymlinks(p)
		if errors.Is(err, fs.ErrNotExist) {
			skipped = append(skipped, p+": the folder is gone")
			continue
		}
		if err != nil {
			skipped = append(skipped, err.Error())
			continue
		}
		if within(real, at.workspace) || within(real, at.home) {
			continue
		}
		info, err := os.Stat(real)
		switch {
		case err != nil:
			skipped = append(skipped, err.Error())
		case !info.IsDir():
			skipped = append(skipped, p+": not a folder")
		case real == "/" || user != "" && within(user, real):
			skipped = append(skipped, p+": it holds a whole home folder or system")
		case slices.ContainsFunc([]string{"/proc", "/sys", "/dev"}, func(dir string) bool { return within(real, dir) }):
			skipped = append(skipped, p+": a system folder")
		default:
			all = append(all, found{p, real})
		}
	}
	slices.SortFunc(all, func(a, b found) int { // a folder comes before those inside it
		if c := strings.Compare(a.real, b.real); c != 0 {
			return c
		}
		return strings.Compare(a.path, b.path)
	})
	for _, f := range all {
		in := ""
		for name, root := range roots {
			if within(f.real, root) {
				rel, _ := filepath.Rel(root, f.real)
				in = path.Join(name, filepath.ToSlash(rel))
			}
		}
		if in == "" {
			in = fmt.Sprintf("%d-%s", len(roots)+1, filepath.Base(f.real))
			roots[in] = f.real
		}
		list = append(list, folder{f.path, in})
	}
	return list, roots, skipped
}

// addExternal packs the folders outside the workspace. What cannot be read is left out and named in the manifest, so
// that one file of another user does not prevent the backup.
func (at folders) addExternal(ctx context.Context, z *zip.Writer, st *store.Store, m *manifest, own func(string) bool) error {
	paths, err := st.UsedFolders(ctx)
	if err != nil {
		return err
	}
	list, roots, skipped := at.external(paths)
	m.Folders, m.Skipped = list, skipped
	if len(list) > 0 {
		m.Format = format
	}
	for name, dir := range roots {
		// The folder itself gets an entry, so that an empty one comes back too.
		h := &zip.FileHeader{Name: foldersTree + "/" + name + "/", Modified: m.CreatedAt}
		h.SetMode(fs.ModeDir | 0o755)
		if _, err := z.CreateHeader(h); err != nil {
			return err
		}
		err := addTree(ctx, z, dir, foldersTree+"/"+name, func(_, p string) bool {
			return p == at.home || p == at.workspace || own(p)
		}, func(p string) { m.Skipped = append(m.Skipped, p+": no permission to read it") })
		if err != nil {
			return err
		}
	}
	for _, s := range m.Skipped {
		log.Printf("export: left out %s", s)
	}
	return nil
}

// place decides where the packed folders go: one that is on this machine already is used as it is, and never changed.
// Others are unpacked to dir, a path in the workspace. It returns those to unpack and the paths that change.
func (m manifest) place(workspace, dir string) (unpack map[string]bool, moves []store.Move) {
	unpack = map[string]bool{}
	targets := map[string]string{}
	for _, f := range m.Folders {
		root := f.root()
		if _, known := targets[root]; !known {
			targets[root] = filepath.Join(workspace, dir, root)
			unpack[root] = true
		}
		if f.In == root && unpack[root] {
			if entries, err := os.ReadDir(f.Path); err == nil && len(entries) > 0 {
				targets[root], unpack[root] = f.Path, false
				log.Printf("import: %s is on this machine already, so it stays as it is", f.Path)
			}
		}
	}
	for _, f := range m.Folders {
		root := f.root()
		rest := strings.TrimPrefix(strings.TrimPrefix(f.In, root), "/")
		moves = append(moves, store.Move{From: f.Path, To: filepath.Join(targets[root], filepath.FromSlash(rest))})
	}
	return unpack, moves
}

func (m manifest) unpackDir() string {
	return "imported-" + m.CreatedAt.UTC().Format(time.DateOnly+"-150405")
}
