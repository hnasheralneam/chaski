package tools

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	browserTimeoutSec = 60
	browserIdleMs     = 30 * 60 * 1000
)

type browserArgs struct {
	Action string `json:"action"`
	URL    string `json:"url"`
	Target string `json:"target"`
	Text   string `json:"text"`
	Full   bool   `json:"full"`
}

// runBrowser drives one browser per session through the agent-browser CLI. Actions that can change the page
// return a fresh snapshot, because element references are only valid for the newest one.
func (r *Registry) runBrowser(ctx context.Context, ec ExecContext, a browserArgs) (Output, error) {
	need := func(value, name string) error {
		if value == "" {
			return fmt.Errorf("browser %s needs %s", a.Action, name)
		}
		return nil
	}
	var args []string
	var err error
	snapshot := true
	switch a.Action {
	case "open":
		err = need(a.URL, "url")
		args = []string{"open", pageURL(ec.Workspace, a.URL)}
	case "snapshot":
	case "click", "hover":
		err = need(a.Target, "target")
		args = []string{a.Action, a.Target}
	case "fill", "select":
		err = need(a.Target, "target")
		args = []string{a.Action, a.Target, a.Text}
	case "press":
		err = need(a.Text, "text, the key to press")
		args = []string{"press", a.Text}
	case "scroll":
		if a.Text == "" {
			a.Text = "down"
		}
		args = []string{"scroll", a.Text, "600"}
	case "back":
		args = []string{"back"}
	case "wait":
		err = need(a.Text, "text to wait for, or a time in milliseconds")
		args = []string{"wait", "--text", a.Text}
		if _, numErr := strconv.Atoi(a.Text); numErr == nil {
			args = []string{"wait", a.Text}
		}
	case "text":
		if a.Target == "" {
			a.Target = "body"
		}
		args, snapshot = []string{"get", "text", a.Target}, false
	case "eval":
		err = need(a.Text, "text, the JavaScript to run")
		args, snapshot = []string{"eval", a.Text}, false
	case "console":
		args, snapshot = []string{"console"}, false
	case "close":
		args, snapshot = []string{"close"}, false
	case "screenshot":
		return r.browserScreenshot(ctx, ec, a.Full)
	default:
		err = fmt.Errorf("unknown browser action %q", a.Action)
	}
	if err != nil {
		return Output{}, err
	}
	out := ""
	if args != nil {
		if out, err = r.browserCommand(ctx, ec, args...); err != nil || !snapshot {
			return Output{Text: out}, err
		}
	}
	page, err := r.browserCommand(ctx, ec, "snapshot", "-i", "-c")
	return Output{Text: strings.TrimSpace(out + "\n" + page)}, err
}

func (r *Registry) browserScreenshot(ctx context.Context, ec ExecContext, full bool) (Output, error) {
	dir, err := os.MkdirTemp("", "chaski-shot-*")
	if err != nil {
		return Output{}, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "page.png")
	args := []string{"screenshot", path}
	if full {
		args = []string{"screenshot", "--full", path}
	}
	if out, err := r.browserCommand(ctx, ec, args...); err != nil {
		return Output{Text: out}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Output{}, errors.New("the browser saved no screenshot; open a page first")
	}
	img, err := r.blobs.PutImage(ctx, data, "screenshot.png")
	out := Output{Text: fmt.Sprintf("Screenshot, %d x %d.", img.Width, img.Height)}
	if err == nil {
		out.Images = append(out.Images, img)
	}
	return out, err
}

func (r *Registry) browserCommand(ctx context.Context, ec ExecContext, args ...string) (string, error) {
	isClose := len(args) > 0 && args[0] == "close"
	if !isClose {
		r.browsers.Store(ec.SessionID, true)
	} else {
		defer r.browsers.Delete(ec.SessionID)
	}
	runCtx, cancel := withTimeout(ctx, browserTimeoutSec)
	defer cancel()
	args = append([]string{"--session", browserSession(ec.SessionID.String()), "--allow-file-access"}, args...)
	// An unused browser closes by itself, even if this server is gone. The user's own setting comes later and wins.
	env := append([]string{"AGENT_BROWSER_IDLE_TIMEOUT_MS=" + strconv.Itoa(browserIdleMs)}, os.Environ()...)
	out, exitErr, err := runProcessGroupStatus(runCtx, ec.Workspace, env, nil, nil, r.cfg.Browser.Binary, args...)
	if err == nil && exitErr != nil {
		return out, errors.New("the browser action failed")
	}
	return out, err
}

// CloseBrowser ends a session's browser, if it opened one.
func (r *Registry) CloseBrowser(sessionID uuid.UUID) {
	if _, ok := r.browsers.LoadAndDelete(sessionID); !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = runProcessGroup(ctx, "", nil, nil, nil, r.cfg.Browser.Binary, "--session", browserSession(sessionID.String()), "close")
}

func (r *Registry) closeBrowsers() {
	var ids []uuid.UUID
	r.browsers.Range(func(id, _ any) bool {
		ids = append(ids, id.(uuid.UUID))
		return true
	})
	if len(ids) == 0 {
		return
	}
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			r.CloseBrowser(id)
		})
	}
	wg.Wait()
}

func browserSession(id string) string { return "chaski-" + id[:8] }

// pageURL turns a path to a local file into a file URL and adds https:// to a bare host name.
func pageURL(workspace, raw string) string {
	if strings.Contains(raw, "://") || strings.HasPrefix(raw, "about:") {
		return raw
	}
	if full := resolvePath(workspace, raw); fileExists(full) {
		return (&url.URL{Scheme: "file", Path: full}).String()
	}
	if strings.HasPrefix(raw, "localhost") || strings.HasPrefix(raw, "127.0.0.1") {
		return "http://" + raw
	}
	return "https://" + raw
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
