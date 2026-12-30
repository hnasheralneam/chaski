package updates

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ErrUpgradeInProgress is returned when an upgrade is already downloading or restarting.
var ErrUpgradeInProgress = errors.New("an upgrade is already in progress")

// ErrManaged is returned when a managed instance is asked to upgrade itself.
var ErrManaged = errors.New("Chaski Enterprise updates this instance")

// UpgradeStatus tracks the in-app upgrade lifecycle.
type UpgradeStatus struct {
	State          string `json:"state"` // "idle", "downloading", "waiting", "restarting", "failed"
	Target         string `json:"target,omitempty"`
	ActiveSessions int    `json:"active_sessions,omitempty"`
	Interrupt      bool   `json:"interrupt,omitempty"`
	Message        string `json:"message,omitempty"`
	Error          string `json:"error,omitempty"`
}

// SetRuntime configures the active-session counter and restart callback used by StartUpgrade.
func (c *Checker) SetRuntime(activeSessions func() int, onRestart func(interrupt bool)) {
	c.mu.Lock()
	c.activeFn = activeSessions
	c.restartFn = onRestart
	c.mu.Unlock()
}

func (c *Checker) activeCount() int {
	c.mu.RLock()
	fn := c.activeFn
	c.mu.RUnlock()
	if fn == nil {
		return 0
	}
	if n := fn(); n > 0 {
		return n
	}
	return 0
}

func (c *Checker) setUpgradeStatus(u *UpgradeStatus) {
	c.mu.Lock()
	if u == nil {
		c.status.Upgrade = nil
	} else {
		cp := *u
		c.status.Upgrade = &cp
	}
	c.mu.Unlock()
}

func (c *Checker) waitInterval() time.Duration {
	if c.pollInterval > 0 {
		return c.pollInterval
	}
	return 500 * time.Millisecond
}

