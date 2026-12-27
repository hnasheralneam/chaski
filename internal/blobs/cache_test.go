package blobs

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"chaski/internal/store"
)

func picture(i int) string { return fmt.Sprintf("picture %d", i) }

func wantURL(i int) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte(picture(i)))
}

// writeImages stores n distinct images as plain files of the store and returns them as attachments.
func writeImages(t *testing.T, s *Store, n int) []store.Attachment {
	t.Helper()
	imgs := make([]store.Attachment, n)
	for i := range n {
		data := []byte(picture(i))
		if err := os.WriteFile(filepath.Join(s.dir, Hash(data)), data, 0o600); err != nil {
			t.Fatal(err)
		}
		imgs[i] = store.Attachment{SHA256: Hash(data), Mime: "image/png"}
	}
	return imgs
}

// TestImagesAreEncodedOnce checks that an image is read and encoded once, that the 33rd image drops the one used
// longest ago, and that using an image again keeps it.
func TestImagesAreEncodedOnce(t *testing.T) {
	s := New(t.TempDir(), nil) // encoding needs no database
	imgs := writeImages(t, s, maxDataURLs+2)
	expect := func(i int) {
		t.Helper()
		if got, err := s.DataURL(imgs[i]); err != nil || got != wantURL(i) {
			t.Errorf("image %d: %q, %v; want %q", i, got, err, wantURL(i))
		}
	}
	// Without its file, an image comes from the cache or not at all.
	unlink := func(i int) {
		t.Helper()
		if err := os.Remove(filepath.Join(s.dir, imgs[i].SHA256)); err != nil {
			t.Fatal(err)
		}
	}
	expectGone := func(i int) {
		t.Helper()
		if _, err := s.DataURL(imgs[i]); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("image %d: err = %v, want a missing file because its entry was dropped", i, err)
		}
	}

	expect(0)
	unlink(0)
	expect(0)
	for i := 1; i <= maxDataURLs; i++ {
		expect(i)
	}
	expectGone(0)

	unlink(1)
	expect(1) // used again, so it is no longer the oldest
	unlink(2)
	expect(maxDataURLs + 1)
	expectGone(2)
	expect(1)
}

// TestImagesAreEncodedConcurrently checks that goroutines sharing the store each get the right URL while the cache
// turns over.
func TestImagesAreEncodedConcurrently(t *testing.T) {
	s := New(t.TempDir(), nil)
	imgs := writeImages(t, s, maxDataURLs+1)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 20 {
				for i, img := range imgs {
					if got, err := s.DataURL(img); err != nil || got != wantURL(i) {
						t.Errorf("image %d: %q, %v", i, got, err)
						return
					}
				}
			}
		})
	}
	wg.Wait()
}
