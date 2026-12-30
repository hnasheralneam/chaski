package updates

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStableSelection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			w.Header().Set("Link", `<next>; rel="next"`)
			fmt.Fprint(w, `[{"tag_name":"v1.10.0","body":"## Changes\n- Added inline notes"},{"tag_name":"v2.0.0","prerelease":true,"body":"pre"},{"tag_name":"v1.9.13","draft":true,"body":"draft"}]`)
			return
		}
		fmt.Fprint(w, `[{"tag_name":"v1.9.10","body":"patch"},{"tag_name":"v1.9.9"},{"tag_name":"v1.9.12-rc.1"},{"tag_name":"v1.8.99"}]`)
	}))
	defer server.Close()
	s, err := check(context.Background(), server.URL, "v1.9.8")
	if err != nil || s.Available != "v1.10.0" || s.Patch != "v1.9.10" {
		t.Fatal(s, err)
	}
	if s.Notes != "## Changes\n- Added inline notes" {
		t.Fatalf("unexpected notes: %q", s.Notes)
	}
}

func TestGit(t *testing.T) {
	installed := strings.Repeat("b", 40)
	for _, state := range []string{"ahead", "identical", "diverged", "behind"} {
		t.Run(state, func(t *testing.T) {
			sha := strings.Repeat("a", 40)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/commits/main" {
					fmt.Fprintf(w, `{"sha":%q}`, sha)
					return
				}
				wantPath := "/compare/" + installed + "...main"
				if r.URL.Path != wantPath {
					t.Errorf("compare path = %q, want %q", r.URL.Path, wantPath)
				}
				fmt.Fprintf(w, `{"status":%q,"base_commit":{"sha":%q},"commits":[{"sha":"1234567890","commit":{"message":"fix: bug\n\ndetails"}}]}`, state, installed)
			}))
			defer server.Close()
			s, err := check(context.Background(), server.URL, installed)
			want := map[string]string{"ahead": "available", "identical": "current", "diverged": "unknown", "behind": "unknown"}[state]
			if err != nil || s.State != want || s.Patch != "" {
				t.Fatal(s, err)
			}
			if state == "ahead" && (s.Available != sha || !strings.Contains(s.Notes, "fix: bug")) {
				t.Fatalf("expected available=%q and commit summary in notes, got %+v", sha, s)
			}
		})
	}
}

func TestPolicy(t *testing.T) {
	t.Setenv("CHASKI_AUTO_PATCH", "yes")
	t.Setenv("CHASKI_CHANNEL", "")
	t.Setenv("CHASKI_UPDATE_CHECKS", "no")
	s := New(t.Context(), t.TempDir(), "v1.2.0", false).Status()
	if s.Automatic || s.State != "disabled" {
		t.Fatal(s)
	}
	t.Setenv("CHASKI_UPDATE_CHECKS", "yes")
	if New(t.Context(), t.TempDir(), "dev", false).Status().State != "unknown" {
		t.Fatal("dev build")
	}
	t.Setenv("CHASKI_PIN", "v1.2.0")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if New(ctx, t.TempDir(), "v1.2.0", false).Status().Automatic {
		t.Fatal("pinned build")
	}
}

func TestCheckNow(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits == 1 {
			fmt.Fprint(w, `[{"tag_name":"v1.2.0"}]`)
			return
		}
		fmt.Fprint(w, `[{"tag_name":"v1.3.0","body":"v1.3.0 notes"}]`)
	}))
	defer server.Close()

	c := &Checker{home: t.TempDir(), baseURL: server.URL, status: Status{Installed: "v1.2.0", Channel: "release", State: "checking"}}
	if s := c.CheckNow(t.Context()); s.State != "current" || s.Checked == "" || s.Failed {
		t.Fatalf("first check: %+v", s)
	}
	if s := c.CheckNow(t.Context()); s.State != "available" || s.Available != "v1.3.0" || s.Notes != "v1.3.0 notes" || s.Failed {
		t.Fatalf("second check: %+v", s)
	}
	server.Close()
	if s := c.CheckNow(t.Context()); !s.Failed || s.Available != "v1.3.0" || s.Notes != "v1.3.0 notes" {
		t.Fatalf("failed check should preserve previous availability and notes: %+v", s)
	}
}

