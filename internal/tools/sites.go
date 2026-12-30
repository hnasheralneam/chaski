package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"chaski/internal/store"

	"github.com/google/uuid"
)

func (r *Registry) registerSiteTools() {
	r.Register("site_publish", Typed(r.runSitePublish))
	r.Register("site_list", Typed(r.runSiteList))
	r.Register("site_versions", Typed(r.runSiteVersions))
	r.Register("site_delete", Typed(r.runSiteDelete))
}

func (r *Registry) checkSitesEnabled() error {
	if r.cfg != nil && !r.cfg.SitesEnabled() {
		return errors.New("sites are disabled in Settings")
	}
	return nil
}

func (r *Registry) runSitePublish(ctx context.Context, ec ExecContext, a struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Kind        string `json:"kind"`
	RootDir     string `json:"root_dir"`
	Port        int    `json:"port"`
	SPAFallback *bool  `json:"spa_fallback"`
	Visibility  string `json:"visibility"`
	Note        string `json:"note"`
}) (Output, error) {
	if err := r.checkSitesEnabled(); err != nil {
		return Output{}, err
	}
	if r.store == nil {
		return Output{}, errors.New("site store is unavailable")
	}
	kind := strings.ToLower(strings.TrimSpace(a.Kind))
	if kind == "" {
		if a.Port > 0 {
			kind = "server"
		} else {
			kind = "static"
		}
	}
	rootDir := strings.TrimSpace(a.RootDir)
	if kind == "static" {
		if rootDir == "" {
			return Output{}, errors.New("root_dir is required for static sites")
		}
		if !filepath.IsAbs(rootDir) && ec.Workspace != "" {
			rootDir = filepath.Join(ec.Workspace, rootDir)
		}
		abs, err := filepath.Abs(rootDir)
		if err != nil {
			return Output{}, err
		}
		if !isWithinSiteRoots(abs, ec.Workspace, r.cfg.Workspace.Path, "/projects") {
			return Output{}, errors.New("root_dir must be inside the workspace or /projects")
		}
		if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
			return Output{}, fmt.Errorf("root_dir %q does not exist or is not a directory", abs)
		}
		rootDir = abs
	} else if kind == "server" {
		if a.Port < 1024 || a.Port > 65535 || a.Port == 8085 || a.Port == 5432 {
			return Output{}, fmt.Errorf("invalid port %d (must be 1024-65535, excluding 8085 and 5432)", a.Port)
		}
	}

	var sessionID *uuid.UUID
	sid := ec.RootID
	if sid == uuid.Nil {
		sid = ec.SessionID
	}
	if sid != uuid.Nil {
		sessionID = &sid
	}
	spa := true
	if a.SPAFallback != nil {
		spa = *a.SPAFallback
	}
	site, err := r.store.UpsertSite(ctx, store.Site{
		ID:          a.ID,
		SessionID:   sessionID,
		Title:       a.Title,
		Description: a.Description,
		Kind:        kind,
		RootDir:     rootDir,
		Port:        a.Port,
		SPAFallback: spa,
		Visibility:  a.Visibility,
	})
	if err != nil {
		return Output{}, err
	}
	out := map[string]any{
		"id":          site.ID,
		"title":       site.Title,
		"kind":        site.Kind,
		"visibility":  site.Visibility,
		"preview_url": "/s/" + site.ID + "/",
		"root_dir":    site.RootDir,
		"port":        site.Port,
	}
	if site.Kind == "static" {
		if version, err := r.Sites.Save(ctx, site, a.Note); err != nil {
			out["version_error"] = "published, but not saved as a version: " + err.Error()
		} else {
			out["version"] = version.Number
		}
	}
	if r.OnSitesChanged != nil {
		r.OnSitesChanged()
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	return Output{Text: string(b)}, nil
}

func (r *Registry) runSiteList(ctx context.Context, _ ExecContext, _ struct{}) (Output, error) {
	if err := r.checkSitesEnabled(); err != nil {
		return Output{}, err
	}
	if r.store == nil {
		return Output{}, errors.New("site store is unavailable")
	}
	sites, err := r.store.ListSites(ctx)
	if err != nil {
		return Output{}, err
	}
	b, _ := json.MarshalIndent(sites, "", "  ")
	return Output{Text: string(b)}, nil
}

// runSiteVersions lists the versions of a site, or goes back to one.
func (r *Registry) runSiteVersions(ctx context.Context, _ ExecContext, a struct {
	ID      string `json:"id"`
	Restore int    `json:"restore"`
}) (Output, error) {
	if err := r.checkSitesEnabled(); err != nil {
		return Output{}, err
	}
	if r.store == nil {
		return Output{}, errors.New("site store is unavailable")
	}
	site, err := r.store.GetSite(ctx, a.ID)
	if err != nil {
		return Output{}, err
	}
	if a.Restore != 0 {
		version, err := r.Sites.Restore(ctx, site, a.Restore)
		if r.OnSitesChanged != nil {
			r.OnSitesChanged() // also after a failure, which may have saved a version
		}
		if err != nil {
			return Output{}, err
		}
		return Output{Text: fmt.Sprintf("Site %q is back at version %d, saved as version %d. The files in %s changed; read them again before editing. If they are built from source, the source did not change.", site.ID, a.Restore, version.Number, site.RootDir)}, nil
	}
	versions, current, err := r.Sites.List(ctx, site)
	if err != nil {
		return Output{}, err
	}
	b, _ := json.MarshalIndent(map[string]any{"versions": versions, "current": current}, "", "  ")
	return Output{Text: string(b)}, nil
}

func (r *Registry) runSiteDelete(ctx context.Context, _ ExecContext, a struct {
	ID string `json:"id"`
}) (Output, error) {
	if err := r.checkSitesEnabled(); err != nil {
		return Output{}, err
	}
	if r.store == nil {
		return Output{}, errors.New("site store is unavailable")
	}
	if err := r.store.DeleteSite(ctx, a.ID); err != nil {
		return Output{}, err
	}
	r.Sites.Clean(ctx)
	if r.OnSitesChanged != nil {
		r.OnSitesChanged()
	}
	return Output{Text: fmt.Sprintf("Deleted site %q", a.ID)}, nil
}

func isWithinSiteRoots(target string, roots ...string) bool {
	resolved := evalSitePath(target)
	hasRoot := false
	for _, base := range roots {
		base = strings.TrimSpace(base)
		if base == "" {
			continue
		}
		absBase, err := filepath.Abs(base)
		if err != nil {
			continue
		}
		hasRoot = true
		baseResolved := evalSitePath(absBase)
		rel, err := filepath.Rel(baseResolved, resolved)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return !hasRoot
}

func evalSitePath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	dir := filepath.Dir(p)
	if dir == p {
		return p
	}
	return filepath.Join(evalSitePath(dir), filepath.Base(p))
}
