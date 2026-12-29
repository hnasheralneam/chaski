package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/config"
	"chaski/internal/store"
	"chaski/internal/store/storetest"
)

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func newHome(t *testing.T, token, extra string) (string, *config.Config) {
	t.Helper()
	home := t.TempDir()
	write(t, filepath.Join(home, "config.yaml"), "server:\n  auth_token: "+token+"\ndatabase:\n  dsn: dsn-"+token+"\n"+extra, 0o600)
	cfg, err := config.Load(filepath.Join(home, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.Workspace.Path, 0o755); err != nil {
		t.Fatal(err)
	}
	return home, cfg
}

func gone(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is there: %v", p, err)
		}
	}
}

func TestMoveToAnotherMachine(t *testing.T) {
	ctx := context.Background()
	t.Setenv("LITELLM_MODEL", "from-env")
	oldStore, newStore := storetest.New(t), storetest.New(t)
	oldHome, oldCfg := newHome(t, "old", "litellm:\n  api_key: ${API_KEY_FROM_DOTENV}\n  models:\n    main:\n      model: ${LITELLM_MODEL}\n")
	ws := oldCfg.Workspace.Path
	sess, err := oldStore.CreateSession(ctx, store.NewSession{Title: "Tab\there \\ and\nlines", WorkspacePath: filepath.Join(ws, "app"), Header: &config.RequestHeader{}})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(oldHome, ".env"), "AUTH_TOKEN=old\nPLUGIN_KEY='k=1'\nAPI_KEY_FROM_DOTENV=secret-from-dotenv\n", 0o600)
	write(t, filepath.Join(oldHome, "credentials.json"), "{}", 0o600)
	write(t, filepath.Join(oldHome, "logs", "chaski.log"), "old log", 0o600)
	write(t, filepath.Join(ws, "app", "run.sh"), "#!/bin/sh", 0o755)
	write(t, filepath.Join(ws, "locked", "f"), "x", 0o444)
	if err := os.Symlink("app/run.sh", filepath.Join(ws, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(ws, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "b.zip")
	if err := ExportFile(ctx, file, oldCfg, oldStore, oldHome, "v1"); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(file); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}

	t.Setenv("LITELLM_MODEL", "")
	home, cfg := newHome(t, "new", "")
	stale, err := newStore.CreateSession(ctx, store.NewSession{Title: "stale", WorkspacePath: "/x", Header: &config.RequestHeader{}})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, ".env"), "AUTH_TOKEN=new\n", 0o600)
	write(t, filepath.Join(home, "logs", "chaski.log"), "new log", 0o600)
	write(t, filepath.Join(cfg.Workspace.Path, "stale"), "x", 0o600)
	before, err := Import(ctx, file, cfg, newStore, home, "v1")
	if err != nil {
		t.Fatal(err)
	}

	nws := cfg.Workspace.Path
	got, err := newStore.GetSession(ctx, sess.ID)
	if err != nil || got.Title != sess.Title || got.WorkspacePath != filepath.Join(nws, "app") {
		t.Errorf("session %+v, %v", got, err)
	}
	if _, err := newStore.GetSession(ctx, stale.ID); err == nil {
		t.Error("the replaced session is still there")
	}
	gone(t, filepath.Join(nws, "stale"), filepath.Join(home, stageName), filepath.Join(home, oldName), filepath.Join(nws, stageName), filepath.Join(nws, oldName))
	if s := read(t, filepath.Join(home, "logs", "chaski.log")); s != "new log" {
		t.Errorf("log %q", s)
	}
	if info, err := os.Stat(filepath.Join(nws, "link")); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("link: %v %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(nws, "empty")); err != nil {
		t.Error(err)
	}
	if env, _ := config.ReadDotEnv(filepath.Join(home, ".env")); env["AUTH_TOKEN"] != "new" || env["PLUGIN_KEY"] != "k=1" || env["API_KEY_FROM_DOTENV"] != "secret-from-dotenv" {
		t.Errorf("env %v", env)
	}
	rawCfg := read(t, filepath.Join(home, "config.yaml"))
	if !strings.Contains(rawCfg, "${API_KEY_FROM_DOTENV}") || strings.Contains(rawCfg, "secret-from-dotenv") {
		t.Errorf("expected API_KEY_FROM_DOTENV to stay as a reference in config.yaml:\n%s", rawCfg)
	}
	reloaded, err := config.Load(filepath.Join(home, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Server.AuthToken != "new" || reloaded.Database.DSN != "dsn-new" || reloaded.LiteLLM.Models["main"].Model != "from-env" {
		t.Errorf("config:\n%s", rawCfg)
	}

	// What was replaced can be brought back the same way.
	if _, err := Import(ctx, before, cfg, newStore, home, "v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := newStore.GetSession(ctx, stale.ID); err != nil {
		t.Error(err)
	}
	read(t, filepath.Join(nws, "stale"))
}

func TestFailedImportChangesNothing(t *testing.T) {
	ctx, st := context.Background(), storetest.New(t)
	home, cfg := newHome(t, "a", "")
	kept, err := st.CreateSession(ctx, store.NewSession{Title: "kept", WorkspacePath: "/x", Header: &config.RequestHeader{}})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(cfg.Workspace.Path, "mine"), "x", 0o600)
	good := filepath.Join(t.TempDir(), "good.zip")
	if err := ExportFile(ctx, good, cfg, st, home, "v1"); err != nil {
		t.Fatal(err)
	}
	// A row that breaks the load, after the tables were dropped.
	bad := rezip(t, good, "db/sessions", "broken\n")
	if _, err := Import(ctx, bad, cfg, st, home, "v1"); err == nil {
		t.Fatal("imported a broken table")
	}
	if _, err := st.GetSession(ctx, kept.ID); err != nil {
		t.Error(err)
	}
	read(t, filepath.Join(cfg.Workspace.Path, "mine"))
	if left, _ := os.ReadDir(filepath.Join(home, "backups")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

// rezip copies a zip, with one entry added or replaced.
func rezip(t *testing.T, path, name, content string) string {
	t.Helper()
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range r.File {
		if f.Name != name {
			if err := z.Copy(f); err != nil {
				t.Fatal(err)
			}
		}
	}
	w, err := z.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(content))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "changed.zip")
	write(t, out, b.String(), 0o600)
	return out
}

