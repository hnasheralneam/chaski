package updates

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func automaticEnv(t *testing.T, set map[string]string) {
	t.Helper()
	for _, name := range []string{"CHASKI_AUTO_PATCH", "CHASKI_HOST_UPDATER", "CHASKI_CHANNEL", "CHASKI_PIN", "CHASKI_UPDATE_CHECKS", "CHASKI_CONTAINER"} {
		t.Setenv(name, set[name])
	}
}

func TestAutomaticBlocked(t *testing.T) {
	done, cancel := context.WithCancel(t.Context())
	cancel() // no real update checks
	for _, tc := range []struct {
		name, version, blocked string
		env                    map[string]string
		automatic              bool
	}{
		{"container with the host's updater", "v1.2.0", "", map[string]string{"CHASKI_CONTAINER": "1", "CHASKI_HOST_UPDATER": "yes"}, false},
		{"container without it", "v1.2.0", "run the installer again", map[string]string{"CHASKI_CONTAINER": "1"}, false},
		{"older container with a timer", "v1.2.0", "run the installer again", map[string]string{"CHASKI_CONTAINER": "1", "CHASKI_AUTO_PATCH": "yes"}, true},
		{"pinned", "v1.2.0", "pinned to v1.2.0", map[string]string{"CHASKI_HOST_UPDATER": "yes", "CHASKI_AUTO_PATCH": "yes", "CHASKI_PIN": "v1.2.0"}, false},
		{"no checks", "v1.2.0", "checks are off", map[string]string{"CHASKI_HOST_UPDATER": "yes", "CHASKI_UPDATE_CHECKS": "no"}, false},
		{"git", strings.Repeat("a", 40), "Only versioned releases", map[string]string{"CHASKI_HOST_UPDATER": "yes"}, false},
		{"development build", "dev", "Only versioned releases", map[string]string{"CHASKI_HOST_UPDATER": "yes"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			automaticEnv(t, tc.env)
			c := New(done, t.TempDir(), tc.version, false)
			s := c.Status()
			if (s.AutomaticBlocked == "") != (tc.blocked == "") || !strings.Contains(s.AutomaticBlocked, tc.blocked) || s.Automatic != tc.automatic {
				t.Fatalf("blocked %q, automatic %v", s.AutomaticBlocked, s.Automatic)
			}
			if _, err := c.SetAutomatic(true); errors.Is(err, ErrAutomaticBlocked) != (tc.blocked != "") {
				t.Fatal(err)
			}
		})
	}
}

// Chaski Enterprise replaces the containers it manages, whatever their environment and .env say.
func TestManagedNeverUpdatesItself(t *testing.T) {
	automaticEnv(t, map[string]string{"CHASKI_AUTO_PATCH": "yes", "CHASKI_HOST_UPDATER": "yes", "CHASKI_CONTAINER": "1"})
	done, cancel := context.WithCancel(t.Context())
	cancel()
	home := t.TempDir()
	env := []byte("CHASKI_AUTO_PATCH=yes\n")
	if err := os.WriteFile(filepath.Join(home, ".env"), env, 0o600); err != nil {
		t.Fatal(err)
	}
	c := New(done, home, "v1.2.0", true)
	if s := c.Status(); !s.Managed || s.Automatic || s.UpgradeCommand != "" || !strings.Contains(strings.ToLower(s.AutomaticBlocked), "enterprise") {
		t.Fatalf("%+v", s)
	}
	if _, err := c.SetAutomatic(true); !errors.Is(err, ErrAutomaticBlocked) {
		t.Fatal(err)
	}
	if s, err := c.StartUpgrade("v1.2.1", true); !errors.Is(err, ErrManaged) || s.Upgrade != nil {
		t.Fatal(s.Upgrade, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".update-request")); !os.IsNotExist(err) {
		t.Fatal("wrote an update request")
	}
	if raw, _ := os.ReadFile(filepath.Join(home, ".env")); string(raw) != string(env) {
		t.Fatalf(".env changed to %q", raw)
	}
}

func TestSetAutomaticKeepsEnv(t *testing.T) {
	automaticEnv(t, nil)
	home := t.TempDir()
	path := filepath.Join(home, ".env")
	if err := os.WriteFile(path, []byte("# mine\nAUTH_TOKEN=x\nCHASKI_AUTO_PATCH=no\nOTHER=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Checker{home: home, status: Status{Installed: "v1.2.0", Channel: "release"}}
	if s, err := c.SetAutomatic(true); err != nil || !s.Automatic {
		t.Fatal(s, err)
	}
	raw, _ := os.ReadFile(path)
	if want := "# mine\nAUTH_TOKEN=x\nCHASKI_AUTO_PATCH=yes\nOTHER=1\nCHASKI_HOST_UPDATER=no\n"; string(raw) != want {
		t.Fatalf("got %q, want %q", raw, want)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode(), err)
	}
}

func TestPatchDue(t *testing.T) {
	at := func(day, hour int) time.Time { return time.Date(2026, 5, day, hour, 0, 0, 0, time.Local) }
	for _, tc := range []struct {
		last, now time.Time
		want      bool
	}{
		{at(4, 14), at(4, 23), false},
		{at(4, 14), at(5, 2), false},
		{at(4, 14), at(5, 3), true},
		{at(5, 3), at(5, 9), false},
		{at(4, 14), at(6, 1), true}, // switched off for a night
	} {
		if got := patchDue(tc.last, tc.now); got != tc.want {
			t.Errorf("last %v, now %v: %v", tc.last, tc.now, got)
		}
	}
}

func TestPatchIfDue(t *testing.T) {
	automaticEnv(t, nil)
	home := t.TempDir()
	bin := filepath.Join(home, "chaski")
	if err := os.WriteFile(bin, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	var checks atomic.Int32
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		checks.Add(1)
		fmt.Fprint(w, `[{"tag_name":"v1.3.0"},{"tag_name":"v1.2.1"}]`)
	}))
	defer releases.Close()
	dl := newFakeReleaseServer(t, []byte("patched"), "", nil)
	defer dl.Close()
	c := &Checker{home: home, baseURL: releases.URL, downloadURL: dl.URL, execPath: bin, skipVerCheck: true, pollInterval: 5 * time.Millisecond,
		status: Status{Installed: "v1.2.0", Channel: "release", State: "current", Mode: "direct"}}

	tomorrow := time.Now().AddDate(0, 0, 1)
	c.patchIfDue(t.Context(), tomorrow)
	if checks.Load() != 0 {
		t.Fatal("checked while switched off")
	}
	if _, err := c.SetAutomatic(true); err != nil {
		t.Fatal(err)
	}
	c.patchIfDue(t.Context(), time.Now())
	if checks.Load() != 0 {
		t.Fatal("switching it on must not install right away")
	}
	c.patchIfDue(t.Context(), tomorrow)
	s := waitForState(t, c, "restarting")
	if raw, _ := os.ReadFile(bin); s.Upgrade.Target != "v1.2.1" || string(raw) != "patched" {
		t.Fatalf("installed %q as %+v", raw, s.Upgrade)
	}
	c.patchIfDue(t.Context(), tomorrow)
	if checks.Load() != 1 {
		t.Fatalf("checked %d times in one night", checks.Load())
	}
}
