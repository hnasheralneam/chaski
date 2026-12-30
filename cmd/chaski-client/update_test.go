package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		candidate, current string
		want               bool
	}{
		{"v1.2.1", "v1.2.0", true},
		{"v1.3.0", "v1.2.9", true},
		{"v2.0.0", "v1.9.9", true},
		{"v1.2.0", "v1.2.0", false},
		{"v1.1.9", "v1.2.0", false},
		{"v1.2.0-rc.1", "v1.1.0", false},
		{"v1.2.0", "dev", false},
		{"v1.2.0", "v0.0.0", false},
	}
	for _, tc := range cases {
		if got := isNewerVersion(tc.candidate, tc.current); got != tc.want {
			t.Errorf("isNewerVersion(%q, %q) = %v, want %v", tc.candidate, tc.current, got, tc.want)
		}
	}
}

func TestReleaseAssetName(t *testing.T) {
	cases := []struct {
		goos, goarch, linuxPkg, want string
	}{
		{"windows", "amd64", "", "Chaski-Setup.exe"},
		{"darwin", "arm64", "", "Chaski.dmg"},
		{"darwin", "amd64", "", "Chaski.dmg"},
		{"linux", "amd64", "deb", "Chaski-linux-amd64.deb"},
		{"linux", "arm64", "deb", "Chaski-linux-arm64.deb"},
		{"linux", "amd64", "rpm", "Chaski-linux-amd64.rpm"},
		{"linux", "arm64", "rpm", "Chaski-linux-arm64.rpm"},
		{"linux", "386", "deb", ""},
	}
	for _, tc := range cases {
		if got := releaseAssetName(tc.goos, tc.goarch, tc.linuxPkg); got != tc.want {
			t.Errorf("releaseAssetName(%q, %q, %q) = %q, want %q", tc.goos, tc.goarch, tc.linuxPkg, got, tc.want)
		}
	}
}

func TestParseSHA256Sums(t *testing.T) {
	sum := strings.Repeat("a", 64)
	sums := sum + "  Chaski-Setup.exe\n" +
		strings.Repeat("b", 64) + " *Chaski.dmg\n" +
		"not-a-hash  Chaski-linux-amd64.deb\n"

	if got, ok := parseSHA256Sums(strings.NewReader(sums), "Chaski-Setup.exe"); !ok || got != sum {
		t.Fatalf("got (%q, %v), want (%q, true)", got, ok, sum)
	}
	if got, ok := parseSHA256Sums(strings.NewReader(sums), "Chaski.dmg"); !ok || got != strings.Repeat("b", 64) {
		t.Fatalf("got (%q, %v), want (%q, true)", got, ok, strings.Repeat("b", 64))
	}
	if _, ok := parseSHA256Sums(strings.NewReader(sums), "Chaski-linux-amd64.deb"); ok {
		t.Fatalf("expected invalid hash to be rejected")
	}
	if _, ok := parseSHA256Sums(strings.NewReader(sums), "missing.bin"); ok {
		t.Fatalf("expected missing asset to return false")
	}
}

func TestUpdateManagerCheckAndSkip(t *testing.T) {
	wantAsset := releaseAssetName(runtime.GOOS, runtime.GOARCH, detectLinuxPackageKind())
	if wantAsset == "" {
		t.Skip("unsupported platform for asset mapping")
	}

	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v1.2.3",
			"assets": []map[string]string{
				{"name": wantAsset, "browser_download_url": "https://example.invalid/" + wantAsset},
				{"name": "SHA256SUMS", "browser_download_url": "https://example.invalid/SHA256SUMS"},
			},
		})
	}))
	defer srv.Close()

	m := &updateManager{
		current:  "v1.2.0",
		baseURL:  srv.URL,
		client:   srv.Client(),
		stateDir: t.TempDir(),
	}

	v := m.check(context.Background())
	if v == nil || v.Version != "v1.2.3" {
		t.Fatalf("check() = %+v, want v1.2.3", v)
	}
	// Second check should hit cache.
	v2 := m.check(context.Background())
	if v2 == nil || v2.Version != "v1.2.3" {
		t.Fatalf("cached check() = %+v, want v1.2.3", v2)
	}
	if calls != 1 {
		t.Fatalf("expected 1 API call, got %d", calls)
	}

	// Skip hides the same version.
	m.skip()
	if got := m.view(); got != nil {
		t.Fatalf("expected nil view after skip, got %+v", got)
	}
}

func TestDownloadAndVerifyChecksumMismatch(t *testing.T) {
	payload := []byte("fake-installer-bytes")
	wrongSum := strings.Repeat("0", 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/SHA256SUMS":
			_, _ = w.Write([]byte(wrongSum + "  Chaski.dmg\n"))
		case "/Chaski.dmg":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	m := &updateManager{
		current:  "v1.0.0",
		client:   srv.Client(),
		stateDir: t.TempDir(),
	}
	_, err := m.downloadAndApply(context.Background(), "Chaski.dmg", srv.URL+"/Chaski.dmg", srv.URL+"/SHA256SUMS")
	if err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("expected checksum mismatch error, got %v", err)
	}
}

func TestDownloadFileHash(t *testing.T) {
	payload := []byte("hello chaski updater")
	sum := sha256.Sum256(payload)
	want := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	m := &updateManager{client: srv.Client()}
	dst := filepath.Join(t.TempDir(), "file.bin")
	got, err := m.downloadFile(context.Background(), srv.URL+"/file.bin", dst, 1024)
	if err != nil {
		t.Fatalf("downloadFile failed: %v", err)
	}
	if got != want {
		t.Fatalf("hash = %s, want %s", got, want)
	}
	data, err := os.ReadFile(dst)
	if err != nil || string(data) != string(payload) {
		t.Fatalf("downloaded file mismatch: %v %q", err, string(data))
	}
}

func TestOfferReportsTheResult(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	newManager := func() *updateManager {
		return &updateManager{current: "v1.0.0", client: srv.Client(), stateDir: t.TempDir(), state: updateState{
			CheckedAt: time.Now(), AvailableVersion: "v1.1.0", AssetName: "Chaski.dmg", AssetURL: srv.URL + "/Chaski.dmg", ChecksumsURL: srv.URL + "/SHA256SUMS",
		}}
	}
	var shown []string
	prompt := func(_ context.Context, kind, text string) (string, error) {
		shown = append(shown, kind+": "+text)
		return "", nil
	}
	failed := "info: Chaski could not be updated.\n\nchecksum download returned HTTP 404"

	newManager().offer(t.Context(), prompt)
	if len(shown) != 2 || !strings.HasPrefix(shown[0], "question: Chaski v1.1.0") || shown[1] != failed {
		t.Fatalf("%q", shown)
	}

	// An update started on the welcome screen is reported without asking again.
	shown = nil
	m := newManager()
	m.updating, m.finished = true, make(chan struct{})
	go func() {
		m.mu.Lock()
		m.updating, m.done, m.message = false, true, "Update installed."
		m.mu.Unlock()
		close(m.finished)
	}()
	if got := m.wait(t.Context()); got != "Update installed." {
		t.Fatalf("%q", got)
	}
	m.restart = true
	if got := m.wait(t.Context()); got != "" || len(shown) != 0 {
		t.Fatalf("%q %q", got, shown)
	}

	// Declining hides this version.
	m = newManager()
	m.offer(t.Context(), func(context.Context, string, string) (string, error) { return "", context.Canceled })
	if m.view() != nil {
		t.Fatal("a declined update is still offered")
	}
}
