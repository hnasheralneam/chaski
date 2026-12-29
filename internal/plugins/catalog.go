package plugins

import (
	"archive/tar"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"chaski/internal/config"
)

const (
	// DefaultCatalogRepo is the GitHub repository that hosts official plugins.
	DefaultCatalogRepo = "hnasheralneam/chaski"
	// DefaultCatalogRef is the Git ref (branch or tag) fetched for official plugins.
	DefaultCatalogRef = "main"
	// DefaultCatalogPath is the folder inside the repository containing one subdirectory per plugin.
	DefaultCatalogPath = "plugins"

	catalogCacheTTL    = 5 * time.Minute
	maxArchiveDownload = 50 << 20 // 50 MiB compressed tarball cap
	maxPluginBytes     = 20 << 20 // 20 MiB uncompressed per plugin
	maxPluginFileBytes = 5 << 20  // 5 MiB per file
	maxPluginFiles     = 500
	maxMetaFileBytes   = 256 << 10 // 256 KiB for plugin.json / tools/*.json when scanning catalog
)

// ErrInvalidID is returned when a plugin ID does not match the allowed folder name pattern.
var ErrInvalidID = errors.New("invalid plugin id")

// CatalogEntry describes an official plugin available in the repository's plugins folder.
type CatalogEntry struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Version     string   `json:"version,omitempty"` // the published one
	Icon        string   `json:"icon"`
	Nav         string   `json:"nav"`
	HasUI       bool     `json:"has_ui"`
	HasSkill    bool     `json:"has_skill"`
	Tools       []string `json:"tools"`
	Actions     []string `json:"actions"`
	Env         []string `json:"env"`
	Installed   bool     `json:"installed"`

	InstalledVersion string `json:"installed_version,omitempty"`
	UpdateAvailable  bool   `json:"update_available"`
}

// CatalogResult is returned by Manager.Catalog.
type CatalogResult struct {
	Repo    string         `json:"repo"`
	Ref     string         `json:"ref"`
	Path    string         `json:"path"`
	Plugins []CatalogEntry `json:"plugins"`
}

type catalogCache struct {
	fetchedAt time.Time
	url       string
	subpath   string
	entries   []CatalogEntry
}

func (m *Manager) catalogSource() (repo, ref, subpath, url string) {
	repo = cmp.Or(strings.TrimSpace(m.CatalogRepo), strings.TrimSpace(os.Getenv("CHASKI_PLUGINS_REPO")), DefaultCatalogRepo)
	ref = cmp.Or(strings.TrimSpace(m.CatalogRef), strings.TrimSpace(os.Getenv("CHASKI_PLUGINS_REF")), DefaultCatalogRef)
	subpath = cmp.Or(strings.Trim(strings.TrimSpace(m.CatalogPath), "/"), strings.Trim(strings.TrimSpace(os.Getenv("CHASKI_PLUGINS_PATH")), "/"), DefaultCatalogPath)
	url = strings.TrimSpace(m.CatalogURL)
	if url == "" {
		url = fmt.Sprintf("https://codeload.github.com/%s/tar.gz/%s", repo, ref)
	}
	return repo, ref, subpath, url
}

