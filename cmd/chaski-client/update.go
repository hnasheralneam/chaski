package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// version is set at build time with -ldflags "-X main.version=v1.2.3".
var version = "dev"

const (
	defaultUpdateRepo   = "hnasheralneam/chaski"
	updateCheckInterval = 6 * time.Hour
	maxReleaseAssetSize = 200 << 20 // 200 MiB safety cap
	maxChecksumsSize    = 1 << 20   // 1 MiB safety cap
)

var (
	repoNameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	semverRe   = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)
)

// updateState persists update check metadata between launches.
type updateState struct {
	CheckedAt        time.Time `json:"checked_at,omitempty"`
	AvailableVersion string    `json:"available_version,omitempty"`
	AssetName        string    `json:"asset_name,omitempty"`
	AssetURL         string    `json:"asset_url,omitempty"`
	ChecksumsURL     string    `json:"checksums_url,omitempty"`
	SkippedVersion   string    `json:"skipped_version,omitempty"`
}

// updateView is returned to the welcome screen in GET /state.
type updateView struct {
	Version  string `json:"version"`
	Updating bool   `json:"updating,omitempty"`
	Error    string `json:"error,omitempty"`
	Done     bool   `json:"done,omitempty"`
	Restart  bool   `json:"restart,omitempty"`
	Message  string `json:"message,omitempty"`
}

// updateManager checks GitHub Releases for newer desktop app versions and applies them.
type updateManager struct {
	mu       sync.Mutex
	current  string
	repo     string
	baseURL  string // e.g. https://api.github.com/repos/<owner>/<repo>
	client   *http.Client
	stateDir string

	state    updateState
	updating bool
	errMsg   string
	done     bool
	restart  bool
	message  string
	quitFn   func()
	finished chan struct{} // closed when the update that was started last is over
}

func newUpdateManager(quitFn func()) *updateManager {
	repo := strings.TrimSpace(os.Getenv("CHASKI_REPO"))
	if !repoNameRe.MatchString(repo) {
		repo = defaultUpdateRepo
	}
	dir := ""
	if base, err := os.UserConfigDir(); err == nil {
		dir = filepath.Join(base, "chaski-client")
	}
	m := &updateManager{
		current:  version,
		repo:     repo,
		baseURL:  "https://api.github.com/repos/" + repo,
		client:   &http.Client{Timeout: 2 * time.Minute},
		stateDir: dir,
		quitFn:   quitFn,
	}
	m.loadState()
	return m
}

func (m *updateManager) statePath() string {
	if m.stateDir == "" {
		return ""
	}
	return filepath.Join(m.stateDir, "update.json")
}

func (m *updateManager) loadState() {
	p := m.statePath()
	if p == "" {
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return
	}
	_ = json.Unmarshal(raw, &m.state)
}

func (m *updateManager) saveState() {
	p := m.statePath()
	if p == "" {
		return
	}
	raw, err := json.Marshal(m.state)
	if err != nil || os.MkdirAll(filepath.Dir(p), 0o700) != nil {
		return
	}
	_ = os.WriteFile(p, raw, 0o600)
}

func (m *updateManager) checksDisabled() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("CHASKI_UPDATE_CHECKS")), "no")
}

func parseSemver(v string) (major, minor, patch int, ok bool) {
	match := semverRe.FindStringSubmatch(strings.TrimSpace(v))
	if match == nil {
		return 0, 0, 0, false
	}
	major, _ = strconv.Atoi(match[1])
	minor, _ = strconv.Atoi(match[2])
	patch, _ = strconv.Atoi(match[3])
	return major, minor, patch, true
}

func isNewerVersion(candidate, current string) bool {
	cMaj, cMin, cPat, ok := parseSemver(candidate)
	if !ok {
		return false
	}
	vMaj, vMin, vPat, ok := parseSemver(current)
	if !ok || (vMaj == 0 && vMin == 0 && vPat == 0) {
		return false
	}
	if cMaj != vMaj {
		return cMaj > vMaj
	}
	if cMin != vMin {
		return cMin > vMin
	}
	return cPat > vPat
}

