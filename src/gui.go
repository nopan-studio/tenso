package main

import (
	"bufio"
	"bytes"
	"embed"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

//go:embed assets/*.png assets/*.txt
var assetFS embed.FS

// ---------- images ----------

var imgCache = map[string]*image.Gray{}

func asset(name string) *image.Gray {
	if g, ok := imgCache[name]; ok {
		return g
	}
	b, err := assetFS.ReadFile("assets/" + name + ".png")
	if err != nil {
		log.Fatalf("missing asset %s", name)
	}
	im, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		log.Fatalf("bad asset %s: %v", name, err)
	}
	g := image.NewGray(im.Bounds())
	draw.Draw(g, g.Bounds(), im, im.Bounds().Min, draw.Src)
	imgCache[name] = g
	return g
}

// scaleGray resamples with area averaging (good for the downscales we need).
func scaleGray(src *image.Gray, w, h int) *image.Gray {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if w == sw && h == sh {
		return src
	}
	dst := image.NewGray(image.Rect(0, 0, w, h))
	fx, fy := float64(sw)/float64(w), float64(sh)/float64(h)
	for y := 0; y < h; y++ {
		y0, y1 := float64(y)*fy, float64(y+1)*fy
		for x := 0; x < w; x++ {
			x0, x1 := float64(x)*fx, float64(x+1)*fx
			var sum, wt float64
			for yy := int(y0); yy < sh && float64(yy) < y1; yy++ {
				wy := min64(y1, float64(yy+1)) - max64(y0, float64(yy))
				for xx := int(x0); xx < sw && float64(xx) < x1; xx++ {
					wx := min64(x1, float64(xx+1)) - max64(x0, float64(xx))
					wgt := wx * wy
					sum += float64(src.GrayAt(xx, yy).Y) * wgt
					wt += wgt
				}
			}
			if wt > 0 {
				dst.SetGray(x, y, color.Gray{uint8(sum/wt + .5)})
			}
		}
	}
	return dst
}

