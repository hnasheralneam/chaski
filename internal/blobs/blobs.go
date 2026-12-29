// Package blobs keeps file contents on disk by hash: images in conversations, and files as they were before an edit.
package blobs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	"chaski/internal/store"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxImagePixels = 50_000_000
	maxImageSide   = 1568
	maxImageBytes  = 1 << 20
	maxImageUpload = 16 << 20
)

// ErrNotImage is returned for data in no supported image format.
var ErrNotImage = errors.New("not a PNG, JPEG, GIF, or WebP image")

var hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Store struct {
	dir  string
	db   *store.Store
	urls dataURLs
	// files is shared by those who store files, and held alone while unused ones are deleted.
	files sync.RWMutex
}

func New(dir string, db *store.Store) *Store {
	return &Store{dir: dir, db: db}
}

func Hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s *Store) Put(ctx context.Context, data []byte, mime string) (string, error) {
	s.files.RLock()
	defer s.files.RUnlock()
	sha := Hash(data)
	path := filepath.Join(s.dir, sha)
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err != nil {
		tmp, err := os.CreateTemp(s.dir, "put-*")
		if err != nil {
			return "", err
		}
		defer os.Remove(tmp.Name())
		_, werr := tmp.Write(data)
		if err := errors.Join(werr, tmp.Close()); err != nil {
			return "", err
		}
		if err := os.Rename(tmp.Name(), path); err != nil {
			return "", err
		}
	}
	return sha, s.db.PutBlob(ctx, sha, mime, int64(len(data)), path)
}

func (s *Store) Read(sha string) ([]byte, error) {
	if !hashPattern.MatchString(sha) {
		return nil, fmt.Errorf("invalid blob hash %q", sha)
	}
	return os.ReadFile(filepath.Join(s.dir, sha))
}

// PutImage stores an image as a PNG or JPEG small enough for a model request.
func (s *Store) PutImage(ctx context.Context, data []byte, name string) (store.Attachment, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return store.Attachment{}, ErrNotImage
	}
	if cfg.Width*cfg.Height > maxImagePixels {
		return store.Attachment{}, fmt.Errorf("image is too large (%d x %d pixels)", cfg.Width, cfg.Height)
	}
	w, h, mime := cfg.Width, cfg.Height, "image/"+format
	turn := 1
	if format == "jpeg" {
		turn = orientation(data)
	}
	if turn != 1 || max(w, h) > maxImageSide || len(data) > maxImageBytes || (format != "png" && format != "jpeg") {
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return store.Attachment{}, fmt.Errorf("decode image: %w", err)
		}
		img = upright(shrink(img), turn)
		w, h = img.Bounds().Dx(), img.Bounds().Dy()
		if data, mime, err = encode(img); err != nil {
			return store.Attachment{}, err
		}
	}
	sha, err := s.Put(ctx, data, mime)
	return store.Attachment{SHA256: sha, Mime: mime, Name: name, Width: w, Height: h}, err
}

func shrink(img image.Image) image.Image {
	b := img.Bounds()
	side := max(b.Dx(), b.Dy())
	if side <= maxImageSide {
		return img
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(1, b.Dx()*maxImageSide/side), max(1, b.Dy()*maxImageSide/side)))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}

// encode prefers PNG, which keeps screenshots sharp, and falls back to JPEG for photos.
func encode(img image.Image) ([]byte, string, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, "", err
	}
	if buf.Len() <= maxImageBytes {
		return buf.Bytes(), "image/png", nil
	}
	flat := image.NewRGBA(img.Bounds())
	draw.Draw(flat, flat.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, img.Bounds().Min, draw.Over)
	for _, q := range []int{85, 70, 55, 40} {
		buf.Reset()
		if err := jpeg.Encode(&buf, flat, &jpeg.Options{Quality: q}); err != nil {
			return nil, "", err
		}
		if buf.Len() <= maxImageBytes {
			return buf.Bytes(), "image/jpeg", nil
		}
	}
	return nil, "", fmt.Errorf("image exceeds %d bytes after compression (%d bytes)", maxImageBytes, buf.Len())
}