func TestCheckRejects(t *testing.T) {
	ctx, st := context.Background(), storetest.New(t)
	home, cfg := newHome(t, "a", "")
	good := filepath.Join(t.TempDir(), "good.zip")
	if err := ExportFile(ctx, good, cfg, st, home, "v1"); err != nil {
		t.Fatal(err)
	}
	if err := Check(good); err != nil {
		t.Fatal(err)
	}
	raw := read(t, good)
	cut := filepath.Join(t.TempDir(), "cut.zip")
	write(t, cut, raw[:len(raw)/2], 0o600)
	for _, p := range []string{
		cut,
		rezip(t, good, "home/../../escape", "x"),
		rezip(t, good, "other/file", "x"),
		rezip(t, good, manifestName, "{}"),
	} {
		if Check(p) == nil {
			t.Errorf("accepted %s", p)
		}
	}
	z, _ := zip.OpenReader(good)
	defer z.Close()
	m, _ := readManifest(&z.Reader)
	m.Database.Migrations = append(m.Database.Migrations, "999_future.sql")
	if err := store.CheckDump(m.Database); !errors.Is(err, store.ErrNewerBackup) {
		t.Error(err)
	}
}

func TestRecoverAfterCrash(t *testing.T) {
	for _, stop := range []string{"while moving old files", "after the new ones came"} {
		t.Run(stop, func(t *testing.T) {
			home, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			at := folders{home, filepath.Join(home, "workspace")}
			write(t, filepath.Join(home, "config.yaml"), "old", 0o600)
			write(t, filepath.Join(home, "logs", "l"), "log", 0o600)
			write(t, filepath.Join(at.workspace, "w"), "old", 0o600)
			for _, dir := range []string{home, at.workspace} {
				write(t, filepath.Join(dir, stageName, "new"), "new", 0o600)
				if err := at.swap(dir); err != nil {
					t.Fatal(err)
				}
			}
			if strings.HasPrefix(stop, "while") {
				old := filepath.Join(at.workspace, oldName)
				for _, step := range []error{
					os.Remove(filepath.Join(old, swappedName)),
					os.Rename(filepath.Join(at.workspace, "new"), filepath.Join(at.workspace, stageName, "new")),
					os.WriteFile(filepath.Join(at.workspace, "unmoved"), nil, 0o600),
				} {
					if step != nil {
						t.Fatal(step)
					}
				}
			}
			if err := Recover(home); err != nil {
				t.Fatal(err)
			}
			if read(t, filepath.Join(home, "config.yaml")) != "old" || read(t, filepath.Join(at.workspace, "w")) != "old" {
				t.Error("old files are not back")
			}
			read(t, filepath.Join(home, "logs", "l"))
			if strings.HasPrefix(stop, "while") {
				read(t, filepath.Join(at.workspace, "unmoved"))
			}
			gone(t, filepath.Join(home, "new"), filepath.Join(at.workspace, "new"), filepath.Join(home, oldName), filepath.Join(at.workspace, oldName))
		})
	}
}

