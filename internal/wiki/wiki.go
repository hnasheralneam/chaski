package wiki

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

type Commit struct {
	Hash    string `json:"hash"`
	Date    string `json:"date"`
	Message string `json:"message"`
}

type Manager struct {
	dir string
	mu  sync.Mutex
}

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
	m.mu.Lock()
	defer m.mu.Unlock()
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		return nil, err
	}
	var slugs []string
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
	p, err := m.pagePath(slug)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (m *Manager) Write(slug, content string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, err := m.pagePath(slug)
	if err != nil {
		return err
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		return err
	}
	return m.commit("wiki: update " + slug)
}

func (m *Manager) Edit(slug, oldStr, newStr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, err := m.pagePath(slug)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	body := string(raw)
	count := strings.Count(body, oldStr)
	if count == 0 {
		return fmt.Errorf("old_string not found in wiki page %q", slug)
	}
	if count > 1 {
		return fmt.Errorf("old_string matched %d times in wiki page %q; provide more context", count, slug)
	}
	updated := strings.Replace(body, oldStr, newStr, 1)
	if err := os.WriteFile(p, []byte(updated), 0o644); err != nil {
		return err
	}
	return m.commit("wiki: edit " + slug)
}

func (m *Manager) Delete(slug string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, err := m.pagePath(slug)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil {
		return err
	}
	return m.commit("wiki: delete " + slug)
}

// History returns human-only Git commit history for a wiki page (or all pages if slug is empty).
func (m *Manager) History(slug string, limit int) ([]Commit, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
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
	if err != nil || strings.TrimSpace(out) == "" {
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
	m.mu.Lock()
	defer m.mu.Unlock()
	if hash == "" || strings.HasPrefix(hash, "-") {
		return "", fmt.Errorf("invalid commit hash")
	}
	return m.git("show", "--format=", hash)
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
	if err != nil || strings.TrimSpace(status) == "" {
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
