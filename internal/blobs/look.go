package blobs

import (
	"bytes"
	"fmt"
	"image"

	"chaski/internal/store"
)

const (
	lookCols, lookRows = 64, 40
	// cellDiff is the difference in a cell's average color, of 255, from which people would see a change in it.
	cellDiff = 6
	// smallChange is how many cells may differ in two images that look the same: enough for a clock, the pointer, and
	// a text cursor, but not for a menu that opened.
	smallChange = 10
)

// Look is an image reduced to the average color of each cell of a grid.
type Look struct {
	width, height int
	cells         [lookRows * lookCols][3]uint8
}

// Same reports whether two images differ in no more than a few small places.
func (l *Look) Same(o *Look) bool {
	if l.width != o.width || l.height != o.height {
		return false
	}
	changed := 0
	for i := range l.cells {
		for c := range 3 {
			if d := int(l.cells[i][c]) - int(o.cells[i][c]); d >= cellDiff || d <= -cellDiff {
				changed++
				break
			}
		}
		if changed > smallChange {
			return false
		}
	}
	return true
}

// Look reads a stored image.
func (s *Store) Look(a store.Attachment) (Look, error) {
	data, err := s.Read(a.SHA256)
	if err != nil {
		return Look{}, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Look{}, fmt.Errorf("decode image: %w", err)
	}
	return LookOf(img), nil
}

// LookOf reduces an image to its look.
func LookOf(img image.Image) Look {
	b := img.Bounds()
	l := Look{width: b.Dx(), height: b.Dy()}
	step := max(1, min(b.Dx()/(lookCols*8), b.Dy()/(lookRows*8))) // at least 8 samples across each cell
	var sums [lookRows * lookCols][4]uint64
	for y := 0; y < b.Dy(); y += step {
		row := y * lookRows / b.Dy() * lookCols
		for x := 0; x < b.Dx(); x += step {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			s := &sums[row+x*lookCols/b.Dx()]
			s[0] += uint64(r >> 8)
			s[1] += uint64(g >> 8)
			s[2] += uint64(bl >> 8)
			s[3]++
		}
	}
	for i, s := range sums {
		for c := range 3 {
			if s[3] > 0 {
				l.cells[i][c] = uint8(s[c] / s[3])
			}
		}
	}
	return l
}
