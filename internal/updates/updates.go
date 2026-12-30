// Package updates checks public Chaski builds without transmitting instance settings.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	defaultRepo   = "hnasheralneam/chaski"
	maxNotesBytes = 64 << 10
	maxGitCommits = 20
)

var repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func resolveRepo() string {
	r := strings.TrimSpace(os.Getenv("CHASKI_REPO"))
	if r == "" {
		return defaultRepo
	}
	if !repoPattern.MatchString(r) {
		log.Printf("updates: invalid CHASKI_REPO %q, falling back to %s", r, defaultRepo)
		return defaultRepo
	}
	return r
}

func apiBaseURL(repo string) string {
	return "https://api.github.com/repos/" + repo
}

func releaseDownloadURL(repo, tag string) string {
	return "https://github.com/" + repo + "/releases/download/" + tag
}

func detectMode() string {
	if os.Getenv("CHASKI_CONTAINER") == "1" {
		return "container"
	}
	for _, p := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(p); err == nil {
			return "container"
		}
	}
	return "direct"
}

func upgradeCommand(repo, channel, mode string) string {
	if channel == "git" && mode == "container" {
		return "docker compose pull && docker compose up -d"
	}
	if repo == defaultRepo {
		return "curl -fsSL https://mychaski.dev/install.sh | sh"
	}
	// mychaski.dev only serves the official installer, so forks use their own.
	return "curl -fsSL https://raw.githubusercontent.com/" + repo + "/main/install.sh | sh"
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	b := []byte(s[:maxBytes])
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1]
	}
	return string(b)
}

type Status struct {
	Installed string `json:"installed"`
	Channel   string `json:"channel"`
	State     string `json:"state"`
	Available string `json:"available,omitempty"`
	Patch     string `json:"patch,omitempty"`
	Checked   string `json:"checked,omitempty"`
	Failed    bool   `json:"failed,omitempty"`
	Automatic bool   `json:"automatic"`
	// AutomaticBlocked says why automatic patches cannot be switched on or off here, if they cannot.
	AutomaticBlocked string `json:"automatic_blocked,omitempty"`
	// Managed says that Chaski Enterprise updates this instance, so it never updates itself.
	Managed        bool           `json:"managed,omitempty"`
	Pin            string         `json:"pin,omitempty"`
	Outcome        string         `json:"outcome,omitempty"`
	Repo           string         `json:"repo,omitempty"`
	Mode           string         `json:"mode,omitempty"`
	UpgradeCommand string         `json:"upgrade_command,omitempty"`
	Notes          string         `json:"notes,omitempty"`
	Upgrade        *UpgradeStatus `json:"upgrade,omitempty"`
}

type Checker struct {
	mu      sync.RWMutex
	checkMu sync.Mutex
	status  Status
	home    string
	repo    string
	baseURL string

	activeFn  func() int
	restartFn func(interrupt bool)

	hostUpdater bool // a timer on the host installs the patches

	upgradeMu        sync.Mutex
	upgradeCancel    context.CancelFunc
	upgradeDone      chan struct{}
	upgradeInterrupt chan struct{}

	// Optional overrides for unit tests.
	downloadURL  string
	execPath     string
	skipVerCheck bool
	pollInterval time.Duration
}

var stable = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var commit = regexp.MustCompile(`^[a-f0-9]{40}$`)

// New starts the update checks. A managed instance only reports what is new, as Chaski Enterprise updates it.
func New(ctx context.Context, home, version string, managed bool) *Checker {
	channel := os.Getenv("CHASKI_CHANNEL")
	if channel == "" {
		channel = "release"
		if commit.MatchString(version) {
			channel = "git"
		}
	}
	repo := resolveRepo()
	mode := detectMode()
	s := Status{
		Installed:      version,
		Channel:        channel,
		State:          "checking",
		Pin:            os.Getenv("CHASKI_PIN"),
		Repo:           repo,
		Mode:           mode,
		UpgradeCommand: upgradeCommand(repo, channel, mode),
		Managed:        managed,
	}
	if managed {
		s.UpgradeCommand = ""
	}
	switch {
	case os.Getenv("CHASKI_UPDATE_CHECKS") == "no":
		s.State = "disabled"
	case channel == "git" && commit.MatchString(version), channel == "release" && stable.MatchString(version):
		// Comparable, so run checks it.
	default:
		s.State = "unknown"
	}
	c := &Checker{home: home, repo: repo, baseURL: apiBaseURL(repo), status: s, hostUpdater: os.Getenv(hostUpdaterEnv) == "yes"}
	c.status.AutomaticBlocked = c.automaticBlocked()
	if s.State == "checking" {
		go c.run(ctx)
		if mode == "direct" && !c.hostUpdater && c.status.AutomaticBlocked == "" {
			go c.runAutomatic(ctx)
		}
	}
	return c
}

