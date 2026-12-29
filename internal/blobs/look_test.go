package blobs

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestLookIgnoresOnlySmallChanges(t *testing.T) {
	screen := func(w, h int, marks ...image.Rectangle) *Look {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
		for _, m := range marks {
			draw.Draw(img, m, image.NewUniform(color.Black), image.Point{}, draw.Src)
		}
		l := LookOf(img)
		return &l
	}
	clock, pointer := image.Rect(1500, 5, 1540, 17), image.Rect(700, 400, 712, 420)
	menu, line := image.Rect(100, 30, 300, 330), image.Rect(200, 500, 600, 514)
	base := screen(1568, 980)
	if !base.Same(screen(1568, 980, clock, pointer)) {
		t.Error("a clock and the pointer are no change")
	}
	for name, l := range map[string]*Look{"menu": screen(1568, 980, menu), "line of text": screen(1568, 980, line), "size": screen(800, 600)} {
		if base.Same(l) {
			t.Errorf("%s: not noticed", name)
		}
	}
	screen(3, 2) // smaller than the grid
}
