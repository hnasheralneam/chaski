package plugins

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"chaski/internal/config"

	"gopkg.in/yaml.v3"
)

func loadPlugin(id, dir string, dotEnv map[string]string) *loaded {
	p := &loaded{id: id, dir: dir, env: map[string]string{}}
	if err := p.load(dotEnv); err != nil {
		p.err = err.Error()
	}
	m := &p.manifest
	m.Name = cmp.Or(strings.TrimSpace(m.Name), id)
	m.Nav = cmp.Or(strings.TrimSpace(m.Nav), m.Name)
	m.Version = strings.TrimSpace(m.Version)
	m.Icon = cmp.Or(strings.TrimSpace(m.Icon), "extension")
	return p
}

func (p *loaded) load(dotEnv map[string]string) error {
	if !idPattern.MatchString(p.id) {
		return errors.New("plugin folder name must use lowercase letters, digits, and dashes (up to 31 chars)")
	}
	raw, err := os.ReadFile(filepath.Join(p.dir, "plugin.json"))
	if err != nil {
		return fmt.Errorf("read plugin.json: %w", err)
	}
	if err := json.Unmarshal(raw, &p.manifest); err != nil {
		return fmt.Errorf("parse plugin.json: %w", err)
	}
	// Before anything else can fail, so that a broken plugin's secrets are still kept private.
	p.loadEnv(dotEnv)

	if p.access, err = resolveAccess(p.manifest, p.env); err != nil {
		return err
	}
	if p.uiPath, err = resolveUI(p.dir, p.manifest.UI); err != nil {
		return err
	}
	for _, ext := range p.manifest.Opens {
		if !extPattern.MatchString(ext) {
			return fmt.Errorf("opens: %q is not a file extension such as .pdf", ext)
		}
	}
	if len(p.manifest.Opens) > 0 && p.uiPath == "" {
		return errors.New("opens needs a page (ui/index.html) to show the files")
	}
	if p.manifest.Panel && p.uiPath == "" {
		return errors.New("panel needs a page (ui/index.html) to show")
	}
	if info, err := os.Stat(filepath.Join(p.dir, "skill.md")); err == nil && !info.IsDir() {
		p.skillPath = filepath.Join(p.dir, "skill.md")
	}
	if p.tools, err = loadPluginTools(p.id, filepath.Join(p.dir, "tools")); err != nil {
		return err
	}
	for _, t := range p.tools {
		if t.Panel && !p.manifest.Panel {
			return fmt.Errorf(`tool %s opens a panel, which needs "panel": true in plugin.json`, t.Name)
		}
		if t.Panel && t.Shows != "" {
			return fmt.Errorf("tool %s can open the panel or show a file, not both", t.Name)
		}
	}
	p.approvals, err = loadPluginApprovals(filepath.Join(p.dir, "approvals.yaml"))
	return err
}

// loadEnv reads the declared variables and takes them out of the environment that all commands inherit.
func (p *loaded) loadEnv(dotEnv map[string]string) {
	for _, name := range p.manifest.Env {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		v := config.CurrentEnv(name, dotEnv)
		if v == "" {
			p.missingEnv = append(p.missingEnv, name)
			continue
		}
		p.env[name] = v
		// Variables that others need, such as PATH or SSH_AUTH_SOCK, stay.
		if _, ok := dotEnv[name]; ok || config.IsSecretName(name) && !filepath.IsAbs(v) {
			config.HideEnv(name)
		}
	}
}

func resolveUI(dir, rel string) (string, error) {
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("resolve plugin directory: %w", err)
	}
	candidate := rel
	if candidate == "" {
		candidate = filepath.Join("ui", "index.html")
	}
	full := filepath.Clean(filepath.Join(realDir, candidate))
	within, err := filepath.Rel(realDir, full)
	if err != nil || within == ".." || strings.HasPrefix(within, ".."+string(filepath.Separator)) || filepath.IsAbs(within) {
		return "", fmt.Errorf("ui path %q must stay inside the plugin directory", rel)
	}
	realFull, err := filepath.EvalSymlinks(full)
	if err != nil {
		if rel == "" {
			return "", nil
		}
		return "", fmt.Errorf("ui file %q not found", rel)
	}
	withinReal, err := filepath.Rel(realDir, realFull)
	if err != nil || withinReal == ".." || strings.HasPrefix(withinReal, ".."+string(filepath.Separator)) || filepath.IsAbs(withinReal) {
		if rel == "" {
			return "", fmt.Errorf("default ui file %q resolves outside the plugin directory", candidate)
		}
		return "", fmt.Errorf("ui path %q must stay inside the plugin directory", rel)
	}
	info, err := os.Stat(realFull)
	if err != nil || info.IsDir() {
		if rel == "" {
			return "", nil
		}
		return "", fmt.Errorf("ui file %q not found", rel)
	}
	return realFull, nil
}

func loadPluginTools(pluginID, toolsDir string) ([]config.ToolSpec, error) {
	entries, err := os.ReadDir(toolsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read tools dir: %w", err)
	}
	var specs []config.ToolSpec
	seen := map[string]struct{}{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(toolsDir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("read tool %s: %w", e.Name(), err)
		}
		var spec config.ToolSpec
		if err := json.Unmarshal(data, &spec); err != nil {
			return nil, fmt.Errorf("parse tool %s: %w", e.Name(), err)
		}
		if spec.Handler != "exec" && spec.Handler != "http" {
			return nil, fmt.Errorf("tool %s: plugin tools must use exec or http handler", e.Name())
		}
		if err := config.ValidateToolSpec(&spec); err != nil {
			return nil, fmt.Errorf("invalid tool %s: %w", e.Name(), err)
		}
		// The gateway would refuse every request of a session that has such a tool.
		if !toolNamePattern.MatchString(spec.Name) {
			return nil, fmt.Errorf("invalid tool %s: name %q must use only letters, digits, _ and - (up to 64 chars)", e.Name(), spec.Name)
		}
		if !bytes.HasPrefix(bytes.TrimSpace(spec.Parameters), []byte("{")) {
			return nil, fmt.Errorf("invalid tool %s: parameters must be a JSON schema object", e.Name())
		}
		if _, dup := seen[spec.Name]; dup {
			return nil, fmt.Errorf("duplicate tool name %q", spec.Name)
		}
		seen[spec.Name] = struct{}{}
		canon, err := config.CanonicalJSON(spec.Parameters)
		if err != nil {
			return nil, fmt.Errorf("canonicalize params for %s: %w", spec.Name, err)
		}
		spec.Parameters = canon
		spec.PluginID = pluginID
		spec.BaseDir = toolsDir
		specs = append(specs, spec)
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].Name < specs[j].Name })
	return specs, nil
}

func loadPluginApprovals(path string) ([]config.ApprovalRule, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read approvals.yaml: %w", err)
	}
	var rules []config.ApprovalRule
	if err := yaml.Unmarshal(raw, &rules); err != nil {
		return nil, fmt.Errorf("parse approvals.yaml: %w", err)
	}
	for _, r := range rules {
		if err := r.Validate(); err != nil {
			return nil, fmt.Errorf("approvals.yaml: %w", err)
		}
	}
	return rules, nil
}