func (m *Manager) httpClient() *http.Client {
	if m.HTTPClient != nil {
		return m.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// Catalog lists official plugins available in the GitHub repository's plugins folder.
// Results are cached briefly unless refresh is true.
func (m *Manager) Catalog(ctx context.Context, refresh bool) (CatalogResult, error) {
	if refresh {
		return m.catalogWithin(ctx, 0)
	}
	return m.catalogWithin(ctx, catalogCacheTTL)
}

// catalogWithin lists the official plugins as they were at most maxAge ago, compared with what is installed now.
func (m *Manager) catalogWithin(ctx context.Context, maxAge time.Duration) (CatalogResult, error) {
	repo, ref, subpath, url := m.catalogSource()

	var entries []CatalogEntry
	m.catalogMu.Lock()
	if m.catalog != nil && m.catalog.url == url && m.catalog.subpath == subpath && time.Since(m.catalog.fetchedAt) < maxAge {
		entries = cloneCatalogEntries(m.catalog.entries)
		m.catalogMu.Unlock()
	} else {
		m.catalogMu.Unlock()
		fetched, err := m.fetchCatalog(ctx, url, subpath)
		if err != nil {
			return CatalogResult{}, err
		}
		m.catalogMu.Lock()
		m.catalog = &catalogCache{
			fetchedAt: time.Now(),
			url:       url,
			subpath:   subpath,
			entries:   cloneCatalogEntries(fetched),
		}
		m.catalogMu.Unlock()
		entries = fetched
	}

	_ = m.Reload()
	m.mu.RLock()
	for i := range entries {
		e := &entries[i]
		if p, ok := m.plugins[e.ID]; ok {
			e.Installed, e.InstalledVersion = true, p.manifest.Version
			e.UpdateAvailable = updateAvailable(e.InstalledVersion, e.Version)
		}
	}
	m.mu.RUnlock()

	return CatalogResult{
		Repo:    repo,
		Ref:     ref,
		Path:    subpath,
		Plugins: entries,
	}, nil
}

func cloneCatalogEntries(in []CatalogEntry) []CatalogEntry {
	out := make([]CatalogEntry, len(in))
	for i, e := range in {
		e.Tools = append([]string{}, e.Tools...)
		e.Actions = append([]string{}, e.Actions...)
		e.Env = append([]string{}, e.Env...)
		out[i] = e
	}
	return out
}

func (m *Manager) openArchive(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "chaski-plugin-installer")
	resp, err := m.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch official plugins archive: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("fetch official plugins archive: HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

// splitArchivePluginPath parses "<repo-root>/<subpath>/<pluginID>/<rel>" and returns (pluginID, rel, ok).
// rel is empty for the plugin's own root directory entry.
func splitArchivePluginPath(name, subpath string) (pluginID, rel string, ok bool) {
	cleaned := strings.TrimPrefix(path.Clean("/"+name), "/")
	if cleaned == "" || cleaned == "." {
		return "", "", false
	}
	// Drop the top-level archive directory (e.g. "chaski-main/").
	_, rest, found := strings.Cut(cleaned, "/")
	if !found {
		return "", "", false
	}
	prefix := subpath + "/"
	if !strings.HasPrefix(rest, prefix) {
		return "", "", false
	}
	after := strings.TrimPrefix(rest, prefix)
	if after == "" {
		return "", "", false
	}
	pluginID, rel, _ = strings.Cut(after, "/")
	if !idPattern.MatchString(pluginID) {
		return "", "", false
	}
	return pluginID, rel, true
}

func safeRelPath(rel string) (string, error) {
	if rel == "" {
		return "", nil
	}
	if strings.HasPrefix(rel, "/") || strings.Contains(rel, `\`) {
		return "", fmt.Errorf("invalid archive path %q", rel)
	}
	cleaned := path.Clean(rel)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("invalid archive path %q", rel)
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == ".." || seg == "" {
			return "", fmt.Errorf("invalid archive path %q", rel)
		}
	}
	return cleaned, nil
}

type scannedPlugin struct {
	manifestRaw []byte
	files       map[string]struct{}
	tools       []string
	actions     []string
}

func (m *Manager) fetchCatalog(ctx context.Context, url, subpath string) ([]CatalogEntry, error) {
	body, err := m.openArchive(ctx, url)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	gz, err := gzip.NewReader(io.LimitReader(body, maxArchiveDownload))
	if err != nil {
		return nil, fmt.Errorf("decompress archive: %w", err)
	}
	defer gz.Close()

	const maxArchiveDecompressed = 256 << 20
	tr := tar.NewReader(io.LimitReader(gz, maxArchiveDecompressed))
	found := map[string]*scannedPlugin{}

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		id, rel, ok := splitArchivePluginPath(hdr.Name, subpath)
		if !ok || rel == "" {
			continue
		}
		rel, err = safeRelPath(rel)
		if err != nil {
			continue
		}
		sp := found[id]
		if sp == nil {
			sp = &scannedPlugin{files: map[string]struct{}{}}
			found[id] = sp
		}
		sp.files[rel] = struct{}{}

		switch {
		case rel == "plugin.json":
			raw, err := io.ReadAll(io.LimitReader(tr, maxMetaFileBytes+1))
			if err != nil || len(raw) > maxMetaFileBytes {
				continue
			}
			sp.manifestRaw = raw
		case strings.HasPrefix(rel, "tools/") && strings.HasSuffix(rel, ".json") && !strings.Contains(strings.TrimPrefix(rel, "tools/"), "/"):
			raw, err := io.ReadAll(io.LimitReader(tr, maxMetaFileBytes+1))
			if err != nil || len(raw) > maxMetaFileBytes {
				continue
			}
			var spec config.ToolSpec
			if json.Unmarshal(raw, &spec) == nil && spec.Name != "" {
				if spec.UIOnly {
					sp.actions = append(sp.actions, spec.Name)
				} else {
					sp.tools = append(sp.tools, spec.Name)
				}
			}
		}
	}

	entries := make([]CatalogEntry, 0, len(found))
	for _, id := range slices.Sorted(maps.Keys(found)) {
		sp := found[id]
		if len(sp.manifestRaw) == 0 {
			continue
		}
		var mf Manifest
		if err := json.Unmarshal(sp.manifestRaw, &mf); err != nil {
			continue
		}
		name := cmp.Or(strings.TrimSpace(mf.Name), id)
		nav := cmp.Or(strings.TrimSpace(mf.Nav), name)
		icon := cmp.Or(strings.TrimSpace(mf.Icon), "extension")

		uiTarget := "ui/index.html"
		if strings.TrimSpace(mf.UI) != "" {
			if cleaned, err := safeRelPath(mf.UI); err == nil && cleaned != "" {
				uiTarget = cleaned
			}
		}
		_, hasUI := sp.files[uiTarget]
		_, hasSkill := sp.files["skill.md"]

		sort.Strings(sp.tools)
		sort.Strings(sp.actions)
		env := make([]string, 0, len(mf.Env))
		for _, v := range mf.Env {
			if v = strings.TrimSpace(v); v != "" {
				env = append(env, v)
			}
		}

		entries = append(entries, CatalogEntry{
			ID:          id,
			Name:        name,
			Description: strings.TrimSpace(mf.Description),
			Version:     strings.TrimSpace(mf.Version),
			Icon:        icon,
			Nav:         nav,
			HasUI:       hasUI,
			HasSkill:    hasSkill,
			Tools:       append([]string{}, sp.tools...),
			Actions:     append([]string{}, sp.actions...),
			Env:         env,
		})
	}
	return entries, nil
}

// InstallOfficial downloads and installs (or updates) an official plugin from the GitHub repository's plugins folder.
// When updating an already-installed plugin, its state/ directory and enabled/disabled state are preserved.
func (m *Manager) InstallOfficial(ctx context.Context, id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("%w: %q must use lowercase letters, digits, and dashes (up to 31 chars)", ErrInvalidID, id)
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return fmt.Errorf("create plugins dir: %w", err)
	}

	_, _, subpath, url := m.catalogSource()
	stageDir, err := os.MkdirTemp(m.dir, ".install-"+id+"-*")
	if err != nil {
		return fmt.Errorf("create staging dir: %w", err)
	}
	defer os.RemoveAll(stageDir)

	if err := m.extractPlugin(ctx, url, subpath, id, stageDir); err != nil {
		return err
	}

	// Validate the extracted plugin before swapping it into place.
	if check := loadPlugin(id, stageDir, nil); check.err != "" {
		return fmt.Errorf("official plugin %q is invalid: %s", id, check.err)
	}

	m.scan.Lock()
	changed, err := m.swapInstalled(id, stageDir)
	m.scan.Unlock()
	if err != nil {
		return err
	}
	if changed && m.OnChange != nil {
		m.OnChange()
	}
	return nil
}

func (m *Manager) extractPlugin(ctx context.Context, url, subpath, targetID, stageDir string) error {
	body, err := m.openArchive(ctx, url)
	if err != nil {
		return err
	}
	defer body.Close()

	gz, err := gzip.NewReader(io.LimitReader(body, maxArchiveDownload))
	if err != nil {
		return fmt.Errorf("decompress archive: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var totalBytes int64
	var fileCount int
	var hasManifest bool

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}
		id, rel, ok := splitArchivePluginPath(hdr.Name, subpath)
		if !ok || id != targetID || rel == "" {
			continue
		}
		rel, err = safeRelPath(rel)
		if err != nil {
			return err
		}
		if rel == "state" || strings.HasPrefix(rel, "state/") {
			continue
		}

		dst := filepath.Join(stageDir, filepath.FromSlash(rel))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			fileCount++
			if fileCount > maxPluginFiles {
				return fmt.Errorf("plugin %q exceeds maximum file count (%d)", targetID, maxPluginFiles)
			}
			if hdr.Size < 0 || hdr.Size > maxPluginFileBytes {
				return fmt.Errorf("plugin %q file %q exceeds size limit", targetID, rel)
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			perm := os.FileMode(0o644)
			if hdr.Mode&0o111 != 0 {
				perm = 0o755
			}
			f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
			if err != nil {
				return err
			}
			n, copyErr := io.Copy(f, io.LimitReader(tr, maxPluginFileBytes+1))
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			if n > maxPluginFileBytes {
				return fmt.Errorf("plugin %q file %q exceeds size limit", targetID, rel)
			}
			totalBytes += n
			if totalBytes > maxPluginBytes {
				return fmt.Errorf("plugin %q exceeds maximum total size", targetID)
			}
			if rel == "plugin.json" {
				hasManifest = true
			}
		default:
			// Ignore symlinks, hardlinks, and special files.
			continue
		}
	}

	if !hasManifest {
		return fmt.Errorf("official plugin %q %w", targetID, ErrNotFound)
	}
	return nil
}

func (m *Manager) swapInstalled(id, stageDir string) (changed bool, err error) {
	dst := filepath.Join(m.dir, id)
	var backup string
	if _, statErr := os.Lstat(dst); statErr == nil {
		backup = filepath.Join(m.dir, fmt.Sprintf(".backup-%s-%d", id, time.Now().UnixNano()))
		if err := os.Rename(dst, backup); err != nil {
			return false, fmt.Errorf("back up existing plugin: %w", err)
		}
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return false, statErr
	}

	if err := os.Rename(stageDir, dst); err != nil {
		if backup != "" {
			_ = os.Rename(backup, dst)
		}
		return false, fmt.Errorf("install plugin: %w", err)
	}

	if backup != "" {
		oldState := filepath.Join(backup, "state")
		if info, err := os.Stat(oldState); err == nil && info.IsDir() {
			newState := filepath.Join(dst, "state")
			err := os.RemoveAll(newState) // what the plugin saved wins over anything the package ships
			if err == nil {
				err = os.Rename(oldState, newState)
			}
			if err != nil {
				_ = os.RemoveAll(dst)
				if undo := os.Rename(backup, dst); undo != nil {
					return false, fmt.Errorf("keep plugin state: %w (the old version is in %s: %v)", err, backup, undo)
				}
				return false, fmt.Errorf("keep plugin state: %w", err)
			}
		}
		_ = os.RemoveAll(backup)
	}

	return m.reload()
}

// Uninstall removes an installed plugin directory and forgets what state.json says about it, approvals included.
func (m *Manager) Uninstall(id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("%w: %q", ErrInvalidID, id)
	}
	m.scan.Lock()
	changed, err := m.uninstall(id)
	m.scan.Unlock()
	if err != nil {
		return err
	}
	if changed && m.OnChange != nil {
		m.OnChange()
	}
	return nil
}

func (m *Manager) uninstall(id string) (changed bool, err error) {
	dst := filepath.Join(m.dir, id)
	if _, err := os.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("plugin %q %w", id, ErrNotFound)
	} else if err != nil {
		return false, err
	}
	if err := os.RemoveAll(dst); err != nil {
		return false, fmt.Errorf("remove plugin %q: %w", id, err)
	}
	if state, err := loadState(m.statePath()); err == nil {
		if _, approved := state.approved[id]; approved || state.disabled[id] {
			delete(state.disabled, id)
			delete(state.approved, id)
			if err := saveState(m.statePath(), state); err != nil {
				return false, err
			}
		}
	}
	return m.reload()
}
