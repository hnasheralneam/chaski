package sites_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"chaski/internal/sites"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
)

type fixture struct {
	t     *testing.T
	st    *store.Store
	v     *sites.Versions
	site  store.Site
	blobs string
}

func setup(t *testing.T) *fixture {
	st, blobs := storetest.New(t), filepath.Join(t.TempDir(), "sites")
	site, err := st.UpsertSite(context.Background(), store.Site{ID: "demo", Kind: "static", RootDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t, st, sites.New(blobs, st), site, blobs}
}

func (f *fixture) write(name, text string) {
	f.t.Helper()
	path := filepath.Join(f.site.RootDir, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o644)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) remove(name string) {
	f.t.Helper()
	if err := os.RemoveAll(filepath.Join(f.site.RootDir, name)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) has(name, want string) {
	f.t.Helper()
	got, err := os.ReadFile(filepath.Join(f.site.RootDir, name))
	if err != nil || string(got) != want {
		f.t.Fatalf("%s = %q, %v; want %q", name, got, err, want)
	}
}

func (f *fixture) gone(name string) {
	f.t.Helper()
	if _, err := os.Lstat(filepath.Join(f.site.RootDir, name)); !os.IsNotExist(err) {
		f.t.Fatalf("%s is still there (%v)", name, err)
	}
}

func (f *fixture) save(want int) {
	f.t.Helper()
	got, err := f.v.Save(context.Background(), f.site, "")
	if err != nil || got.Number != want {
		f.t.Fatalf("saved version %d, %v; want %d", got.Number, err, want)
	}
}

func (f *fixture) restore(number, want int) {
	f.t.Helper()
	got, err := f.v.Restore(context.Background(), f.site, number)
	if err != nil || got.Number != want {
		f.t.Fatalf("going back to %d gave version %d, %v; want %d", number, got.Number, err, want)
	}
}

func (f *fixture) current(count, want int) {
	f.t.Helper()
	all, current, err := f.v.List(context.Background(), f.site)
	if err != nil || len(all) != count || current != want {
		f.t.Fatalf("%d versions, current %d, %v; want %d and %d", len(all), current, err, count, want)
	}
}

func TestGoingBackLosesNothing(t *testing.T) {
	f := setup(t)
	f.write("index.html", "one")
	f.write("css/old.css", "old")
	f.write("page", "a file")
	f.save(1)
	f.save(1) // nothing changed

	f.write("index.html", "two")
	f.remove("css")
	f.remove("page")
	f.write("page/deep/new.js", "new")
	f.save(2)
	f.current(2, 2)

	f.write("index.html", "unpublished")
	f.write(".env", "secret")
	f.write("node_modules/x.js", "package")
	f.current(2, 0)

	f.restore(1, 4) // 3 holds what was not published
	f.has("index.html", "one")
	f.has("css/old.css", "old")
	f.has("page", "a file")
	f.has(".env", "secret")
	f.has("node_modules/x.js", "package")
	f.current(4, 4)

	f.restore(3, 5)
	f.has("index.html", "unpublished")
	f.has("page/deep/new.js", "new")
	f.gone("css")
	f.restore(3, 5) // it is there already

	f.remove(".")
	f.restore(1, 6) // the whole folder was deleted
	f.has("css/old.css", "old")
}

func TestLinksOutOfTheFolderAreNotSaved(t *testing.T) {
	f := setup(t)
	secret := filepath.Join(t.TempDir(), "secret")
	if err := errors.Join(os.WriteFile(secret, []byte("secret"), 0o600), os.Symlink(secret, filepath.Join(f.site.RootDir, "link"))); err != nil {
		t.Fatal(err)
	}
	f.write("index.html", "one")
	f.save(1)
	if v, err := f.st.SiteVersion(context.Background(), "demo", 1); err != nil || len(v.Files) != 1 {
		t.Fatalf("saved %v, %v", v.Files, err)
	}
}

func TestRestoreRefusesBeforeItChangesAnything(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.write("index.html", "one")
	f.save(1)
	f.write("index.html", "two")
	if _, err := f.v.Restore(ctx, f.site, 9); !errors.Is(err, store.ErrSiteVersionNotFound) {
		t.Fatal(err)
	}
	server := f.site
	server.Kind = "server"
	if _, err := f.v.Restore(ctx, server, 1); !errors.Is(err, sites.ErrNotStatic) {
		t.Fatal(err)
	}
	if err := os.RemoveAll(f.blobs); err != nil {
		t.Fatal(err)
	}
	if _, err := f.v.Restore(ctx, f.site, 1); err == nil {
		t.Fatal("restored a version whose contents are missing")
	}
	f.has("index.html", "two")
}

func TestOldVersionsAndTheirContentsAreDeleted(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for i := 1; i <= 52; i++ {
		f.write("index.html", fmt.Sprint(i))
		f.save(i)
	}
	stored := func(want int) {
		t.Helper()
		if entries, err := os.ReadDir(f.blobs); err != nil || len(entries) != want {
			t.Fatalf("%d stored contents, %v; want %d", len(entries), err, want)
		}
	}
	stored(50)
	f.current(50, 52)

	// Saving the present files first pushes out the version that is being restored.
	f.write("index.html", "unpublished")
	f.restore(3, 54)
	f.has("index.html", "3")

	if err := f.st.DeleteSite(ctx, "demo"); err != nil {
		t.Fatal(err)
	}
	f.v.Clean(ctx)
	stored(0)
}

func TestSaveFirst(t *testing.T) {
	f := setup(t)
	f.write("index.html", "one")
	f.v.SaveFirst(context.Background())
	f.v.SaveFirst(context.Background())
	f.current(1, 1)
}