func releaseAssetName(goos, goarch, linuxPkg string) string {
	switch goos {
	case "windows":
		if goarch == "amd64" {
			return "Chaski-Setup.exe"
		}
	case "darwin":
		return "Chaski.dmg"
	case "linux":
		if goarch != "amd64" && goarch != "arm64" {
			return ""
		}
		if linuxPkg == "rpm" {
			return "Chaski-linux-" + goarch + ".rpm"
		}
		return "Chaski-linux-" + goarch + ".deb"
	}
	return ""
}

type githubRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

// check checks GitHub Releases for a newer version if the cache is stale.
// Returns the available update view if a newer, non-skipped version exists.
func (m *updateManager) check(ctx context.Context) *updateView {
	if m.checksDisabled() {
		return nil
	}
	if _, _, _, ok := parseSemver(m.current); !ok {
		return nil
	}
	mMaj, mMin, mPat, _ := parseSemver(m.current)
	if mMaj == 0 && mMin == 0 && mPat == 0 {
		return nil
	}

	m.mu.Lock()
	stale := time.Since(m.state.CheckedAt) >= updateCheckInterval
	m.mu.Unlock()

	if stale {
		if err := m.fetchLatest(ctx); err != nil {
			// Best effort: don't surface background check failures loudly.
			return m.view()
		}
	}
	return m.view()
}

func (m *updateManager) fetchLatest(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.baseURL+"/releases/latest", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "chaski-client/"+m.current)

	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("update check returned HTTP %d", resp.StatusCode)
	}

	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.state.CheckedAt = time.Now().UTC()

	if !isNewerVersion(rel.TagName, m.current) {
		m.state.AvailableVersion = ""
		m.state.AssetName = ""
		m.state.AssetURL = ""
		m.state.ChecksumsURL = ""
		m.saveState()
		return nil
	}

	want := releaseAssetName(runtime.GOOS, runtime.GOARCH, detectLinuxPackageKind())
	var assetURL, checksumsURL string
	for _, a := range rel.Assets {
		if want != "" && a.Name == want {
			assetURL = a.BrowserDownloadURL
		}
		if a.Name == "SHA256SUMS" {
			checksumsURL = a.BrowserDownloadURL
		}
	}
	if assetURL == "" || checksumsURL == "" {
		m.saveState()
		return nil
	}

	m.state.AvailableVersion = rel.TagName
	m.state.AssetName = want
	m.state.AssetURL = assetURL
	m.state.ChecksumsURL = checksumsURL
	m.saveState()
	return nil
}

func (m *updateManager) view() *updateView {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state.AvailableVersion == "" || !isNewerVersion(m.state.AvailableVersion, m.current) {
		return nil
	}
	if m.state.SkippedVersion == m.state.AvailableVersion && !m.updating && !m.done && m.errMsg == "" {
		return nil
	}
	return &updateView{
		Version:  m.state.AvailableVersion,
		Updating: m.updating,
		Error:    m.errMsg,
		Done:     m.done,
		Restart:  m.restart,
		Message:  m.message,
	}
}

func (m *updateManager) skip() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state.AvailableVersion != "" {
		m.state.SkippedVersion = m.state.AvailableVersion
		m.errMsg = ""
		m.saveState()
	}
}

// offer asks about an available update once the welcome screen, which otherwise shows its progress, is gone.
func (m *updateManager) offer(ctx context.Context, prompt func(context.Context, string, string) (string, error)) {
	u := m.check(ctx)
	if u == nil || u.Done {
		return
	}
	if !u.Updating {
		if _, err := prompt(ctx, "question", fmt.Sprintf("Chaski %s is available. Update now?", u.Version)); err != nil || ctx.Err() != nil {
			m.skip()
			return
		}
		if err := m.startApply(ctx); err != nil {
			_, _ = prompt(ctx, "info", err.Error())
			return
		}
	}
	if result := m.wait(ctx); result != "" {
		_, _ = prompt(ctx, "info", result)
	}
}