// Status returns the cached check and the latest outcome written by the host timer.
func (c *Checker) Status() Status {
	c.mu.RLock()
	s := c.status
	if s.Upgrade != nil {
		u := *s.Upgrade
		s.Upgrade = &u
	}
	c.mu.RUnlock()
	s.Automatic = c.automatic(s)
	path := filepath.Join(c.home, ".update-result")
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return s
	}
	if f, err := os.Open(path); err == nil {
		defer f.Close()
		data, _ := io.ReadAll(io.LimitReader(f, 256))
		s.Outcome = strings.TrimSpace(string(data))
	}
	return s
}

// CheckNow runs an immediate update check unless checks are disabled or the build cannot be compared.
func (c *Checker) CheckNow(ctx context.Context) Status {
	s, _ := c.performCheck(ctx)
	return s
}

func (c *Checker) performCheck(ctx context.Context) (Status, bool) {
	c.checkMu.Lock()
	defer c.checkMu.Unlock()

	c.mu.RLock()
	s := c.status
	c.mu.RUnlock()
	if s.State == "disabled" || s.State == "unknown" {
		return c.Status(), false
	}

	next, err := check(ctx, c.baseURL, s.Installed)
	c.mu.Lock()
	if err != nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			c.status.Failed = true
		}
	} else {
		c.status.Failed = false
		c.status.State = next.State
		c.status.Available = next.Available
		c.status.Patch = next.Patch
		c.status.Notes = next.Notes
		c.status.Checked = time.Now().UTC().Format(time.RFC3339)
	}
	c.mu.Unlock()
	return c.Status(), err == nil
}

func (c *Checker) run(ctx context.Context) {
	retry := time.Minute
	for {
		_, ok := c.performCheck(ctx)
		delay := 24 * time.Hour
		if !ok {
			delay = retry
			retry = min(retry*2, 6*time.Hour)
		} else {
			retry = time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func get(ctx context.Context, url string, dst any) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return false, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return false, fmt.Errorf("GitHub: %s", resp.Status)
	}
	return strings.Contains(resp.Header.Get("Link"), `rel="next"`), json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(dst)
}

type release struct {
	Tag        string `json:"tag_name"`
	Body       string `json:"body"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// Compare canonical numeric components without machine integer limits.
func newer(a, b string) bool {
	if b == "" {
		return true
	}
	right := strings.Split(b, ".")
	for i, x := range strings.Split(a, ".") {
		y := right[i]
		if len(x) != len(y) {
			return len(x) > len(y)
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func check(parent context.Context, url, installed string) (Status, error) {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	s := Status{State: "current"}
	if commit.MatchString(installed) {
		var result struct {
			Status     string
			BaseCommit struct{ SHA string } `json:"base_commit"`
			Commits    []struct {
				SHA    string `json:"sha"`
				Commit struct {
					Message string `json:"message"`
				} `json:"commit"`
			} `json:"commits"`
		}
		// Compare installed...main so commits lists the new updates on main.
		_, err := get(ctx, url+"/compare/"+installed+"...main?per_page=20", &result)
		if err != nil {
			return s, err
		}
		switch result.Status {
		case "ahead":
			var tip struct {
				SHA string `json:"sha"`
			}
			if _, err := get(ctx, url+"/commits/main", &tip); err != nil {
				return s, err
			}
			if !commit.MatchString(tip.SHA) {
				return s, fmt.Errorf("missing main revision")
			}
			s.Available = tip.SHA
			var lines []string
			for i, cm := range result.Commits {
				if i >= maxGitCommits {
					break
				}
				title := strings.TrimSpace(strings.SplitN(cm.Commit.Message, "\n", 2)[0])
				if title == "" {
					continue
				}
				if len(cm.SHA) >= 7 {
					lines = append(lines, "- `"+cm.SHA[:7]+"` "+title)
				} else {
					lines = append(lines, "- "+title)
				}
			}
			if len(lines) > 0 {
				s.Notes = truncateUTF8(strings.Join(lines, "\n"), maxNotesBytes)
			}
		case "identical":
		default:
			s.State = "unknown"
		}
	} else {
		if !stable.MatchString(installed) {
			return Status{State: "unknown"}, nil
		}
		line := installed[:strings.LastIndexByte(installed, '.')+1]
		for page := 1; ; page++ {
			var releases []release
			more, err := get(ctx, url+"/releases?per_page=100&page="+strconv.Itoa(page), &releases)
			if err != nil {
				return s, err
			}
			for _, r := range releases {
				if r.Draft || r.Prerelease || !stable.MatchString(r.Tag) || !newer(r.Tag, installed) {
					continue
				}
				if newer(r.Tag, s.Available) {
					s.Available = r.Tag
					s.Notes = truncateUTF8(r.Body, maxNotesBytes)
				}
				if strings.HasPrefix(r.Tag, line) && newer(r.Tag, s.Patch) {
					s.Patch = r.Tag
				}
			}
			if !more {
				break
			}
		}
	}
	if s.Available != "" {
		s.State = "available"
	}
	return s, nil
}

// LatestPatch is also used by the installer's host timer.
func LatestPatch(installed string) (string, error) {
	if !stable.MatchString(installed) {
		return "", fmt.Errorf("expected a stable release, got %q", installed)
	}
	s, err := check(context.Background(), apiBaseURL(resolveRepo()), installed)
	if err != nil {
		return "", err
	}
	return s.Patch, nil
}
