// Package sites keeps earlier versions of static sites, so that a site can go back to one.
package sites

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	"sync"
	"unicode/utf8"

	"chaski/internal/store"
)

const (
	keepVersions = 50
	maxFiles     = 5000
	maxBytes     = 200 << 20
)

// ErrNotStatic is returned for a site that a server of its own answers for. Its folder can hold data that changes
// while it runs, so putting old files back there could lose what its users saved.
var ErrNotStatic = errors.New("only static sites have versions")

// Versions saves and restores the files of sites. Contents are stored once each, in files named by their hash.
type Versions struct {
	dir string
	db  *store.Store
	mu  sync.Mutex // versions are saved, restored, and cleaned up one at a time
}

func New(dir string, db *store.Store) *Versions { return &Versions{dir: dir, db: db} }

// Save keeps the present files of a site as a new version. If they are still those of the newest version, it returns
// that one instead.
func (v *Versions) Save(ctx context.Context, site store.Site, note string) (store.SiteVersion, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	saved, err := v.save(ctx, site, note)
	if err != nil {
		return saved, err
	}
	v.prune(ctx, site.ID)
	return saved, nil
}

func (v *Versions) save(ctx context.Context, site store.Site, note string) (store.SiteVersion, error) {
	now, err := v.scan(ctx, site, true)
	if err != nil {
		return now, err
	}
	all, err := v.db.ListSiteVersions(ctx, site.ID)
	if err != nil {
		return now, err
	}
	if len(all) > 0 && all[0].Digest == now.Digest {
		return all[0], nil
	}
	now.Note = strings.TrimSpace(note)
	return v.db.AddSiteVersion(ctx, site.ID, now)
}

// List returns the versions of a site, newest first, and the number of the one that its files are at now. That is 0 if
// they were changed since, or cannot be read.
func (v *Versions) List(ctx context.Context, site store.Site) ([]store.SiteVersion, int, error) {
	all, err := v.db.ListSiteVersions(ctx, site.ID)
	if err != nil || len(all) == 0 || site.Kind != "static" {
		return all, 0, err
	}
	now, err := v.scan(ctx, site, false)
	if err != nil {
		return all, 0, ctx.Err()
	}
	for _, old := range all {
		if old.Digest == now.Digest {
			return all, old.Number, nil
		}
	}
	return all, 0, nil
}

// Restore puts the files of a version back in the folder of the site and removes the others, except those that
// versions leave out. The present files are saved first, and the result becomes the newest version.
func (v *Versions) Restore(ctx context.Context, site store.Site, number int) (store.SiteVersion, error) {
	var none store.SiteVersion
	if site.Kind != "static" {
		return none, ErrNotStatic
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	target, err := v.db.SiteVersion(ctx, site.ID, number)
	if err != nil {
		return none, err
	}
	for name, sha := range target.Files {
		if _, err := os.Stat(v.path(sha)); err != nil {
			return none, fmt.Errorf("the saved copy of %s is missing: %w", name, err)
		}
	}
	if site.RootDir == "" {
		return none, errors.New("the site has no folder")
	}
	if err := os.MkdirAll(site.RootDir, 0o755); err != nil {
		return none, err
	}
	now, err := v.scan(ctx, site, false)
	if err != nil {
		return none, fmt.Errorf("the present files cannot be saved first: %w", err)
	}
	if len(now.Files) > 0 {
		if _, err := v.save(ctx, site, fmt.Sprintf("Before going back to version %d", number)); err != nil {
			return none, fmt.Errorf("the present files cannot be saved first: %w", err)
		}
	}
	// From here on, stopping halfway would leave a mix of two versions.
	ctx = context.WithoutCancel(ctx)
	if err := v.write(site.RootDir, now.Files, target.Files); err != nil {
		return none, fmt.Errorf("the site is only partly restored; its earlier files are saved as a version: %w", err)
	}
	restored, err := v.save(ctx, site, fmt.Sprintf("Went back to version %d", number))
	if err != nil {
		return none, err
	}
	v.prune(ctx, site.ID)
	return restored, v.db.TouchSite(ctx, site.ID)
}

// write turns the files of a folder from one set into another.
func (v *Versions) write(dir string, from, to map[string]string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for name := range from {
		if _, keep := to[name]; keep {
			continue
		}
		if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		// Folders that are empty now go too; Remove refuses the others.
		for parent := path.Dir(name); parent != "." && root.Remove(parent) == nil; parent = path.Dir(parent) {
		}
	}
	for _, name := range slices.Sorted(maps.Keys(to)) {
		if from[name] == to[name] {
			continue
		}
		if err := v.writeFile(root, name, to[name]); err != nil {
			return err
		}
	}
	return nil
}

func (v *Versions) writeFile(root *os.Root, name, sha string) error {
	src, err := os.Open(v.path(sha))
	if err != nil {
		return err
	}
	defer src.Close()
	if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if fi, err := root.Stat(name); err == nil {
		mode = fi.Mode().Perm()
	}
	// Moved into place whole, so that nobody is served half a file.
	tmp := path.Join(path.Dir(name), ".chaski-restore-"+sha[:12])
	dst, err := root.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if err = errors.Join(err, dst.Close()); err == nil {
		err = root.Rename(tmp, name)
	}
	if err != nil {
		_ = root.Remove(tmp)
	}
	return err
}

// Open opens a file of a version. A folder stands for its index.html. It also returns the path of the file it opened.
func (v *Versions) Open(version store.SiteVersion, name string) (*os.File, string, error) {
	name = path.Clean(name)
	for _, p := range []string{name, path.Join(name, "index.html")} {
		if sha, ok := version.Files[p]; ok {
			f, err := os.Open(v.path(sha))
			return f, p, err
		}
	}
	return nil, name, fs.ErrNotExist
}

// Clean deletes stored contents that no version has any more. It runs after versions or sites were deleted.
func (v *Versions) Clean(ctx context.Context) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.clean(ctx)
}

