package wiki

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Commit struct {
	Hash    string `json:"hash"`
	Date    string `json:"date"`
	Message string `json:"message"`
}

type Manager struct {
	dir string
	// change serialises writers end to end, so one change makes one commit, and holds while git runs.
	change sync.Mutex
	// files guards the pages in the working tree. Readers share it, and a writer takes it alone only to read and
	// replace a page, so listing or reading the wiki never waits for a commit.
	files sync.RWMutex
	// deleted hears the text of a page that was deleted, and when it was last written.
	deleted func(content string, modified time.Time)
}

// OnDeleted sets what runs after a page is deleted. Set it before the manager is shared.
func (m *Manager) OnDeleted(fn func(content string, modified time.Time)) { m.deleted = fn }

func New(workspacePath string) (*Manager, error) {
	dir := filepath.Join(workspacePath, "wiki")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	m := &Manager{dir: dir}
	if err := m.ensureGit(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) List() ([]string, error) {
	m.files.RLock()
	defer m.files.RUnlock()
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		return nil, err
	}
	slugs := []string{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		slugs = append(slugs, strings.TrimSuffix(e.Name(), ".md"))
	}
	sort.Strings(slugs)
	return slugs, nil
}

func (m *Manager) Read(slug string) (string, error) {
	m.files.RLock()
	defer m.files.RUnlock()
	p, err := m.pagePath(slug)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(p)
	return string(data), err
}

func (m *Manager) Write(slug, content string) error {
	return m.Update(slug, func(string, bool) (string, error) { return content, nil })
}

// Update replaces a page with what change returns for its present content. Nobody else can write in between. An error
// from change leaves the page as it is.
func (m *Manager) Update(slug string, change func(current string, exists bool) (string, error)) error {
	m.change.Lock()
	defer m.change.Unlock()
	p, err := m.pagePath(slug)
	if err != nil {
		return err
	}
	if err := m.replace(p, change); err != nil {
		return err
	}
	return m.commit("wiki: update " + slug)
}

// replace reads the page, asks change for its new text, and writes it, all while no other writer or reader of the
// working tree runs.
func (m *Manager) replace(p string, change func(current string, exists bool) (string, error)) error {
	m.files.Lock()
	defer m.files.Unlock()
	raw, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	updated, err := change(string(raw), err == nil)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".wiki-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.WriteString(updated); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, p); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func (m *Manager) Delete(slug string) error {
	content, modified, err := m.remove(slug)
	if !modified.IsZero() && m.deleted != nil { // the page is gone, even if the commit failed
		m.deleted(content, modified)
	}
	return err
}

func (m *Manager) remove(slug string) (content string, modified time.Time, err error) {
	m.change.Lock()
	defer m.change.Unlock()
	p, err := m.pagePath(slug)
	if err != nil {
		return "", time.Time{}, err
	}
	m.files.Lock()
	info, err := os.Stat(p)
	var raw []byte
	if err == nil {
		raw, err = os.ReadFile(p)
	}
	if err == nil {
		err = os.Remove(p)
	}
	m.files.Unlock()
	if err != nil {
		return "", time.Time{}, err
	}
	return string(raw), info.ModTime(), m.commit("wiki: delete " + slug)
}

// History returns human-only Git commit history for a wiki page (or all pages if slug is empty).
func (m *Manager) History(slug string, limit int) ([]Commit, error) {
	if limit <= 0 {
		limit = 30
	}
	args := []string{"log", fmt.Sprintf("-n%d", limit), "--pretty=format:%H\t%aI\t%s"}
	if slug != "" {
		p, err := m.pagePath(slug)
		if err != nil {
			return nil, err
		}
		args = append(args, "--", filepath.Base(p))
	}
	out, err := m.git(args...)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(out) == "" {
		return nil, nil
	}
	var commits []Commit
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) == 3 {
			commits = append(commits, Commit{Hash: parts[0], Date: parts[1], Message: parts[2]})
		}
	}
	return commits, nil
}

// Diff returns the human-only Git diff for a specific commit hash.
func (m *Manager) Diff(hash string) (string, error) {
	if hash == "" || strings.HasPrefix(hash, "-") {
		return "", fmt.Errorf("invalid commit hash")
	}
	return m.git("show", "--format=", hash)
}

// DiffText returns the unified diff between two texts, in the format of Diff.
func DiffText(before, after string) (string, error) {
	dir, err := os.MkdirTemp("", "chaski-diff-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if err := errors.Join(os.WriteFile(filepath.Join(dir, "before"), []byte(before), 0o600), os.WriteFile(filepath.Join(dir, "after"), []byte(after), 0o600)); err != nil {
		return "", err
	}
	cmd := exec.Command("git", "diff", "--no-index", "--no-ext-diff", "--no-color", "before", "after")
	cmd.Dir = dir
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 { // the texts differ
		err = nil
	}
	return string(out), err
}

func (m *Manager) pagePath(slug string) (string, error) {
	slug = strings.TrimSpace(strings.TrimSuffix(slug, ".md"))
	if slug == "" || strings.Contains(slug, "/") || strings.Contains(slug, "\\") || strings.Contains(slug, "..") {
		return "", fmt.Errorf("invalid wiki slug %q", slug)
	}
	return filepath.Join(m.dir, slug+".md"), nil
}

func (m *Manager) ensureGit() error {
	if _, err := os.Stat(filepath.Join(m.dir, ".git")); err == nil {
		return nil
	}
	if _, err := m.git("init"); err != nil {
		return err
	}
	_, _ = m.git("config", "user.name", "Chaski Wiki")
	_, _ = m.git("config", "user.email", "wiki@chaski.local")
	return nil
}

func (m *Manager) commit(msg string) error {
	if _, err := m.git("add", "-A"); err != nil {
		return err
	}
	status, err := m.git("status", "--porcelain")
	if err != nil {
		return err
	}
	if strings.TrimSpace(status) == "" {
		return nil
	}
	_, err = m.git("commit", "-m", msg)
	return err
}

func (m *Manager) git(args ...string) (string, error) {
	// The user's own signing and hooks would block or reject these automatic commits. In a container, the folder can
	// belong to another user.
	cmd := exec.Command("git", append([]string{"-c", "commit.gpgSign=false", "-c", "core.hooksPath=/dev/null", "-c", "safe.directory=*"}, args...)...)
	cmd.Dir = m.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %v: %w (%s)", args, err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}