// StartUpgrade downloads, verifies, stages, and schedules a restart to target.
// If target is empty, Status.Available is used.
func (c *Checker) StartUpgrade(target string, interrupt bool) (Status, error) {
	c.upgradeMu.Lock()
	defer c.upgradeMu.Unlock()

	c.mu.RLock()
	curStatus := c.status
	var curUpgrade UpgradeStatus
	if curStatus.Upgrade != nil {
		curUpgrade = *curStatus.Upgrade
	}
	c.mu.RUnlock()

	if curStatus.Managed {
		return c.Status(), ErrManaged
	}
	if target == "" {
		target = curStatus.Available
	}
	if !stable.MatchString(target) {
		return c.Status(), fmt.Errorf("invalid upgrade target %q: expected a stable release tag (e.g. v1.2.3)", target)
	}

	switch curUpgrade.State {
	case "downloading", "restarting":
		return c.Status(), ErrUpgradeInProgress
	case "waiting":
		if interrupt && !curUpgrade.Interrupt {
			curUpgrade.Interrupt = true
			curUpgrade.Message = "Interrupting active sessions to finish upgrade to " + curUpgrade.Target
			c.setUpgradeStatus(&curUpgrade)
			if curStatus.Mode == "container" {
				if err := c.writeUpdateRequest(curUpgrade.Target, true); err != nil {
					log.Printf("updates: write update request: %v", err)
				}
			}
			if c.upgradeInterrupt != nil {
				select {
				case <-c.upgradeInterrupt:
				default:
					close(c.upgradeInterrupt)
				}
			}
		}
		return c.Status(), nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	interruptCh := make(chan struct{})
	if interrupt {
		close(interruptCh)
	}
	c.upgradeCancel = cancel
	c.upgradeDone = done
	c.upgradeInterrupt = interruptCh

	mode := curStatus.Mode
	if mode == "" {
		mode = detectMode()
	}
	repo := c.repo
	if repo == "" {
		repo = defaultRepo
	}
	upgradeCmd := curStatus.UpgradeCommand
	if upgradeCmd == "" {
		upgradeCmd = upgradeCommand(repo, curStatus.Channel, mode)
	}

	initialState := "downloading"
	initialMsg := "Downloading " + target + "..."
	if mode == "container" {
		initialState = "waiting"
		initialMsg = "Preparing upgrade request for " + target + "..."
	}
	c.setUpgradeStatus(&UpgradeStatus{
		State:          initialState,
		Target:         target,
		ActiveSessions: c.activeCount(),
		Interrupt:      interrupt,
		Message:        initialMsg,
	})

	go func() {
		defer close(done)
		defer cancel()
		if mode == "container" {
			c.runContainerUpgrade(ctx, target, interruptCh)
			return
		}
		c.runDirectUpgrade(ctx, repo, target, interruptCh)
	}()

	return c.Status(), nil
}

// CancelUpgrade cancels a downloading or waiting upgrade and rolls back a staged binary if swapped.
func (c *Checker) CancelUpgrade() Status {
	c.upgradeMu.Lock()
	cancel := c.upgradeCancel
	done := c.upgradeDone
	c.upgradeMu.Unlock()

	if cancel != nil {
		cancel()
		if done != nil {
			<-done
		}
	}

	c.mu.RLock()
	st := c.status.Upgrade
	isWaiting := st != nil && (st.State == "waiting" || st.State == "downloading")
	c.mu.RUnlock()
	c.upgradeMu.Lock()
	unchanged := c.upgradeDone == done
	c.upgradeMu.Unlock()
	if isWaiting && unchanged {
		c.setUpgradeStatus(&UpgradeStatus{State: "idle"})
	}
	return c.Status()
}

func (c *Checker) binaryPath() (string, error) {
	if c.execPath != "" {
		return c.execPath, nil
	}
	return os.Executable()
}

func (c *Checker) isInterrupted(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func (c *Checker) waitForSessions(ctx context.Context, target string, interruptCh <-chan struct{}, msgPrefix string) (interrupted bool, cancelled bool) {
	ticker := time.NewTicker(c.waitInterval())
	defer ticker.Stop()

	for {
		active := c.activeCount()
		interrupted = c.isInterrupted(interruptCh)
		if ctx.Err() != nil {
			return interrupted, true
		}
		msg := msgPrefix
		if active > 0 && !interrupted {
			msg = fmt.Sprintf("Waiting for %d active session(s) to finish before restarting to %s", active, target)
		}
		c.setUpgradeStatus(&UpgradeStatus{
			State:          "waiting",
			Target:         target,
			ActiveSessions: active,
			Interrupt:      interrupted,
			Message:        msg,
		})
		if active == 0 || interrupted {
			return interrupted, false
		}
		select {
		case <-ctx.Done():
			return c.isInterrupted(interruptCh), true
		case <-interruptCh:
			return true, false
		case <-ticker.C:
		}
	}
}

func (c *Checker) runDirectUpgrade(ctx context.Context, repo, target string, interruptCh <-chan struct{}) {
	fail := func(err error) {
		if ctx.Err() != nil {
			c.setUpgradeStatus(&UpgradeStatus{State: "idle"})
			return
		}
		c.setUpgradeStatus(&UpgradeStatus{
			State:  "failed",
			Target: target,
			Error:  err.Error(),
		})
	}

	baseURL := c.downloadURL
	if baseURL != "" {
		baseURL = strings.TrimRight(baseURL, "/")
	} else {
		baseURL = releaseDownloadURL(repo, target)
	}
	asset := fmt.Sprintf("chaski-%s-%s", runtime.GOOS, runtime.GOARCH)

	expectedSum, err := fetchChecksum(ctx, baseURL+"/SHA256SUMS", asset)
	if err != nil {
		fail(err)
		return
	}

	binPath, err := c.binaryPath()
	if err != nil {
		fail(fmt.Errorf("locate executable: %w", err))
		return
	}
	binDir := filepath.Dir(binPath)

	tmpFile, err := os.CreateTemp(binDir, ".chaski-upgrade-*")
	if err != nil {
		fail(fmt.Errorf("create staging file: %w", err))
		return
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	actualSum, err := downloadAndHash(ctx, baseURL+"/"+asset, tmpFile)
	_ = tmpFile.Close()
	if err != nil {
		fail(err)
		return
	}
	if !strings.EqualFold(actualSum, expectedSum) {
		fail(fmt.Errorf("checksum mismatch for %s: got %s, want %s", asset, actualSum, expectedSum))
		return
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		fail(fmt.Errorf("chmod staged binary: %w", err))
		return
	}

	if !c.skipVerCheck {
		vctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		out, err := exec.CommandContext(vctx, tmpPath, "--version").CombinedOutput()
		cancel()
		if err != nil {
			fail(fmt.Errorf("verify staged binary version: %w", err))
			return
		}
		got := strings.TrimSpace(string(out))
		want := "chaski " + target
		if got != want {
			fail(fmt.Errorf("staged binary version mismatch: got %q, want %q", got, want))
			return
		}
	}

	if ctx.Err() != nil {
		c.setUpgradeStatus(&UpgradeStatus{State: "idle"})
		return
	}

	prevPath := binPath + ".previous"
	if err := backupBinary(binPath, prevPath); err != nil {
		fail(fmt.Errorf("backup current binary: %w", err))
		return
	}
	if err := os.Rename(tmpPath, binPath); err != nil {
		fail(fmt.Errorf("install staged binary: %w", err))
		return
	}
	cleanupTmp = false

	interrupted, cancelled := c.waitForSessions(ctx, target, interruptCh, "Staged "+target+", ready to restart")
	if cancelled {
		if _, err := os.Stat(prevPath); err == nil {
			if err := os.Rename(prevPath, binPath); err != nil {
				log.Printf("updates: rollback binary %s -> %s: %v", prevPath, binPath, err)
			}
		}
		c.setUpgradeStatus(&UpgradeStatus{State: "idle"})
		return
	}

	result := fmt.Sprintf("%s Upgraded to %s.\n", time.Now().UTC().Format(time.RFC3339), target)
	if err := os.WriteFile(filepath.Join(c.home, ".update-result"), []byte(result), 0o644); err != nil {
		log.Printf("updates: write update result: %v", err)
	}

	c.setUpgradeStatus(&UpgradeStatus{
		State:          "restarting",
		Target:         target,
		ActiveSessions: c.activeCount(),
		Interrupt:      interrupted,
		Message:        "Restarting to apply " + target,
	})

	c.mu.RLock()
	onRestart := c.restartFn
	c.mu.RUnlock()
	if onRestart != nil {
		onRestart(interrupted)
	}
}

func (c *Checker) runContainerUpgrade(ctx context.Context, target string, interruptCh <-chan struct{}) {
	interrupted := c.isInterrupted(interruptCh)
	if err := c.writeUpdateRequest(target, interrupted); err != nil {
		c.setUpgradeStatus(&UpgradeStatus{
			State:  "failed",
			Target: target,
			Error:  err.Error(),
		})
		return
	}

	interrupted, cancelled := c.waitForSessions(ctx, target, interruptCh, "Preparing update to "+target)
	if cancelled {
		_ = os.Remove(filepath.Join(c.home, ".update-request"))
		c.setUpgradeStatus(&UpgradeStatus{State: "idle"})
		return
	}
	if interrupted {
		_ = c.writeUpdateRequest(target, true)
	}

	msg := "Update to " + target + " is queued and will install shortly"
	if !c.hostUpdater {
		msg = "Update to " + target + " is ready. Run the command below on your host to finish upgrading."
	}

	c.setUpgradeStatus(&UpgradeStatus{
		State:          "restarting",
		Target:         target,
		ActiveSessions: c.activeCount(),
		Interrupt:      interrupted,
		Message:        msg,
	})
}

func (c *Checker) writeUpdateRequest(target string, interrupt bool) error {
	payload := struct {
		Target      string `json:"target"`
		Interrupt   bool   `json:"interrupt"`
		RequestedAt string `json:"requested_at"`
	}{
		Target:      target,
		Interrupt:   interrupt,
		RequestedAt: time.Now().UTC().Format(time.RFC3339),
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(c.home, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(c.home, ".update-request"), data, 0o644)
}

var upgradeHTTPClient = &http.Client{Timeout: 10 * time.Minute}

const maxUpgradeBinaryBytes = 256 << 20

func fetchChecksum(ctx context.Context, url, asset string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return "", err
	}
	resp, err := upgradeHTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("download SHA256SUMS: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download SHA256SUMS: %s", resp.Status)
	}
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == asset || filepath.Base(name) == asset {
			if len(fields[0]) != 64 {
				return "", fmt.Errorf("invalid sha256 digest for %s", asset)
			}
			return strings.ToLower(fields[0]), nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("checksum for %s not found in SHA256SUMS", asset)
}

func downloadAndHash(ctx context.Context, url string, dst io.Writer) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return "", err
	}
	resp, err := upgradeHTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("download binary: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download binary: %s", resp.Status)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(resp.Body, maxUpgradeBinaryBytes+1))
	if err != nil {
		return "", fmt.Errorf("write binary: %w", err)
	}
	if n > maxUpgradeBinaryBytes {
		return "", fmt.Errorf("download binary exceeds %d byte limit", maxUpgradeBinaryBytes)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func backupBinary(src, dst string) error {
	_ = os.Remove(dst)
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode())
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
