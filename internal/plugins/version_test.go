package plugins

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestUpdateAvailable(t *testing.T) {
	for _, c := range []struct {
		installed, published string
		want                 bool
	}{
		{"1.0.0", "1.0.1", true},
		{"1.9.0", "1.10.0", true},
		{"1.9.9", "2.0.0", true},
		{"1.0.0", "1.0.0", false},
		{"2.0.0", "1.9.9", false},
		{"", "1.0.0", true},
		{"custom", "1.0.0", true},
		{"1.0.0", "", false},
		{"", "", false},
		{"1.0.0", "v2", false},
	} {
		if got := updateAvailable(c.installed, c.published); got != c.want {
			t.Errorf("updateAvailable(%q, %q) = %v", c.installed, c.published, got)
		}
	}
}

func TestPluginUpdates(t *testing.T) {
	var archive atomic.Value
	var hits atomic.Int32
	publish := func(manifest string) {
		archive.Store(makeRepoTarball(t, []tarFile{{name: "chaski-main/plugins/notes/plugin.json", body: manifest}}))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write(archive.Load().([]byte))
	}))
	defer srv.Close()
	mgr, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr.CatalogURL = srv.URL
	ctx := context.Background()
	expect := func(want string) {
		t.Helper()
		got, err := mgr.Updates(ctx)
		if err != nil || got["notes"] != want {
			t.Fatalf("Updates = %v, %v, want notes %q", got, err, want)
		}
	}

	publish(`{"name":"Notes"}`)
	expect("")
	if hits.Load() != 0 {
		t.Fatal("looked for updates with nothing installed")
	}
	if err := mgr.InstallOfficial(ctx, "notes"); err != nil {
		t.Fatal(err)
	}
	expect("") // neither side has a version

	publish(`{"name":"Notes","version":"1.0.0"}`)
	if _, err := mgr.Catalog(ctx, true); err != nil {
		t.Fatal(err)
	}
	expect("1.0.0")
	if err := mgr.InstallOfficial(ctx, "notes"); err != nil {
		t.Fatal(err)
	}
	before := hits.Load()
	expect("") // the cached catalog is compared with what is installed now
	if hits.Load() != before {
		t.Fatal("the cached catalog was not used")
	}

	publish(`{"name":"Notes","version":"1.1.0"}`)
	res, err := mgr.Catalog(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if e := res.Plugins[0]; !e.UpdateAvailable || e.InstalledVersion != "1.0.0" || e.Version != "1.1.0" {
		t.Fatalf("unexpected entry: %+v", e)
	}
	expect("1.1.0")
}
