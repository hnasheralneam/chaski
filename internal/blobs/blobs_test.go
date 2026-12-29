package blobs

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chaski/internal/store/storetest"
)

var (
	red  = color.RGBA{200, 0, 0, 255}
	blue = color.RGBA{0, 0, 200, 255}
)

// photo is a JPEG with a red left half and a blue right half, stored with an Exif orientation.
func photo(t *testing.T, w, h, turn int, order binary.ByteOrder) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(blue), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, w/2, h), image.NewUniform(red), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	tiff := make([]byte, 8+2+12+4)
	copy(tiff, map[bool]string{true: "MM", false: "II"}[order == binary.BigEndian])
	order.PutUint16(tiff[2:], 42)
	order.PutUint32(tiff[4:], 8)
	order.PutUint16(tiff[8:], 1)
	order.PutUint16(tiff[10:], orientationTag)
	order.PutUint16(tiff[12:], 3)
	order.PutUint32(tiff[14:], 1)
	order.PutUint16(tiff[18:], uint16(turn))
	exif := append([]byte("Exif\x00\x00"), tiff...)
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(out[4:], uint16(len(exif)+2))
	return append(append(out, exif...), buf.Bytes()[2:]...)
}

func TestPhotosStandUpright(t *testing.T) {
	s := New(t.TempDir(), storetest.New(t))
	isRed := func(c color.Color) bool { r, _, b, _ := c.RGBA(); return r > b }
	// Where the stored left half ends up: x and y as a share of the upright picture.
	for turn, at := range map[int][2]float64{1: {.1, .5}, 2: {.9, .5}, 3: {.9, .5}, 4: {.1, .5}, 5: {.5, .1}, 6: {.5, .1}, 7: {.5, .9}, 8: {.5, .9}} {
		for _, order := range []binary.ByteOrder{binary.BigEndian, binary.LittleEndian} {
			at := at
			img, err := s.PutImage(context.Background(), photo(t, 80, 40, turn, order), "p.jpg")
			if err != nil {
				t.Fatal(err)
			}
			w, h := 80, 40
			if turn >= 5 {
				w, h = 40, 80
			}
			data, _ := s.Read(img.SHA256)
			got, _, err := image.Decode(bytes.NewReader(data))
			if err != nil || img.Width != w || img.Height != h || got.Bounds().Dx() != w {
				t.Fatalf("turn %d: %+v %v", turn, img, err)
			}
			x, y := int(at[0]*float64(w)), int(at[1]*float64(h))
			if !isRed(got.At(x, y)) || isRed(got.At(w-1-x, h-1-y)) {
				t.Errorf("turn %d (%v): the picture is not upright", turn, order)
			}
		}
	}
}

func TestDamagedExifIsIgnored(t *testing.T) {
	whole := photo(t, 16, 8, 6, binary.LittleEndian)
	for n := range 60 {
		orientation(whole[:n]) // must not panic
	}
	for i := 2; i < 40; i++ {
		broken := bytes.Clone(whole)
		broken[i] = 0xFF
		orientation(broken)
	}
}

// A picture the user sent stays on disk as it arrived, so the path the agent is told about is a file it can open.
func TestSentImagesStayOnDisk(t *testing.T) {
	dir := t.TempDir()
	s := New(filepath.Join(dir, ".chaski", "blobs"), storetest.New(t))
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 20)))
	at, err := s.Receive(context.Background(), buf.Bytes(), "photo.png")
	if err != nil || at.Path == "" || filepath.Base(at.Path) != "photo.png" {
		t.Fatalf("%+v %v", at, err)
	}
	if got, err := os.ReadFile(at.Path); err != nil || !bytes.Equal(got, buf.Bytes()) {
		t.Fatalf("%s: %v", at.Path, err)
	}
	if at.Width != 40 || at.Height != 20 {
		t.Fatalf("the picture is still shown to the model: %+v", at)
	}
}

func TestImagesAreMadeToFit(t *testing.T) {
	s := New(t.TempDir(), storetest.New(t))
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4000, 10)))
	img, err := s.PutImage(context.Background(), buf.Bytes(), "wide.png")
	if err != nil || img.Width != maxImageSide || img.Height != 3 {
		t.Fatalf("%+v %v", img, err)
	}
	url, err := s.DataURL(img)
	if err != nil || !strings.HasPrefix(url, "data:image/png;base64,") {
		t.Fatalf("%.40s %v", url, err)
	}
	if _, err := base64.StdEncoding.DecodeString(url[len("data:image/png;base64,"):]); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutImage(context.Background(), []byte("hello"), "x"); !errors.Is(err, ErrNotImage) {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.Read("../../etc/passwd"); err == nil {
		t.Fatal("only hashes may be read")
	}
}