func min64(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
func max64(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// ---------- layout (design units: 1072 wide) ----------

type rect struct{ x0, y0, x1, y1 int }

func (r rect) has(x, y int) bool { return x >= r.x0 && x < r.x1 && y >= r.y0 && y < r.y1 }

type screen struct {
	W, H int
	s    float64
}

func (sc screen) px(v int) int { return int(float64(v)*sc.s + .5) }

func (sc screen) blit(dst *image.Gray, name string, cx, y int) { // centered horizontally at design y
	a := asset(name)
	w, h := sc.px(a.Bounds().Dx()), sc.px(a.Bounds().Dy())
	img := scaleGray(a, w, h)
	x := (sc.W - w) / 2
	if cx >= 0 {
		x = sc.px(cx)
	}
	draw.Draw(dst, image.Rect(x, sc.px(y), x+w, sc.px(y)+h), img, image.Point{}, draw.Src)
}

// text via monospace atlas (ASCII); returns nothing, draws centered, shrinks to maxW design px
func (sc screen) text(dst *image.Gray, atlas, str string, y, maxW, track int) {
	at := asset(atlas)
	const cols, rows = 19, 5
	cw, ch := at.Bounds().Dx()/cols, at.Bounds().Dy()/rows
	n := len(str)
	if n == 0 {
		return
	}
	tw := n*cw + (n-1)*track
	tmp := image.NewGray(image.Rect(0, 0, tw, ch))
	draw.Draw(tmp, tmp.Bounds(), &image.Uniform{color.Gray{255}}, image.Point{}, draw.Src)
	for i := 0; i < n; i++ {
		c := int(str[i]) - 32
		if c < 0 || c > 94 {
			c = '?' - 32
		}
		sr := image.Rect((c%cols)*cw, (c/cols)*ch, (c%cols)*cw+cw, (c/cols)*ch+ch)
		draw.Draw(tmp, image.Rect(i*(cw+track), 0, i*(cw+track)+cw, ch), at, sr.Min, draw.Src)
	}
	f := 1.0
	if tw > maxW {
		f = float64(maxW) / float64(tw)
	}
	w, h := sc.px(int(float64(tw)*f)), sc.px(int(float64(ch)*f))
	img := scaleGray(tmp, w, h)
	x := (sc.W - w) / 2
	draw.Draw(dst, image.Rect(x, sc.px(y), x+w, sc.px(y)+h), img, image.Point{}, draw.Src)
}

// ---------- touch ----------

type tap struct{ rx, ry int32 } // raw device coordinates + range kept separately

type touchDev struct {
	f                      *os.File
	minX, maxX, minY, maxY int32
	mt                     bool
}

const (
	absX, absY     = 0x00, 0x01
	absMTX, absMTY = 0x35, 0x36
	absMTID        = 0x39
	btnTouch       = 0x14a
)

func ioctlAbs(fd uintptr, abs uint) (min, max int32, ok bool) {
	var b [6]int32
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(0x80184540+abs), uintptr(unsafe.Pointer(&b[0])))
	return b[1], b[2], e == 0 && b[2] > b[1]
}

func openTouch() []*touchDev {
	var out []*touchDev
	for i := 0; i < 16; i++ {
		f, err := os.Open(fmt.Sprintf("/dev/input/event%d", i))
		if err != nil {
			continue
		}
		d := &touchDev{f: f}
		var ok1, ok2 bool
		if d.minX, d.maxX, ok1 = ioctlAbs(f.Fd(), absMTX); ok1 {
			d.minY, d.maxY, ok2 = ioctlAbs(f.Fd(), absMTY)
			d.mt = true
		} else if d.minX, d.maxX, ok1 = ioctlAbs(f.Fd(), absX); ok1 {
			d.minY, d.maxY, ok2 = ioctlAbs(f.Fd(), absY)
		}
		if ok1 && ok2 {
			// exclusive grab so the Kindle framework does not also react to our taps
			one := int32(1)
			if e := ioctl(f.Fd(), 0x40044590, unsafe.Pointer(&one)); e != 0 {
				log.Printf("EVIOCGRAB event%d: %v (continuing)", i, e)
			}
			log.Printf("touch device event%d: X %d..%d Y %d..%d mt=%v", i, d.minX, d.maxX, d.minY, d.maxY, d.mt)
			out = append(out, d)
		} else {
			f.Close()
		}
	}
	return out
}

type rawTap struct {
	x, y int32
	dev  *touchDev
}

func (d *touchDev) loop(ch chan<- rawTap) {
	tv := int(unsafe.Sizeof(syscall.Timeval{}))
	buf := make([]byte, tv+8)
	var x, y int32
	down, moved := false, false
	for {
		if _, err := d.f.Read(buf); err != nil {
			return
		}
		typ := binary.LittleEndian.Uint16(buf[tv:])
		code := binary.LittleEndian.Uint16(buf[tv+2:])
		val := int32(binary.LittleEndian.Uint32(buf[tv+4:]))
		switch {
		case typ == 3 && ((d.mt && code == absMTX) || (!d.mt && code == absX)):
			x, moved = val, true
		case typ == 3 && ((d.mt && code == absMTY) || (!d.mt && code == absY)):
			y, moved = val, true
		case typ == 3 && code == absMTID:
			if val >= 0 {
				down = true
			} else if down && moved {
				down = false
				ch <- rawTap{x, y, d}
			}
		case typ == 1 && code == btnTouch:
			if val == 1 {
				down = true
			} else if down && moved {
				down = false
				ch <- rawTap{x, y, d}
			}
		}
	}
}

type mapper struct{ swap, mirX, mirY bool }

func loadMapper() mapper {
	var m mapper
	b, _ := os.ReadFile(filepath.Join(dir, "touch.conf"))
	s := strings.ToLower(string(b))
	m.swap = strings.Contains(s, "swap")
	m.mirX = strings.Contains(s, "mirrorx")
	m.mirY = strings.Contains(s, "mirrory")
	return m
}

func (m mapper) toScreen(t rawTap, W, H int) (int, int) {
	d := t.dev
	fx := float64(t.x-d.minX) / float64(d.maxX-d.minX)
	fy := float64(t.y-d.minY) / float64(d.maxY-d.minY)
	// Kindle panels report X/Y in the screen's own orientation: scale directly
	// (this is what slint-kindle-backend does). touch.conf can override.
	if m.swap {
		fx, fy = fy, fx
	}
	if m.mirX {
		fx = 1 - fx
	}
	if m.mirY {
		fy = 1 - fy
	}
	return int(fx * float64(W)), int(fy * float64(H))
}

// ---------- main loop ----------

func runGUI() int {
	os.MkdirAll(dir, 0755)
	if lf, err := os.OpenFile(filepath.Join(dir, "gui.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644); err == nil {
		log.SetOutput(lf)
	}
	var disp display
	if v := os.Getenv("TENSO_SCREEN"); v != "" { // test hook: render PNGs, no hardware
		var tw, th int
		fmt.Sscanf(v, "%dx%d", &tw, &th)
		disp = &pngDisplay{w: tw, h: th, path: filepath.Join(os.TempDir(), "tenso-shot-")}
		if p := os.Getenv("TENSO_SHOTS"); p != "" {
			disp.(*pngDisplay).path = p
		}
	} else {
		fb, err := openFB()
		if err != nil {
			log.Printf("framebuffer: %v", err)
			fmt.Fprintln(os.Stderr, "tenso gui: cannot open the e-ink framebuffer:", err)
			return 1
		}
		disp = fb
	}
	defer disp.Close()
	W, H := disp.Size()
	sc := screen{W: W, H: H, s: float64(W) / 1072}
	log.Printf("screen %dx%d scale %.3f", W, H, sc.s)

	taps := make(chan rawTap, 8)
	var devs []*touchDev
	if os.Getenv("TENSO_STDIN_TAPS") == "1" { // test hook: "x y" in screen pixels
		fake := &touchDev{minX: 0, maxX: int32(W), minY: 0, maxY: int32(H)}
		go func() {
			sc := bufio.NewScanner(os.Stdin)
			for sc.Scan() {
				var x, y int32
				if n, _ := fmt.Sscan(sc.Text(), &x, &y); n == 2 {
					taps <- rawTap{x, y, fake}
				}
			}
			taps <- rawTap{-1, -1, fake}
		}()
	} else {
		devs = openTouch()
		if len(devs) == 0 {
			log.Printf("no touch device found")
		}
		for _, d := range devs {
			go d.loop(taps)
		}
	}
	mp := loadMapper()
	return runApp(disp, sc, taps, mp)
}
