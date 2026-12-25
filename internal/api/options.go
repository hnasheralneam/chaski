package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"chaski/internal/store"
)

func validateOptions(approval, effort string) error {
	switch approval {
	case "", store.ApprovalAsk, store.ApprovalFull, store.ApprovalPlan:
	default:
		return fmt.Errorf("unknown approval mode %q", approval)
	}
	switch effort {
	case "", "none", "low", "medium", "high", "max":
		return nil
	}
	return fmt.Errorf("unknown effort %q", effort)
}

// workspacePath checks a folder chosen for a new session; empty means the default workspace.
func (s *Server) workspacePath(raw string) (string, error) {
	if raw == "" {
		return s.cfg.Workspace.Path, nil
	}
	path := expandHome(raw)
	if info, err := os.Stat(path); err != nil || !info.IsDir() || !filepath.IsAbs(path) {
		return "", fmt.Errorf("%s is not a folder on this machine", raw)
	}
	return filepath.Clean(path), nil
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return home + path[1:]
		}
	}
	return path
}
