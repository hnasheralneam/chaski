package tools

import (
	"context"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
)

func runGlob(workspace, pattern, base string) (string, error) {
	root := workspace
	if base != "" {
		root = resolvePath(workspace, base)
	}
	var matches []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		if matchGlob(pattern, filepath.ToSlash(rel)) {
			matches = append(matches, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(matches) == 0 {
		return "(no matches)", nil
	}
	return strings.Join(matches, "\n"), nil
}

func matchGlob(pattern, rel string) bool {
	if !strings.Contains(pattern, "**") {
		ok, _ := filepath.Match(pattern, rel)
		if ok {
			return true
		}
		ok, _ = filepath.Match(pattern, filepath.Base(rel))
		return ok
	}
	parts := strings.Split(pattern, "**")
	prefix := strings.TrimSuffix(parts[0], "/")
	suffix := strings.TrimPrefix(parts[len(parts)-1], "/")
	if prefix != "" && !strings.HasPrefix(rel, prefix) {
		return false
	}
	if suffix == "" {
		return true
	}
	ok, _ := filepath.Match(suffix, filepath.Base(rel))
	return ok || strings.HasSuffix(rel, suffix)
}

func runGrep(ctx context.Context, workspace, pattern, pathArg, globFilter string) (string, error) {
	target := workspace
	if pathArg != "" {
		target = resolvePath(workspace, pathArg)
	}
	args := []string{"--line-number", "--no-heading", "--color=never"}
	if globFilter != "" {
		args = append(args, "--glob", globFilter)
	}
	args = append(args, "--max-columns=500", "--max-columns-preview", "-e", pattern, "--", target)
	cmd := exec.CommandContext(ctx, "rg", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return "(no matches)", nil
		}
		return "", fmt.Errorf("rg: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}
