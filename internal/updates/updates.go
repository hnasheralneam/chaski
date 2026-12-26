// Package updates checks public Chaski builds without transmitting instance settings.
package updates

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const repo = "hnasheralneam/chaski"
const base = "https://api.github.com/repos/" + repo

type Status struct {
	Installed string `json:"installed"`
	Channel   string `json:"channel"`
	State     string `json:"state"`
	Available string `json:"available,omitempty"`
	Patch     string `json:"patch,omitempty"`
	Checked   string `json:"checked,omitempty"`
	Failed    bool   `json:"failed,omitempty"`
	Automatic bool   `json:"automatic"`
	Pin       string `json:"pin,omitempty"`
	Outcome   string `json:"outcome,omitempty"`
}

type Checker struct {
	mu     sync.RWMutex
	status Status
	home   string
}

var stable = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var commit = regexp.MustCompile(`^[a-f0-9]{40}$`)

func New(ctx context.Context, home, version string) *Checker {
	channel := os.Getenv("CHASKI_CHANNEL")
	if channel == "" {
		channel = "release"
		if commit.MatchString(version) {
			channel = "git"
		}
	}
	s := Status{Installed: version, Channel: channel, State: "checking", Pin: os.Getenv("CHASKI_PIN")}
	switch {
	case os.Getenv("CHASKI_UPDATE_CHECKS") == "no":
		s.State = "disabled"
	case channel == "git" && commit.MatchString(version), channel == "release" && stable.MatchString(version):
		s.Automatic = channel == "release" && s.Pin == "" && os.Getenv("CHASKI_AUTO_PATCH") == "yes"
	default:
		s.State = "unknown"
	}
	c := &Checker{home: home, status: s}
	if s.State == "checking" {
		go c.run(ctx, s)
	}
	return c
}

// Status returns the cached check and the latest outcome written by the host timer.
func (c *Checker) Status() Status {
	c.mu.RLock()
	s := c.status
	c.mu.RUnlock()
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

func (c *Checker) run(ctx context.Context, s Status) {
	retry := time.Minute
	for {
		next, err := check(ctx, base, s.Installed)
		delay := 24 * time.Hour
		if err != nil {
			s.Failed = true
			delay = retry
			retry = min(retry*2, 6*time.Hour)
		} else {
			retry = time.Minute
			s.Failed = false
			s.State, s.Available, s.Patch = next.State, next.Available, next.Patch
			s.Checked = time.Now().UTC().Format(time.RFC3339)
		}
		c.mu.Lock()
		c.status = s
		c.mu.Unlock()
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
		}
		// Compare from main so the response identifies the exact main revision checked.
		_, err := get(ctx, url+"/compare/main..."+installed+"?per_page=1", &result)
		if err != nil {
			return s, err
		}
		switch result.Status {
		case "behind":
			if !commit.MatchString(result.BaseCommit.SHA) {
				return s, fmt.Errorf("missing main revision")
			}
			s.Available = result.BaseCommit.SHA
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
	s, err := check(context.Background(), base, installed)
	if err != nil {
		return "", err
	}
	return s.Patch, nil
}