// wait returns what to tell the user when the running update is over, or "" if Chaski restarts by itself.
func (m *updateManager) wait(ctx context.Context) string {
	m.mu.Lock()
	finished := m.finished
	m.mu.Unlock()
	if finished == nil {
		return ""
	}
	select {
	case <-finished:
	case <-ctx.Done():
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.errMsg != "":
		return "Chaski could not be updated.\n\n" + m.errMsg
	case m.restart:
		return ""
	}
	return m.message
}

// startApply downloads, verifies, and installs the available update asynchronously.
func (m *updateManager) startApply(ctx context.Context) error {
	m.mu.Lock()
	if m.updating {
		m.mu.Unlock()
		return nil
	}
	if m.state.AvailableVersion == "" || m.state.AssetURL == "" || m.state.ChecksumsURL == "" {
		m.mu.Unlock()
		return notice("No update is ready to install.")
	}
	m.updating = true
	finished := make(chan struct{})
	m.finished = finished
	m.errMsg = ""
	m.done = false
	m.restart = false
	m.message = ""
	assetName := m.state.AssetName
	assetURL := m.state.AssetURL
	checksumsURL := m.state.ChecksumsURL
	m.mu.Unlock()

	go func() {
		res, err := m.downloadAndApply(ctx, assetName, assetURL, checksumsURL)
		m.mu.Lock()
		m.updating = false
		if err != nil {
			m.errMsg = err.Error()
		} else {
			m.done = true
			m.restart = res.restart
			m.message = res.message
			if res.restart {
				m.state.AvailableVersion = ""
				m.state.SkippedVersion = ""
				m.saveState()
			}
		}
		m.mu.Unlock()
		close(finished)

		if err == nil && res.restart && m.quitFn != nil {
			// Give the welcome screen a moment to render the restarting state.
			time.Sleep(600 * time.Millisecond)
			m.quitFn()
		}
	}()
	return nil
}

type applyResult struct {
	restart bool
	message string
}

func (m *updateManager) downloadAndApply(ctx context.Context, assetName, assetURL, checksumsURL string) (applyResult, error) {
	dir, err := os.MkdirTemp("", "chaski-update-*")
	if err != nil {
		return applyResult{}, fmt.Errorf("create temp folder: %w", err)
	}
	keepDir := false
	defer func() {
		if !keepDir {
			_ = os.RemoveAll(dir)
		}
	}()

	expectedHash, err := m.fetchExpectedSHA256(ctx, checksumsURL, assetName)
	if err != nil {
		return applyResult{}, err
	}

	assetPath := filepath.Join(dir, assetName)
	actualHash, err := m.downloadFile(ctx, assetURL, assetPath, maxReleaseAssetSize)
	if err != nil {
		return applyResult{}, err
	}
	if !strings.EqualFold(actualHash, expectedHash) {
		return applyResult{}, errors.New("downloaded update failed checksum verification")
	}

	res, keep, err := applyUpdate(ctx, assetPath, dir)
	if keep {
		keepDir = true
	}
	return res, err
}

func (m *updateManager) fetchExpectedSHA256(ctx context.Context, url, assetName string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return "", notice("Could not download update checksums. Check your internet connection.")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksum download returned HTTP %d", resp.StatusCode)
	}
	hash, ok := parseSHA256Sums(io.LimitReader(resp.Body, maxChecksumsSize), assetName)
	if !ok {
		return "", fmt.Errorf("checksum for %s not found in SHA256SUMS", assetName)
	}
	return hash, nil
}

func parseSHA256Sums(r io.Reader, assetName string) (string, bool) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		name = filepath.Base(name)
		if name == assetName && len(fields[0]) == 64 {
			if _, err := hex.DecodeString(fields[0]); err == nil {
				return strings.ToLower(fields[0]), true
			}
		}
	}
	return "", false
}

func (m *updateManager) downloadFile(ctx context.Context, url, dst string, maxBytes int64) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return "", notice("Could not download the update. Check your internet connection.")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("update download returned HTTP %d", resp.StatusCode)
	}

	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	limited := io.LimitReader(resp.Body, maxBytes+1)
	n, copyErr := io.Copy(io.MultiWriter(f, h), limited)
	closeErr := f.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if n > maxBytes {
		return "", errors.New("downloaded update exceeded maximum allowed size")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
