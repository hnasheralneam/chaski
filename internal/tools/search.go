package tools

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

func runGlob(ctx context.Context, workspace, pattern, base string) (string, error) {
	root := workspace
	if base != "" {
		root = resolvePath(workspace, base)
	}
	if info, err := os.Stat(root); err != nil {
		return "", explainMissingFile(root, err)
	} else if !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", root)
	}
	match, err := compileGlob(pattern)
	if err != nil {
		return "", err
	}
	const (
		maxGlobMatches = 2000
		maxGlobVisited = 100_000
	)
	var matches []string
	visited := 0
	truncated := ""
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil // an unreadable folder does not hide the rest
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

// compileGlob supports *, ?, [a-z], {a,b}, and ** for any number of folders. A pattern without a slash matches file
// names in every folder.
func compileGlob(pattern string) (func(rel string) bool, error) {
	pattern = strings.TrimPrefix(pattern, "./")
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
			// A byte at a time would split characters outside ASCII.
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
	out, problems := &tailBuffer{limit: maxCommandOutput}, &tailBuffer{limit: maxErrorText}
	cmd.Stdout, cmd.Stderr = out, problems
	err := cmd.Run()
	found := out.String()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
		return "(no matches)", nil
	}
	if err != nil && (found == "" || ctx.Err() != nil) {
		return "", fmt.Errorf("rg: %w (%s)", err, strings.TrimSpace(problems.String()))
	}
	if err != nil {
		// Some files could not be read; what was found still counts.
		found += "[" + strings.TrimSpace(problems.String()) + "]"
	}
	return found, nil
}