func TestRepoConfig(t *testing.T) {
	t.Setenv("CHASKI_UPDATE_CHECKS", "no")

	t.Setenv("CHASKI_REPO", "")
	t.Setenv("CHASKI_CONTAINER", "")
	c := New(t.Context(), t.TempDir(), "v1.0.0", false)
	if c.Status().Repo != defaultRepo || c.baseURL != "https://api.github.com/repos/"+defaultRepo {
		t.Fatalf("expected default repo, got %+v (base=%s)", c.Status(), c.baseURL)
	}
	if !strings.Contains(c.Status().UpgradeCommand, "https://mychaski.dev/install.sh") {
		t.Fatalf("unexpected upgrade command: %q", c.Status().UpgradeCommand)
	}

	t.Setenv("CHASKI_REPO", "acme/chaski-fork")
	c = New(t.Context(), t.TempDir(), "v1.0.0", false)
	if c.Status().Repo != "acme/chaski-fork" || c.baseURL != "https://api.github.com/repos/acme/chaski-fork" {
		t.Fatalf("expected custom repo, got %+v (base=%s)", c.Status(), c.baseURL)
	}
	if !strings.Contains(c.Status().UpgradeCommand, "https://raw.githubusercontent.com/acme/chaski-fork/main/install.sh") {
		t.Fatalf("unexpected upgrade command: %q", c.Status().UpgradeCommand)
	}

	t.Setenv("CHASKI_REPO", "not valid/repo/extra")
	c = New(t.Context(), t.TempDir(), "v1.0.0", false)
	if c.Status().Repo != defaultRepo {
		t.Fatalf("expected fallback to default repo on invalid value, got %q", c.Status().Repo)
	}

	t.Setenv("CHASKI_CONTAINER", "1")
	t.Setenv("CHASKI_CHANNEL", "git")
	c = New(t.Context(), t.TempDir(), strings.Repeat("a", 40), false)
	if c.Status().Mode != "container" || c.Status().UpgradeCommand != "docker compose pull && docker compose up -d" {
		t.Fatalf("expected container git mode, got %+v", c.Status())
	}
}

