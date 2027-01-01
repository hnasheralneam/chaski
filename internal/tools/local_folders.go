package tools

import (
	"context"
	"fmt"
	"os"
	"strings"

	"chaski/internal/device"
	"chaski/internal/store"
)

// matchLocalFolder finds which opened computer folder (if any) a tool call path refers to,
// returning the matched folder, the resolved path on that computer, and true if matched.
func matchLocalFolder(ec ExecContext, rawPath string, checkServerFirst bool) (store.LocalFolder, string, bool) {
	if len(ec.LocalFolders) == 0 {
		return store.LocalFolder{}, "", false
	}
	p := strings.TrimSpace(rawPath)
	if device.IsAbsPath(p) {
		for _, f := range ec.LocalFolders {
			if device.WithinFolder(f.Path, p) {
				return f, p, true
			}
		}
		return store.LocalFolder{}, "", false
	}
	if p == "" || p == "." {
		return store.LocalFolder{}, "", false
	}
	if checkServerFirst && ec.Workspace != "" {
		if _, err := os.Stat(resolvePath(ec.Workspace, p)); err == nil {
			return store.LocalFolder{}, "", false
		}
	}
	if len(ec.LocalFolders) == 1 {
		f := ec.LocalFolders[0]
		return f, device.JoinRemotePath(f.Path, p), true
	}
	return store.LocalFolder{}, "", false
}

func (r *Registry) computerForFolder(f store.LocalFolder) (*device.Computer, error) {
	c := r.Computers.FindByClientID(f.ClientID)
	if c == nil {
		name := f.ComputerName
		if name == "" {
			name = "your computer"
		}
		return nil, fmt.Errorf("folder %s is on %q, which is not connected right now — open the Chaski desktop app to access it", f.Path, name)
	}
	if !c.SupportsFolders() {
		return nil, fmt.Errorf("update the Chaski desktop app on %q to read opened folders", c.Name)
	}
	return c, nil
}

func (r *Registry) readLocalFolderFile(ctx context.Context, f store.LocalFolder, path string, offset, limit int) (Output, error) {
	c, err := r.computerForFolder(f)
	if err != nil {
		return Output{}, err
	}
	res, err := c.ReadFile(ctx, device.FileReadRequest{Path: path, Offset: offset, Limit: limit})
	if err != nil {
		return Output{}, err
	}
	if res.Binary {
		return Output{}, fmt.Errorf("%s is a binary file (%d bytes); attach it to the chat or use execute with the computer to inspect it", path, res.Size)
	}
	if res.TotalLines > 0 && res.StartLine > res.TotalLines {
		return Output{Text: fmt.Sprintf("(file has %d lines; offset %d is past EOF)", res.TotalLines, res.StartLine)}, nil
	}
	var b strings.Builder
	if res.Text != "" {
		lines := strings.Split(res.Text, "\n")
		start := max(res.StartLine, 1)
		for i, line := range lines {
			fmt.Fprintf(&b, "%d: %s\n", start+i, line)
		}
	}
	if res.Truncated {
		fmt.Fprintf(&b, "[Showing lines starting at %d of %d; pass offset/limit to read more.]\n", max(res.StartLine, 1), res.TotalLines)
	}
	return Output{Text: b.String()}, nil
}

func (r *Registry) globLocalFolder(ctx context.Context, f store.LocalFolder, root, pattern string) (string, error) {
	c, err := r.computerForFolder(f)
	if err != nil {
		return "", err
	}
	return c.Glob(ctx, device.SearchRequest{Root: root, Pattern: pattern})
}

func (r *Registry) grepLocalFolder(ctx context.Context, f store.LocalFolder, root, pattern, globFilter string) (string, error) {
	c, err := r.computerForFolder(f)
	if err != nil {
		return "", err
	}
	return c.Grep(ctx, device.SearchRequest{Root: root, Pattern: pattern, Glob: globFilter})
}
