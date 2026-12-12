package vm

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestRunBox(t *testing.T) {
	screen := func(r ...image.Rectangle) image.Image {
		m := image.NewRGBA(image.Rect(0, 0, 1280, 800))
		draw.Draw(m, m.Bounds(), image.NewUniform(color.RGBA{20, 60, 120, 255}), image.Point{}, draw.Src)
		for _, r := range r {
			draw.Draw(m, r, image.White, image.Point{}, draw.Src)
		}
		return m
	}
	desk, icon := screen(), image.Rect(700, 755, 740, 795)
	for name, c := range map[string]struct {
		now  image.Image
		want bool
	}{
		"no change":      {desk, false},
		"run":            {screen(image.Rect(10, 540, 410, 745), icon), true},
		"Win10 start":    {screen(image.Rect(0, 150, 650, 760)), false},
		"Win11 start":    {screen(image.Rect(320, 60, 960, 740)), false},
		"lock screen":    {screen(image.Rect(0, 0, 1280, 800)), false},
		"notification":   {screen(image.Rect(900, 600, 1270, 740)), false},
		"new resolution": {image.NewRGBA(image.Rect(0, 0, 800, 600)), false},
	} {
		if got := runBox(desk, c.now); got != c.want {
			t.Error(name, got)
		}
	}
	if differ(desk, screen(image.Rect(1200, 770, 1230, 780))) > .005 || differ(desk, screen(image.Rect(0, 0, 1280, 400))) < .4 {
		t.Error("differ")
	}
}
