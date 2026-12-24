package tools

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var imageName = regexp.MustCompile(`(?i)\.(?:png|jpe?g|gif|webp|svg)$`)

// maxImageWalk bounds the search for a misnamed image in a very large folder.
const maxImageWalk = 50_000

// NearImage looks in root for the image that a path with no file behind it most likely means: one with the same name
// whose folders agree best with the path. When several fit equally well, match is empty and all of them are returned.
func NearImage(root, path string) (match string, similar []string) {
	if !imageName.MatchString(path) {
		return "", nil
	}
	want := pathParts(path)
	best, seen := 0, 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if seen++; seen > maxImageWalk {
			return filepath.SkipAll
		}
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if name := d.Name(); p != root && (strings.HasPrefix(name, ".") || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.EqualFold(d.Name(), want[len(want)-1]) {
			return nil
		}
		switch score := commonEnd(want, pathParts(p)); {
		case score > best:
			best, similar = score, []string{p}
		case score == best:
			similar = append(similar, p)
		}
		return nil
	})
	if len(similar) == 1 {
		return similar[0], nil
	}
	return "", similar
}

func pathParts(path string) []string {
	return strings.Split(filepath.ToSlash(filepath.Clean(path)), "/")
}

// commonEnd counts the path elements that two paths share, from the file name up.
func commonEnd(a, b []string) (n int) {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Reverse(a)
	slices.Reverse(b)
	for n < len(a) && n < len(b) && strings.EqualFold(a[n], b[n]) {
		n++
	}
	return n
}

// Within reports whether path is dir or lies below it, going by the names alone.
func Within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}
