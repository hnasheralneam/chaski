package plugins

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

type tarFile struct {
	name string
	body string
	mode int64
}

func makeRepoTarball(t *testing.T, files []tarFile) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		mode := f.mode
		if mode == 0 {
			mode = 0o644
		}
		hdr := &tar.Header{
			Name:     f.name,
			Mode:     mode,
			Size:     int64(len(f.body)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(f.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCatalogAndInstallOfficial(t *testing.T) {
	var hits atomic.Int32
	archive := makeRepoTarball(t, []tarFile{
		{name: "chaski-main/README.md", body: "root readme"},
		{name: "chaski-main/plugins/README.md", body: "official plugins"},
		{name: "chaski-main/plugins/weather/plugin.json", body: `{"name":"Weather","description":"Check forecasts","icon":"cloud","env":["WEATHER_KEY"]}`},
		{name: "chaski-main/plugins/weather/skill.md", body: "# Weather skill"},
		{name: "chaski-main/plugins/weather/ui/index.html", body: "<h1>Weather</h1>"},
		{name: "chaski-main/plugins/weather/tools/forecast.json", body: `{"name":"weather_forecast","description":"Get forecast","handler":"exec","command":["./bin/run.sh"],"parameters":{"type":"object"}}`},
		{name: "chaski-main/plugins/weather/tools/refresh.json", body: `{"name":"weather_refresh","description":"Refresh UI","handler":"exec","command":["./bin/run.sh"],"parameters":{"type":"object"},"ui_only":true}`},
		{name: "chaski-main/plugins/weather/tools/bin/run.sh", body: "#!/bin/sh\necho ok\n", mode: 0o755},
		{name: "chaski-main/plugins/notes/plugin.json", body: `{"name":"Notes","description":"Quick notes"}`},
		{name: "chaski-main/plugins/not-a-plugin/hello.txt", body: "ignored because no plugin.json"},
		{name: "chaski-main/plugins/Bad_ID/plugin.json", body: `{"name":"Bad"}`},
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	home := t.TempDir()
	mgr, err := New(home)
	if err != nil {
		t.Fatal(err)
	}
	mgr.CatalogURL = srv.URL
	var changes atomic.Int32
	mgr.OnChange = func() { changes.Add(1) }

	// 1. List catalog.
	res, err := mgr.Catalog(context.Background(), false)
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	if len(res.Plugins) != 2 {
		t.Fatalf("expected 2 official plugins, got %d: %+v", len(res.Plugins), res.Plugins)
	}
	if res.Plugins[0].ID != "notes" || res.Plugins[1].ID != "weather" {
		t.Fatalf("unexpected plugin order: %+v", res.Plugins)
	}
	w := res.Plugins[1]
	if !w.HasUI || !w.HasSkill || w.Installed || len(w.Tools) != 1 || w.Tools[0] != "weather_forecast" || len(w.Actions) != 1 || w.Actions[0] != "weather_refresh" || len(w.Env) != 1 || w.Env[0] != "WEATHER_KEY" {
		t.Fatalf("unexpected weather catalog entry: %+v", w)
	}

	// Second call uses cache (hits stays 1).
	if _, err := mgr.Catalog(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected cached catalog (1 hit), got %d", hits.Load())
	}

	// 2. Install weather.
	if err := mgr.InstallOfficial(context.Background(), "weather"); err != nil {
		t.Fatalf("InstallOfficial(weather): %v", err)
	}
	if changes.Load() == 0 {
		t.Fatalf("expected OnChange to fire after install")
	}

	// Verify executable bit preserved.
	info, err := os.Stat(filepath.Join(home, "plugins", "weather", "tools", "bin", "run.sh"))
	if err != nil {
		t.Fatalf("stat run.sh: %v", err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("expected run.sh to be executable, got mode %o", info.Mode().Perm())
	}

	// Verify catalog now reports weather as installed (even from cache).
	res, err = mgr.Catalog(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Plugins[1].Installed || res.Plugins[0].Installed {
		t.Fatalf("expected weather installed and notes not installed: %+v", res.Plugins)
	}

	// 3. Reinstall preserves state/ directory.
	stateFile := filepath.Join(home, "plugins", "weather", "state", "saved.txt")
	if err := os.MkdirAll(filepath.Dir(stateFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stateFile, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := mgr.InstallOfficial(context.Background(), "weather"); err != nil {
		t.Fatalf("reinstall weather: %v", err)
	}
	got, err := os.ReadFile(stateFile)
	if err != nil || string(got) != "keep me" {
		t.Fatalf("expected state/ to be preserved across reinstall, got %q err=%v", string(got), err)
	}

	// 4. Unknown and invalid IDs fail cleanly.
	if err := mgr.InstallOfficial(context.Background(), "does-not-exist"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if err := mgr.InstallOfficial(context.Background(), "../escape"); !errors.Is(err, ErrInvalidID) {
		t.Fatalf("expected ErrInvalidID, got %v", err)
	}

	// 5. Uninstall removes plugin and clears disabled state.
	if err := mgr.SetEnabled("weather", false); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Uninstall("weather"); err != nil {
		t.Fatalf("Uninstall(weather): %v", err)
	}
	list, err := mgr.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("expected 0 installed plugins after uninstall, got %+v", list)
	}
	// Reinstalling after uninstall starts enabled.
	if err := mgr.InstallOfficial(context.Background(), "weather"); err != nil {
		t.Fatal(err)
	}
	list, err = mgr.List()
	if err != nil || len(list) != 1 || !list[0].Enabled {
		t.Fatalf("expected weather enabled after fresh reinstall, got %+v err=%v", list, err)
	}
}

func TestOfficialPluginsInRepoAreValid(t *testing.T) {
	repoPlugins := filepath.Join("..", "..", "plugins")
	entries, err := os.ReadDir(repoPlugins)
	if err != nil {
		t.Fatalf("read repo plugins dir: %v", err)
	}
	var count int
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(repoPlugins, e.Name())
		if _, err := os.Stat(filepath.Join(dir, "plugin.json")); err != nil {
			continue
		}
		count++
		p := loadPlugin(e.Name(), dir, nil)
		if _, ok := parseVersion(p.manifest.Version); !ok {
			t.Errorf("official plugin %q needs a version such as 1.0.0, not %q", e.Name(), p.manifest.Version)
		}
		if p.err != "" {
			t.Errorf("official plugin %q failed validation: %s", e.Name(), p.err)
		}
	}
	if count == 0 {
		t.Fatalf("expected at least one official plugin in %s", repoPlugins)
	}
}