func (v *Versions) clean(ctx context.Context) {
	used, err := v.db.SiteVersionFiles(ctx)
	if err != nil {
		log.Printf("clean up site versions: %v", err)
		return
	}
	keep := make(map[string]bool, len(used))
	for _, sha := range used {
		keep[sha] = true
	}
	entries, _ := os.ReadDir(v.dir) // there is none before the first version
	for _, e := range entries {
		if !keep[e.Name()] {
			_ = os.Remove(filepath.Join(v.dir, e.Name()))
		}
	}
}

// prune drops the oldest versions of a site. A failure is only logged, because the next save tries again.
func (v *Versions) prune(ctx context.Context, siteID string) {
	gone, err := v.db.PruneSiteVersions(ctx, siteID, keepVersions)
	if err != nil {
		log.Printf("delete old versions of site %s: %v", siteID, err)
	} else if gone {
		v.clean(ctx)
	}
}

// SaveFirst gives sites that were published before versions were kept their first one.
func (v *Versions) SaveFirst(ctx context.Context) {
	ids, err := v.db.SitesWithoutVersions(ctx)
	if err != nil {
		log.Printf("list sites without versions: %v", err)
		return
	}
	for _, id := range ids {
		site, err := v.db.GetSite(ctx, id)
		if err != nil {
			continue
		}
		if _, err := v.Save(ctx, site, ""); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("save the first version of site %s: %v", id, err)
		}
	}
}

func (v *Versions) path(sha string) string { return filepath.Join(v.dir, sha) }

// leftOut names what is not part of a version: hidden files, which can hold secrets, and installed packages.
func leftOut(name string) bool {
	return name == "node_modules" || strings.HasPrefix(name, ".") && name != ".well-known"
}

// scan reads the files of a site as a version. With keep it also stores their contents.
func (v *Versions) scan(ctx context.Context, site store.Site, keep bool) (store.SiteVersion, error) {
	out := store.SiteVersion{Files: map[string]string{}}
	if site.Kind != "static" {
		return out, ErrNotStatic
	}
	root, err := os.OpenRoot(site.RootDir)
	if err != nil {
		return out, err
	}
	defer root.Close()
	if keep {
		if err := os.MkdirAll(v.dir, 0o700); err != nil {
			return out, err
		}
	}
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if leftOut(d.Name()) || !utf8.ValidString(name) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		// Links that lead out of the folder fail here. They are not served either.
		fi, err := root.Stat(name)
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		if len(out.Files) == maxFiles {
			return fmt.Errorf("the folder has more than %d files", maxFiles)
		}
		if out.ByteSize+fi.Size() > maxBytes {
			return fmt.Errorf("the folder is larger than %d MB", maxBytes>>20)
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		sha, size, err := v.read(f, keep)
		if err != nil {
			return err
		}
		out.Files[name] = sha
		out.ByteSize += size
		return nil
	})
	out.FileCount = len(out.Files)
	sum := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(out.Files)) {
		fmt.Fprintf(sum, "%s\x00%s\n", name, out.Files[name])
	}
	out.Digest = hex.EncodeToString(sum.Sum(nil))
	return out, err
}

// read hashes a file, and stores its content if keep is set and it is not there yet.
func (v *Versions) read(f *os.File, keep bool) (string, int64, error) {
	sum := sha256.New()
	size, err := io.Copy(sum, f)
	sha := hex.EncodeToString(sum.Sum(nil))
	if err != nil || !keep {
		return sha, size, err
	}
	if _, err := os.Stat(v.path(sha)); err == nil {
		return sha, size, nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", 0, err
	}
	tmp, err := os.CreateTemp(v.dir, "put-*")
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(tmp.Name())
	// The file may have changed since it was hashed, so what counts is what is written.
	sum.Reset()
	size, err = io.Copy(io.MultiWriter(tmp, sum), f)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return "", 0, err
	}
	sha = hex.EncodeToString(sum.Sum(nil))
	return sha, size, os.Rename(tmp.Name(), v.path(sha))
}
