package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"chaski/internal/device"
	"chaski/internal/folderpick"
)

var pickFolderDialog = folderpick.Pick

// folderStore tracks folders on this computer that the user explicitly opened for a server.
type folderStore struct {
	mu      sync.Mutex
	roots   []string
	persist func([]string)
}

func newFolderStore(initial []string, persist func([]string)) *folderStore {
	s := &folderStore{persist: persist}
	for _, p := range initial {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = filepath.Clean(abs)
		}
		if !slices.Contains(s.roots, p) {
			s.roots = append(s.roots, p)
		}
	}
	return s
}

func (s *folderStore) add(path string) string {
	if s == nil {
		return filepath.Clean(path)
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	path = filepath.Clean(path)
	s.mu.Lock()
	changed := false
	if !slices.Contains(s.roots, path) {
		s.roots = append(s.roots, path)
		changed = true
	}
	snapshot := slices.Clone(s.roots)
	persist := s.persist
	s.mu.Unlock()
	if changed && persist != nil {
		persist(snapshot)
	}
	return path
}

func (s *folderStore) allows(target string) bool {
	if s == nil || strings.TrimSpace(target) == "" {
		return false
	}
	s.mu.Lock()
	roots := slices.Clone(s.roots)
	s.mu.Unlock()
	for _, root := range roots {
		if device.IsWithinLocal(root, target) {
			return true
		}
	}
	return false
}

func isFolderRPC(kind string) bool {
	switch kind {
	case "pick_folder", "list_dir", "read_file", "glob_files", "grep_files":
		return true
	}
	return false
}

func handleFolderRPC(ctx context.Context, m device.Message, folders *folderStore) (string, error) {
	switch m.Type {
	case "pick_folder":
		initial := strings.TrimSpace(m.Text)
		if initial != "" {
			if info, err := os.Stat(initial); err != nil || !info.IsDir() {
				initial = ""
			}
		}
		if initial == "" {
			initial, _ = os.UserHomeDir()
		}
		picked, cancelled, err := pickFolderDialog(ctx, initial)
		if err != nil {
			if errors.Is(err, folderpick.ErrUnavailable) {
				return "", errors.New("native folder picker is unavailable on this computer")
			}
			return "", err
		}
		if cancelled || strings.TrimSpace(picked) == "" {
			return marshalJSON(device.FolderPickResult{Cancelled: true})
		}
		cleaned := folders.add(strings.TrimSpace(picked))
		return marshalJSON(device.FolderPickResult{Path: cleaned})

	case "list_dir":
		if !folders.allows(m.Text) {
			return "", errors.New("that folder has not been opened in Chaski")
		}
		listing, err := device.ListDir(m.Text)
		if err != nil {
			return "", err
		}
		return marshalJSON(listing)

	case "read_file":
		var req device.FileReadRequest
		if err := json.Unmarshal([]byte(m.Data), &req); err != nil {
			return "", errors.New("invalid read_file request")
		}
		if !folders.allows(req.Path) {
			return "", errors.New("that file is outside the folders opened in Chaski")
		}
		res, err := device.ReadFile(req)
		if err != nil {
			return "", err
		}
		return marshalJSON(res)

	case "glob_files":
		var req device.SearchRequest
		if err := json.Unmarshal([]byte(m.Data), &req); err != nil {
			return "", errors.New("invalid glob_files request")
		}
		if !folders.allows(req.Root) {
			return "", errors.New("that folder has not been opened in Chaski")
		}
		text, err := device.Glob(ctx, req)
		if err != nil {
			return "", err
		}
		return marshalJSON(struct {
			Text string `json:"text"`
		}{Text: text})

	case "grep_files":
		var req device.SearchRequest
		if err := json.Unmarshal([]byte(m.Data), &req); err != nil {
			return "", errors.New("invalid grep_files request")
		}
		if !folders.allows(req.Root) {
			return "", errors.New("that folder has not been opened in Chaski")
		}
		text, err := device.Grep(ctx, req)
		if err != nil {
			return "", err
		}
		return marshalJSON(struct {
			Text string `json:"text"`
		}{Text: text})

	default:
		return "", errors.New("unsupported folder request")
	}
}

func marshalJSON(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
