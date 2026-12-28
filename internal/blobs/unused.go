package blobs

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"

	"chaski/internal/store"
	"chaski/internal/wiki"
)

// DeleteUnused makes the removal of a session, a group's messages, or a personal wiki page also delete the images and
// uploads that nothing else mentions. Call it before the stores are shared.
func (s *Store) DeleteUnused(w *wiki.Manager) {
	drop := func(ctx context.Context, refs store.FileRefs) {
		if err := s.deleteUnused(ctx, w, refs); err != nil {
			log.Printf("delete unused files: %v", err)
		}
	}
	s.db.OnUnlinked(drop)
	w.OnDeleted(func(content string, modified time.Time) {
		refs := store.FileRefs{}
		for _, key := range store.FileKeys(content) {
			refs[key] = modified
		}
		drop(context.Background(), refs)
	})
}

// uploadDir is the folder of the uploads with a content hash, or a key of one.
func (s *Store) uploadDir(sha string) string {
	return filepath.Join(filepath.Dir(s.dir), "uploads", sha[:store.FileKeyLen])
}

func (s *Store) deleteUnused(ctx context.Context, w *wiki.Manager, refs store.FileRefs) error {
	if len(refs) == 0 {
		return nil
	}
	// Nothing is stored between the check and the removal, so a file that is sent again right now is written anew.
	s.files.Lock()
	defer s.files.Unlock()

	paths := map[string][]string{}
	entries, err := os.ReadDir(s.dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		if name := e.Name(); hashPattern.MatchString(name) {
			if key := name[:store.FileKeyLen]; !refs[key].IsZero() {
				paths[key] = append(paths[key], filepath.Join(s.dir, name))
			}
		}
	}
	stored := store.FileRefs{}
	for key, last := range refs {
		if _, err := os.Lstat(s.uploadDir(key)); err == nil {
			paths[key] = append(paths[key], s.uploadDir(key))
		}
		if len(paths[key]) > 0 {
			stored[key] = last
		}
	}
	if len(stored) == 0 {
		return nil
	}
	unused, err := s.db.UnusedFiles(ctx, stored)
	if err != nil || len(unused) == 0 {
		return err
	}
	inWiki, err := mentioned(w)
	if err != nil {
		return err // a page that cannot be read may mention any of them
	}
	var errs []error
	var gone []string
	for _, key := range unused {
		if inWiki[key] {
			continue
		}
		var failed error
		for _, p := range paths[key] {
			failed = errors.Join(failed, os.RemoveAll(p))
		}
		if failed == nil {
			gone = append(gone, key)
		}
		errs = append(errs, failed)
	}
	return errors.Join(append(errs, s.db.ForgetFiles(ctx, gone))...)
}

func mentioned(w *wiki.Manager) (map[string]bool, error) {
	pages, err := w.List()
	if err != nil {
		return nil, err
	}
	keys := map[string]bool{}
	for _, slug := range pages {
		body, err := w.Read(slug)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, k := range store.FileKeys(body) {
			keys[k] = true
		}
	}
	return keys, nil
}