// DataURL returns an image in the form model requests carry it. The images used most recently are kept encoded.
func (s *Store) DataURL(a store.Attachment) (string, error) {
	k := urlKey{a.SHA256, a.Mime}
	if url, ok := s.urls.get(k); ok {
		return url, nil
	}
	data, err := s.Read(a.SHA256)
	if err != nil {
		return "", err
	}
	url := "data:" + a.Mime + ";base64," + base64.StdEncoding.EncodeToString(data)
	s.urls.put(k, url)
	return url, nil
}

// Receive stores a file the user sent; see ReceiveFrom.
func (s *Store) Receive(ctx context.Context, data []byte, name string) (store.Attachment, error) {
	return s.ReceiveFrom(ctx, bytes.NewReader(data), name)
}

// ReceiveFrom stores a file the user sent. Images become part of the conversation and also keep the original upload on
// disk; anything else is saved under its own name in the uploads folder, where the agent can open it. Large files never
// have to fit in memory.
func (s *Store) ReceiveFrom(ctx context.Context, r io.Reader, name string) (store.Attachment, error) {
	name = filepath.Base(filepath.Clean("/" + name))
	if name == "/" || name == "." {
		name = "file"
	}
	if len(name) > 255 {
		return store.Attachment{}, errors.New("filename is too long (maximum 255 bytes)")
	}
	head, err := io.ReadAll(io.LimitReader(r, maxImageUpload+1))
	if err != nil {
		return store.Attachment{}, err
	}
	if len(head) == 0 {
		return store.Attachment{}, errors.New("the file is empty")
	}
	if len(head) <= maxImageUpload {
		img, err := s.PutImage(ctx, head, name)
		if !errors.Is(err, ErrNotImage) {
			if err != nil {
				return store.Attachment{}, err
			}
			// The picture is stored scaled down for the model; the upload itself stays as it arrived, so the agent can
			// open the file it is told about.
			if img.Path, err = s.saveOriginal(ctx, head, name); err != nil {
				return store.Attachment{}, err
			}
			return img, nil
		}
	}
	s.files.RLock()
	defer s.files.RUnlock()
	uploads := filepath.Dir(s.uploadDir(Hash(nil)))
	if err := os.MkdirAll(uploads, 0o700); err != nil {
		return store.Attachment{}, err
	}
	tmp, err := os.CreateTemp(uploads, ".receiving-*")
	if err != nil {
		return store.Attachment{}, err
	}
	defer os.Remove(tmp.Name())
	sum := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, sum), io.MultiReader(bytes.NewReader(head), r))
	if err := errors.Join(err, tmp.Close()); err != nil {
		return store.Attachment{}, err
	}
	sha, kind := hex.EncodeToString(sum.Sum(nil)), http.DetectContentType(head)
	path := filepath.Join(s.uploadDir(sha), name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return store.Attachment{}, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return store.Attachment{}, err
	}
	if err := s.db.PutBlob(ctx, sha, kind, size, path); err != nil {
		return store.Attachment{}, err
	}
	return store.Attachment{SHA256: sha, Mime: kind, Name: name, Path: path}, nil
}

// saveOriginal keeps an upload as it arrived, under the uploads folder, so that the path the agent is told about is a
// real file with its own name.
func (s *Store) saveOriginal(ctx context.Context, data []byte, name string) (string, error) {
	s.files.RLock()
	defer s.files.RUnlock()
	sha := Hash(data)
	path := filepath.Join(s.uploadDir(sha), name)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		tmp, err := os.CreateTemp(dir, ".receiving-*")
		if err != nil {
			return "", err
		}
		defer os.Remove(tmp.Name())
		_, werr := tmp.Write(data)
		if err := errors.Join(werr, tmp.Close()); err != nil {
			return "", err
		}
		if err := os.Rename(tmp.Name(), path); err != nil {
			return "", err
		}
	}
	return path, s.db.PutBlob(ctx, sha, http.DetectContentType(data), int64(len(data)), path)
}
