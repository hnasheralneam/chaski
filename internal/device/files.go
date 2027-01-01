package device

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxDirEntries      = 500
	maxReadDiskBytes   = 16 << 20
	maxReadOutputBytes = 512 << 10
	maxGlobMatches     = 1000
	maxGlobVisited     = 50_000
	maxGrepFileBytes   = 4 << 20
	maxGrepOutputBytes = 256 << 10
	maxGrepLineChars   = 500
)

// FolderPickResult is returned by a connected computer's native folder dialog.
type FolderPickResult struct {
	Path      string `json:"path,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

// DirEntry describes one file or subfolder inside a directory on a connected computer.
type DirEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"is_dir,omitempty"`
	Size  int64  `json:"size,omitempty"`
}

// DirListing is the contents of a directory on a connected computer.
type DirListing struct {
	Path      string     `json:"path"`
	Parent    string     `json:"parent"`
	Entries   []DirEntry `json:"entries"`
	Truncated bool       `json:"truncated,omitempty"`
}

// FileReadRequest requests lines from a file on a connected computer.
type FileReadRequest struct {
	Path   string `json:"path"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// FileReadResult holds the result of reading a file on a connected computer.
type FileReadResult struct {
	Path       string `json:"path"`
	Text       string `json:"text,omitempty"`
	Size       int64  `json:"size"`
	StartLine  int    `json:"start_line,omitempty"`
	TotalLines int    `json:"total_lines,omitempty"`
	Binary     bool   `json:"binary,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// SearchRequest holds glob or grep parameters sent to a connected computer.
type SearchRequest struct {
	Root    string `json:"root"`
	Pattern string `json:"pattern"`
	Glob    string `json:"glob,omitempty"`
}

// IsWindowsPath reports whether p uses a Windows drive letter or UNC prefix.
func IsWindowsPath(p string) bool {
	if strings.HasPrefix(p, `\\`) {
		return true
	}
	return len(p) >= 3 && isASCIIAlpha(p[0]) && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// IsAbsPath reports whether p is an absolute path on either Unix or Windows.
func IsAbsPath(p string) bool {
	p = strings.TrimSpace(p)
	return strings.HasPrefix(p, "/") || IsWindowsPath(p)
}

func normalizeSlashPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	// Collapse duplicate slashes except a leading "//" for UNC paths.
	unc := strings.HasPrefix(p, "//")
	for strings.Contains(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	if unc {
		p = "/" + p
	}
	if len(p) > 1 && !(len(p) == 3 && isASCIIAlpha(p[0]) && p[1] == ':' && p[2] == '/') {
		p = strings.TrimRight(p, "/")
	}
	return p
}

// CleanRemotePath cleans a Unix or Windows path string without depending on the server's OS.
func CleanRemotePath(p string) string {
	p = strings.TrimSpace(p)
	if IsWindowsPath(p) {
		norm := normalizeSlashPath(p)
		if len(norm) == 2 && isASCIIAlpha(norm[0]) && norm[1] == ':' {
			norm += "/"
		}
		return strings.ReplaceAll(norm, "/", `\`)
	}
	if strings.HasPrefix(p, "/") {
		return normalizeSlashPath(p)
	}
	return p
}

// WithinFolder reports whether target equals root or lies beneath root, handling both Unix and Windows paths.
func WithinFolder(root, target string) bool {
	if root == "" || target == "" {
		return false
	}
	nr := normalizeSlashPath(root)
	nt := normalizeSlashPath(target)
	if IsWindowsPath(root) || IsWindowsPath(target) {
		nr = strings.ToLower(nr)
		nt = strings.ToLower(nt)
	}
	if nr == nt {
		return true
	}
	if strings.HasSuffix(nr, "/") {
		return strings.HasPrefix(nt, nr)
	}
	return strings.HasPrefix(nt, nr+"/")
}

// JoinRemotePath joins a relative path onto a Unix or Windows folder root.
func JoinRemotePath(root, rel string) string {
	if IsAbsPath(rel) {
		return rel
	}
	if IsWindowsPath(root) {
		sep := `\`
		r := strings.TrimRight(root, `\/`)
		sub := strings.ReplaceAll(strings.TrimLeft(rel, `\/`), "/", `\`)
		if sub == "" {
			return r
		}
		return r + sep + sub
	}
	r := strings.TrimRight(root, "/")
	sub := strings.TrimLeft(strings.ReplaceAll(rel, `\`, "/"), "/")
	if r == "" {
		return "/" + sub
	}
	if sub == "" {
		return r
	}
	return r + "/" + sub
}

// IsWithinLocal reports whether target is equal to or inside root on the local filesystem after resolving symlinks.
func IsWithinLocal(root, target string) bool {
	if root == "" || target == "" {
		return false
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	realRoot := evalSymlinksOrClean(absRoot)
	realTarget := evalSymlinksOrClean(absTarget)
	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func evalSymlinksOrClean(p string) string {
	p = filepath.Clean(p)
	cur := p
	var tail []string
	for {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				real = filepath.Join(real, tail[i])
			}
			return filepath.Clean(real)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

// ListDir returns the sorted contents of a local directory (directories first).
func ListDir(path string) (DirListing, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return DirListing{}, err
	}
	abs = filepath.Clean(abs)
	raw, err := os.ReadDir(abs)
	if err != nil {
		return DirListing{}, err
	}
	entries := make([]DirEntry, 0, len(raw))
	for _, e := range raw {
		entry := DirEntry{
			Name:  e.Name(),
			Path:  filepath.Join(abs, e.Name()),
			IsDir: e.IsDir(),
		}
		if !entry.IsDir {
			if info, err := e.Info(); err == nil {
				entry.Size = info.Size()
				entry.IsDir = info.IsDir()
			}
		}
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, func(a, b DirEntry) int {
		if a.IsDir != b.IsDir {
			if a.IsDir {
				return -1
			}
			return 1
		}
		al, bl := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if al < bl {
			return -1
		}
		if al > bl {
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	truncated := false
	if len(entries) > maxDirEntries {
		entries = entries[:maxDirEntries]
		truncated = true
	}
	return DirListing{
		Path:      abs,
		Parent:    filepath.Dir(abs),
		Entries:   entries,
		Truncated: truncated,
	}, nil
}

// ReadFile reads text lines from a local regular file with 1-based offset and limit.
func ReadFile(req FileReadRequest) (FileReadResult, error) {
	abs, err := filepath.Abs(req.Path)
	if err != nil {
		return FileReadResult{}, err
	}
	abs = filepath.Clean(abs)
	info, err := os.Stat(abs)
	if err != nil {
		return FileReadResult{}, err
	}
	if info.IsDir() {
		return FileReadResult{}, fmt.Errorf("%s is a directory; use glob to list files", abs)
	}
	if !info.Mode().IsRegular() {
		return FileReadResult{}, fmt.Errorf("%s is not a regular file", abs)
	}
	if info.Size() > maxReadDiskBytes {
		return FileReadResult{}, fmt.Errorf("%s is too large (%d MB)", abs, info.Size()>>20)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return FileReadResult{}, err
	}
	res := FileReadResult{Path: abs, Size: info.Size()}
	if bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
		res.Binary = true
		return res, nil
	}
	lines := strings.Split(string(data), "\n")
	res.TotalLines = len(lines)
	start := max(req.Offset, 1)
	if start > len(lines) {
		res.StartLine = start
		return res, nil
	}
	end := len(lines)
	if req.Limit > 0 {
		end = min(end, start-1+req.Limit)
	}
	var b strings.Builder
	for i := start - 1; i < end; i++ {
		line := strings.ToValidUTF8(lines[i], "\uFFFD")
		need := len(line) + 1
		if b.Len() > 0 && b.Len()+need > maxReadOutputBytes {
			res.Truncated = true
			break
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		if len(line) > maxReadOutputBytes {
			b.WriteString(line[:maxReadOutputBytes])
			res.Truncated = true
			break
		}
		b.WriteString(line)
	}
	if end < len(lines) {
		res.Truncated = true
	}
	res.StartLine = start
	res.Text = b.String()
	return res, nil
}

// Glob finds files under req.Root matching req.Pattern, skipping .git and node_modules.
func Glob(ctx context.Context, req SearchRequest) (string, error) {
	root, err := filepath.Abs(req.Root)
	if err != nil {
		return "", err
	}
	root = filepath.Clean(root)
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", root)
	}
	match, err := compileGlob(req.Pattern)
	if err != nil {
		return "", err
	}
	var matches []string
	visited := 0
	truncated := ""
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil
		}
		if visited++; visited > maxGlobVisited {
			truncated = fmt.Sprintf("[search stopped after visiting %d entries; narrow the path or pattern]", maxGlobVisited)
			return filepath.SkipAll
		}
		if d.IsDir() {
			if name := d.Name(); p != root && (name == ".git" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if rel, err := filepath.Rel(root, p); err == nil && match(filepath.ToSlash(rel)) {
			if len(matches) >= maxGlobMatches {
				truncated = fmt.Sprintf("[results truncated at %d matches; narrow the path or pattern]", maxGlobMatches)
				return filepath.SkipAll
			}
			matches = append(matches, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(matches) == 0 {
		if truncated != "" {
			return truncated, nil
		}
		return "(no matches)", nil
	}
	if truncated != "" {
		return strings.Join(matches, "\n") + "\n" + truncated, nil
	}
	return strings.Join(matches, "\n"), nil
}

// Grep searches text files under req.Root with a Go regexp, skipping .git, node_modules, and binary files.
func Grep(ctx context.Context, req SearchRequest) (string, error) {
	if req.Pattern == "" {
		return "", errors.New("pattern is required")
	}
	re, err := regexp.Compile(req.Pattern)
	if err != nil {
		return "", fmt.Errorf("invalid regex %q: %w", req.Pattern, err)
	}
	var matchGlob func(string) bool
	if req.Glob != "" {
		matchGlob, err = compileGlob(req.Glob)
		if err != nil {
			return "", err
		}
	}
	root, err := filepath.Abs(req.Root)
	if err != nil {
		return "", err
	}
	root = filepath.Clean(root)
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	truncated := false
	visited := 0
	scanFile := func(p string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		head := make([]byte, 4096)
		n, err := f.Read(head)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil
		}
		if bytes.IndexByte(head[:n], 0) >= 0 {
			return nil
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil
		}
		display := p
		if info.IsDir() {
			if rel, err := filepath.Rel(root, p); err == nil {
				display = filepath.ToSlash(rel)
			}
		}
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 64<<10), 1<<20)
		lineNo := 0
		for scanner.Scan() {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lineNo++
			line := scanner.Text()
			if !re.MatchString(line) {
				continue
			}
			line = strings.ToValidUTF8(line, "\uFFFD")
			if len(line) > maxGrepLineChars {
				line = line[:maxGrepLineChars] + "…"
			}
			entry := fmt.Sprintf("%s:%d:%s\n", display, lineNo, line)
			if b.Len()+len(entry) > maxGrepOutputBytes {
				truncated = true
				return filepath.SkipAll
			}
			b.WriteString(entry)
		}
		return nil
	}
	if !info.IsDir() {
		if err := scanFile(root); err != nil && !errors.Is(err, filepath.SkipAll) {
			return "", err
		}
	} else {
		err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return nil
			}
			if visited++; visited > maxGlobVisited {
				truncated = true
				return filepath.SkipAll
			}
			if d.IsDir() {
				if name := d.Name(); p != root && (name == ".git" || name == "node_modules") {
					return filepath.SkipDir
				}
				return nil
			}
			if matchGlob != nil {
				rel, err := filepath.Rel(root, p)
				if err != nil || !matchGlob(filepath.ToSlash(rel)) {
					return nil
				}
			}
			fi, err := d.Info()
			if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxGrepFileBytes {
				return nil
			}
			return scanFile(p)
		})
		if err != nil && !errors.Is(err, filepath.SkipAll) {
			return "", err
		}
	}
	if b.Len() == 0 {
		if truncated {
			return "[search stopped after reaching limit; narrow the path or pattern]", nil
		}
		return "(no matches)", nil
	}
	if truncated {
		b.WriteString("[results truncated; narrow the path or pattern]\n")
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

// compileGlob supports *, ?, [a-z], {a,b}, and ** for any number of folders.
// A pattern without a slash matches file names in every folder.
func compileGlob(pattern string) (func(rel string) bool, error) {
	pattern = strings.TrimPrefix(strings.ReplaceAll(pattern, `\`, "/"), "./")
	var re strings.Builder
	re.WriteString("^")
	if !strings.Contains(pattern, "/") {
		re.WriteString("(?:.*/)?")
	}
	depth := 0
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; {
		case strings.HasPrefix(pattern[i:], "**/"):
			re.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(pattern[i:], "**"):
			re.WriteString(".*")
			i++
		case c == '*':
			re.WriteString("[^/]*")
		case c == '?':
			re.WriteString("[^/]")
		case c == '[':
			end := strings.IndexByte(pattern[i+1:], ']')
			if end < 1 {
				return nil, fmt.Errorf("invalid glob pattern %q: [ is not closed", pattern)
			}
			set := pattern[i+1 : i+1+end]
			if set[0] == '!' {
				set = "^" + set[1:]
			}
			re.WriteString("[" + strings.ReplaceAll(set, `\`, `\\`) + "]")
			i += end + 1
		case c == '{':
			depth++
			re.WriteString("(?:")
		case c == '}' && depth > 0:
			depth--
			re.WriteString(")")
		case c == ',' && depth > 0:
			re.WriteString("|")
		default:
			_, size := utf8.DecodeRuneInString(pattern[i:])
			re.WriteString(regexp.QuoteMeta(pattern[i : i+size]))
			i += size - 1
		}
	}
	re.WriteString("$")
	compiled, err := regexp.Compile(re.String())
	if err != nil {
		return nil, fmt.Errorf("invalid glob pattern %q", pattern)
	}
	return compiled.MatchString, nil
}