func waitForState(t *testing.T, c *Checker, want string) Status {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s := c.Status()
		if s.Upgrade != nil && s.Upgrade.State == want {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for upgrade state %q; last status: %+v", want, c.Status().Upgrade)
	return Status{}
}

func newFakeReleaseServer(t *testing.T, payload []byte, sumOverride string, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	asset := fmt.Sprintf("chaski-%s-%s", runtime.GOOS, runtime.GOARCH)
	h := sha256.Sum256(payload)
	sum := hex.EncodeToString(h[:])
	if sumOverride != "" {
		sum = sumOverride
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		switch r.URL.Path {
		case "/SHA256SUMS":
			fmt.Fprintf(w, "%s  %s\n", sum, asset)
		case "/" + asset:
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestUpgradeWaitAndRestart(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "chaski")
	if err := os.WriteFile(binPath, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	newBin := []byte("new-binary-v1.3.0")
	var hits atomic.Int32
	dl := newFakeReleaseServer(t, newBin, "", &hits)
	defer dl.Close()

	var active atomic.Int32
	active.Store(2)
	var restarted atomic.Bool
	var restartInterrupt atomic.Bool

	c := &Checker{
		home:         dir,
		repo:         defaultRepo,
		downloadURL:  dl.URL,
		execPath:     binPath,
		skipVerCheck: true,
		pollInterval: 20 * time.Millisecond,
		status:       Status{Installed: "v1.2.0", Channel: "release", State: "available", Available: "v1.3.0", Mode: "direct"},
	}
	c.SetRuntime(func() int { return int(active.Load()) }, func(interrupt bool) {
		restartInterrupt.Store(interrupt)
		restarted.Store(true)
	})

	if _, err := c.StartUpgrade("", false); err != nil {
		t.Fatal(err)
	}
	s := waitForState(t, c, "waiting")
	if s.Upgrade.ActiveSessions != 2 || s.Upgrade.Interrupt {
		t.Fatalf("unexpected waiting status: %+v", s.Upgrade)
	}

	active.Store(0)
	s = waitForState(t, c, "restarting")
	if !restarted.Load() || restartInterrupt.Load() {
		t.Fatalf("expected graceful restart without interrupt, got restarted=%v interrupt=%v", restarted.Load(), restartInterrupt.Load())
	}
	gotBin, err := os.ReadFile(binPath)
	if err != nil || string(gotBin) != string(newBin) {
		t.Fatalf("expected new binary installed, got %q (err=%v)", gotBin, err)
	}
	res, err := os.ReadFile(filepath.Join(dir, ".update-result"))
	if err != nil || !strings.Contains(string(res), "Upgraded to v1.3.0.") {
		t.Fatalf("unexpected .update-result: %q (err=%v)", res, err)
	}
}

func TestUpgradePromoteToInterrupt(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "chaski")
	if err := os.WriteFile(binPath, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	dl := newFakeReleaseServer(t, []byte("new"), "", &hits)
	defer dl.Close()

	var restarted atomic.Bool
	var restartInterrupt atomic.Bool

	c := &Checker{
		home:         dir,
		repo:         defaultRepo,
		downloadURL:  dl.URL,
		execPath:     binPath,
		skipVerCheck: true,
		pollInterval: 20 * time.Millisecond,
		status:       Status{Installed: "v1.2.0", Channel: "release", State: "available", Available: "v1.3.0", Mode: "direct"},
	}
	c.SetRuntime(func() int { return 3 }, func(interrupt bool) {
		restartInterrupt.Store(interrupt)
		restarted.Store(true)
	})

	if _, err := c.StartUpgrade("v1.3.0", false); err != nil {
		t.Fatal(err)
	}
	waitForState(t, c, "waiting")
	hitsBefore := hits.Load()

	if _, err := c.StartUpgrade("v1.3.0", true); err != nil {
		t.Fatal(err)
	}
	waitForState(t, c, "restarting")
	if !restarted.Load() || !restartInterrupt.Load() {
		t.Fatalf("expected interrupt restart, got restarted=%v interrupt=%v", restarted.Load(), restartInterrupt.Load())
	}
	if hits.Load() != hitsBefore {
		t.Fatalf("promoting waiting upgrade should not re-download (before=%d, after=%d)", hitsBefore, hits.Load())
	}
}

func TestUpgradeCancelWhileWaiting(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "chaski")
	if err := os.WriteFile(binPath, []byte("original-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	dl := newFakeReleaseServer(t, []byte("replacement-binary"), "", nil)
	defer dl.Close()

	var restarted atomic.Bool
	c := &Checker{
		home:         dir,
		repo:         defaultRepo,
		downloadURL:  dl.URL,
		execPath:     binPath,
		skipVerCheck: true,
		pollInterval: 20 * time.Millisecond,
		status:       Status{Installed: "v1.2.0", Channel: "release", State: "available", Available: "v1.3.0", Mode: "direct"},
	}
	c.SetRuntime(func() int { return 1 }, func(bool) { restarted.Store(true) })

	if _, err := c.StartUpgrade("v1.3.0", false); err != nil {
		t.Fatal(err)
	}
	waitForState(t, c, "waiting")

	s := c.CancelUpgrade()
	if s.Upgrade == nil || s.Upgrade.State != "idle" {
		t.Fatalf("expected idle after cancel, got %+v", s.Upgrade)
	}
	if restarted.Load() {
		t.Fatal("cancelled upgrade should not restart")
	}
	gotBin, err := os.ReadFile(binPath)
	if err != nil || string(gotBin) != "original-binary" {
		t.Fatalf("expected original binary restored, got %q (err=%v)", gotBin, err)
	}
}

func TestUpgradeChecksumMismatch(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "chaski")
	if err := os.WriteFile(binPath, []byte("original"), 0o755); err != nil {
		t.Fatal(err)
	}
	dl := newFakeReleaseServer(t, []byte("tampered"), strings.Repeat("0", 64), nil)
	defer dl.Close()

	c := &Checker{
		home:         dir,
		repo:         defaultRepo,
		downloadURL:  dl.URL,
		execPath:     binPath,
		skipVerCheck: true,
		pollInterval: 20 * time.Millisecond,
		status:       Status{Installed: "v1.2.0", Channel: "release", State: "available", Available: "v1.3.0", Mode: "direct"},
	}

	if _, err := c.StartUpgrade("v1.3.0", false); err != nil {
		t.Fatal(err)
	}
	s := waitForState(t, c, "failed")
	if !strings.Contains(s.Upgrade.Error, "checksum mismatch") {
		t.Fatalf("expected checksum mismatch error, got %+v", s.Upgrade)
	}
	gotBin, err := os.ReadFile(binPath)
	if err != nil || string(gotBin) != "original" {
		t.Fatalf("binary must not change on checksum failure, got %q (err=%v)", gotBin, err)
	}
}

func TestUpgradeInvalidTarget(t *testing.T) {
	c := &Checker{home: t.TempDir(), status: Status{Installed: "v1.2.0", Channel: "release"}}
	if _, err := c.StartUpgrade("../bad", false); err == nil {
		t.Fatal("expected error for invalid target")
	}
}

func TestUpdateRequestFormat(t *testing.T) {
	dir := t.TempDir()
	c := &Checker{home: dir}
	if err := c.writeUpdateRequest("v1.4.2", true); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".update-request"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Target      string `json:"target"`
		Interrupt   bool   `json:"interrupt"`
		RequestedAt string `json:"requested_at"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("invalid json: %v (%q)", err, raw)
	}
	if got.Target != "v1.4.2" || !got.Interrupt || got.RequestedAt == "" {
		t.Fatalf("unexpected update request payload: %+v", got)
	}
}

func TestCheckCanceledDoesNotFail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"tag_name":"v1.2.0"}]`)
	}))
	defer server.Close()

	c := &Checker{home: t.TempDir(), baseURL: server.URL, status: Status{Installed: "v1.2.0", Channel: "release", State: "current"}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if s := c.CheckNow(ctx); s.Failed {
		t.Fatalf("canceled context should not set Failed=true: %+v", s)
	}
	dctx, dcancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer dcancel()
	if s := c.CheckNow(dctx); s.Failed {
		t.Fatalf("deadline exceeded should not set Failed=true: %+v", s)
	}
}
