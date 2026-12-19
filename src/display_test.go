package main

import (
	"image"
	"image/color"
	"testing"
)

func gradient(w, h int) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetGray(x, y, color.Gray{uint8(y*w + x)})
		}
	}
	return img
}

func TestPaintHonoursStrideDepthAndFlip(t *testing.T) {
	const w, h, stride = 4, 3, 8
	img := gradient(w, h)
	cases := []struct {
		name   string
		bpp    int
		rot180 bool
	}{{"gray", 1, false}, {"gray flipped", 1, true}, {"32bpp", 4, false}, {"32bpp flipped", 4, true}}
	for _, c := range cases {
		d := &fbDisplay{w: w, h: h, stride: stride * c.bpp, bpp: c.bpp, rot180: c.rot180, mem: make([]byte, stride*c.bpp*h)}
		for i := range d.mem {
			d.mem[i] = 0xAA // padding must stay untouched
		}
		d.paint(img)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				sx, sy := x, y
				if c.rot180 {
					sx, sy = w-1-x, h-1-y
				}
				want := img.GrayAt(sx, sy).Y
				o := y*d.stride + x*c.bpp
				if d.mem[o] != want {
					t.Fatalf("%s: pixel %d,%d = %d, want %d", c.name, x, y, d.mem[o], want)
				}
				if c.bpp == 4 && (d.mem[o+1] != want || d.mem[o+2] != want || d.mem[o+3] != 0xff) {
					t.Fatalf("%s: pixel %d,%d is not opaque gray", c.name, x, y)
				}
			}
			for p := w * c.bpp; p < d.stride; p++ {
				if d.mem[y*d.stride+p] != 0xAA {
					t.Fatalf("%s: row %d padding was overwritten", c.name, y)
				}
			}
		}
	}
}

func TestTestPatternHasBlackAndWhite(t *testing.T) {
	img := testPattern(1072, 1448)
	if img.GrayAt(10, 10).Y != 0 || img.GrayAt(10, 1440).Y != 255 {
		t.Fatal("pattern should have a black top bar and a white bottom")
	}
}