func TestFoldersOutsideTheWorkspace(t *testing.T) {
	ctx := context.Background()
	oldStore, newStore := storetest.New(t), storetest.New(t)
	project := filepath.Join(t.TempDir(), "app") // like a checkout that also holds Chaski's home
	kept := filepath.Join(t.TempDir(), "kept")
	home := filepath.Join(project, "data")
	write(t, filepath.Join(home, "config.yaml"), "server:\n  auth_token: a\n", 0o600)
	cfg, err := config.Load(filepath.Join(home, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	ws := cfg.Workspace.Path
	write(t, filepath.Join(ws, ".chaski", "uploads", "0123456789ab", "report.pdf"), "upload", 0o600)
	write(t, filepath.Join(ws, "site", "index.html"), "in", 0o600)
	write(t, filepath.Join(project, "sub", "main.go"), "code", 0o600)
	write(t, filepath.Join(project, "secret"), "x", 0o000)
	write(t, filepath.Join(kept, "f"), "old", 0o600)
	user, _ := os.UserHomeDir()
	ids := map[string]*store.Session{}
	for _, dir := range []string{project, filepath.Join(project, "sub"), kept, filepath.Join(ws, "site"), user, "/nowhere/at/all"} {
		s, err := oldStore.CreateSession(ctx, store.NewSession{Title: dir, WorkspacePath: dir, Header: &config.RequestHeader{}})
		if err != nil {
			t.Fatal(err)
		}
		ids[dir] = s
	}
	for id, dir := range map[string]string{"inside": filepath.Join(ws, "site"), "outside": filepath.Join(project, "sub")} {
		if _, err := oldStore.UpsertSite(ctx, store.Site{ID: id, Title: id, Kind: "static", RootDir: dir, Visibility: "private"}); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(project, "backup.zip") // must not pack itself
	if err := ExportFile(ctx, file, cfg, oldStore, home, "v1"); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	m, err := readManifest(&z.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Folders) != 3 || !strings.Contains(strings.Join(m.Skipped, "\n"), "/nowhere/at/all") || !strings.Contains(strings.Join(m.Skipped, "\n"), user) {
		t.Errorf("folders %v, skipped %v", m.Folders, m.Skipped)
	}
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, "folders/") && (strings.Contains(f.Name, "backup.zip") || strings.Contains(f.Name, "/data/")) {
			t.Errorf("packed %s", f.Name)
		}
	}

	write(t, filepath.Join(kept, "f"), "mine", 0o600)
	if err := os.Rename(project, project+"-gone"); err != nil {
		t.Fatal(err)
	}
	newHomeDir, newCfg := newHome(t, "new", "")
	if _, err := Import(ctx, filepath.Join(project+"-gone", "backup.zip"), newCfg, newStore, newHomeDir, "v1"); err != nil {
		t.Fatal(err)
	}
	nws := newCfg.Workspace.Path
	folderOf := func(dir string) string {
		s, err := newStore.GetSession(ctx, ids[dir].ID)
		if err != nil {
			t.Fatal(err)
		}
		return s.WorkspacePath
	}
	moved := folderOf(project)
	if filepath.Dir(moved) != filepath.Join(nws, m.unpackDir()) || folderOf(filepath.Join(project, "sub")) != filepath.Join(moved, "sub") {
		t.Errorf("project is at %s, sub at %s", moved, folderOf(filepath.Join(project, "sub")))
	}
	if read(t, filepath.Join(moved, "sub", "main.go")) != "code" || read(t, filepath.Join(nws, ".chaski", "uploads", "0123456789ab", "report.pdf")) != "upload" {
		t.Error("wrong contents")
	}
	if folderOf(kept) != kept || read(t, filepath.Join(kept, "f")) != "mine" {
		t.Error("a folder that was there changed")
	}
	for id, want := range map[string]string{"inside": filepath.Join(nws, "site"), "outside": filepath.Join(moved, "sub")} {
		if s, err := newStore.GetSite(ctx, id); err != nil || s.RootDir != want {
			t.Errorf("site %s: %+v, %v", id, s, err)
		}
	}
}
