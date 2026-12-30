package peer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"chaski/internal/store"
)

const (
	maxPeerSiteRead  = 64 << 10  // 64 KiB
	maxPeerSiteWrite = 256 << 10 // 256 KiB
)

var peerSiteToolDefs = json.RawMessage(`[
  {
    "type": "function",
    "function": {
      "name": "peer_site_list",
      "description": "List files inside a site that has been granted in edit mode to this conversation.",
      "parameters": {
        "type": "object",
        "properties": {
          "site_id": {"type": "string", "description": "One of the granted_edit_sites IDs."},
          "path": {"type": "string", "description": "Optional relative subdirectory inside the site (default '.')."}
        },
        "required": ["site_id"]
      }
    }
  },
  {
    "type": "function",
    "function": {
      "name": "peer_site_read",
      "description": "Read a text file inside a site granted in edit mode to this conversation.",
      "parameters": {
        "type": "object",
        "properties": {
          "site_id": {"type": "string", "description": "One of the granted_edit_sites IDs."},
          "path": {"type": "string", "description": "Relative file path inside the site."}
        },
        "required": ["site_id", "path"]
      }
    }
  },
  {
    "type": "function",
    "function": {
      "name": "peer_site_write",
      "description": "Write or update a file inside a site granted in edit mode to this conversation. No shell or build commands are available; call ask_owner if a build or server restart is needed.",
      "parameters": {
        "type": "object",
        "properties": {
          "site_id": {"type": "string", "description": "One of the granted_edit_sites IDs."},
          "path": {"type": "string", "description": "Relative file path inside the site."},
          "content": {"type": "string", "description": "Full file contents to write."}
        },
        "required": ["site_id", "path", "content"]
      }
    }
  }
]`)

func buildPeerToolsJSON(hasEditSites bool) json.RawMessage {
	if !hasEditSites {
		return peerToolsJSON
	}
	var base []json.RawMessage
	var extra []json.RawMessage
	_ = json.Unmarshal(peerToolsJSON, &base)
	_ = json.Unmarshal(peerSiteToolDefs, &extra)
	combined := append(base, extra...)
	out, _ := json.Marshal(combined)
	return out
}

func findGrantedSite(sites []store.Site, id string) (store.Site, bool) {
	id = strings.TrimSpace(id)
	for _, s := range sites {
		if s.ID == id && s.RootDir != "" {
			return s, true
		}
	}
	return store.Site{}, false
}

func cleanSiteRelPath(p string) (string, bool) {
	p = strings.TrimSpace(p)
	if p == "" || p == "." {
		return ".", true
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\") {
		return "", false
	}
	cleaned := filepath.ToSlash(filepath.Clean(p))
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", false
	}
	return cleaned, true
}

func execPeerSiteList(sites []store.Site, rawArgs string) string {
	var a struct {
		SiteID string `json:"site_id"`
		Path   string `json:"path"`
	}
	_ = json.Unmarshal([]byte(rawArgs), &a)
	site, ok := findGrantedSite(sites, a.SiteID)
	if !ok {
		return opaqueNotAvailable
	}
	rel, ok := cleanSiteRelPath(a.Path)
	if !ok {
		return "Invalid path."
	}
	root, err := os.OpenRoot(site.RootDir)
	if err != nil {
		return "Site directory unavailable."
	}
	defer root.Close()
	dir, err := root.Open(rel)
	if err != nil {
		return "Directory not found."
	}
	defer dir.Close()
	entries, err := dir.ReadDir(200)
	if err != nil {
		return "Unable to list directory."
	}
	lines := make([]string, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			name += "/"
		}
		lines = append(lines, name)
	}
	if len(lines) == 0 {
		return "(empty directory)"
	}
	return strings.Join(lines, "\n")
}

func execPeerSiteRead(sites []store.Site, rawArgs string) string {
	var a struct {
		SiteID string `json:"site_id"`
		Path   string `json:"path"`
	}
	_ = json.Unmarshal([]byte(rawArgs), &a)
	site, ok := findGrantedSite(sites, a.SiteID)
	if !ok {
		return opaqueNotAvailable
	}
	rel, ok := cleanSiteRelPath(a.Path)
	if !ok || rel == "." {
		return "Invalid path."
	}
	root, err := os.OpenRoot(site.RootDir)
	if err != nil {
		return "Site directory unavailable."
	}
	defer root.Close()
	f, err := root.Open(rel)
	if err != nil {
		return "File not found."
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxPeerSiteRead+1))
	if err != nil {
		return "Unable to read file."
	}
	if len(b) > maxPeerSiteRead {
		return string(b[:maxPeerSiteRead]) + "\n[truncated]"
	}
	return string(b)
}

func execPeerSiteWrite(sites []store.Site, rawArgs string) string {
	var a struct {
		SiteID  string `json:"site_id"`
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	_ = json.Unmarshal([]byte(rawArgs), &a)
	site, ok := findGrantedSite(sites, a.SiteID)
	if !ok {
		return opaqueNotAvailable
	}
	if len(a.Content) > maxPeerSiteWrite {
		return "File content exceeds 256 KiB limit."
	}
	rel, ok := cleanSiteRelPath(a.Path)
	if !ok || rel == "." {
		return "Invalid path."
	}
	root, err := os.OpenRoot(site.RootDir)
	if err != nil {
		return "Site directory unavailable."
	}
	defer root.Close()
	if parent := filepath.ToSlash(filepath.Dir(rel)); parent != "." && parent != "" {
		if err := root.MkdirAll(parent, 0o755); err != nil {
			return fmt.Sprintf("Unable to create parent directory: %v", err)
		}
	}
	f, err := root.OpenFile(rel, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return "Unable to write file."
	}
	_, err = io.WriteString(f, a.Content)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return "Write failed."
	}
	return fmt.Sprintf("Updated %s in site %s (%d bytes).", rel, site.ID, len(a.Content))
}

// saveSite keeps the files of a site as a version before the first write of a turn, so that the owner can undo it.
func (m *Manager) saveSite(ctx context.Context, ch store.PeerChannel, sites []store.Site, tc store.WireToolCall, saved map[string]bool) error {
	if m.Sites == nil || tc.Function.Name != "peer_site_write" {
		return nil
	}
	var a struct {
		SiteID string `json:"site_id"`
	}
	_ = json.Unmarshal([]byte(tc.Function.Arguments), &a)
	site, ok := findGrantedSite(sites, a.SiteID)
	if !ok || site.Kind != "static" || saved[site.ID] {
		return nil
	}
	saved[site.ID] = true
	_, err := m.Sites.Save(ctx, site, "Before changes from "+ch.Name)
	return err
}

// finishSiteEdits snapshots each site modified during a peer turn, bumps updated_at, and notifies open UIs.
func (m *Manager) finishSiteEdits(ctx context.Context, ch store.PeerChannel, editSites []store.Site, saved map[string]bool) {
	if len(saved) == 0 {
		return
	}
	// Detach from cancellation so post-edit snapshots are still recorded if the turn ended right after writing.
	bg := context.WithoutCancel(ctx)
	changed := false
	for id := range saved {
		site, ok := findGrantedSite(editSites, id)
		if !ok {
			continue
		}
		if m.Sites != nil && site.Kind == "static" {
			_, _ = m.Sites.Save(bg, site, "Changes from "+ch.Name)
		}
		if m.store != nil {
			_ = m.store.TouchSite(bg, site.ID)
		}
		changed = true
	}
	if changed {
		m.emit("sites_updated", nil)
	}
}
