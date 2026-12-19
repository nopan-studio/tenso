package main

// `tenso fbtest`: a hardware self-test for the e-ink path. It paints a pattern with a
// known layout (black top bar, grey ramp, checkerboard, white bottom), tries every
// MXCFB_SEND_UPDATE variant and logs each result, then times the wait ioctl.
// Output goes to fbtest.log in the Tenso folder (and stderr).

import (
	"fmt"
	"image"
	"image/color"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"
	"unsafe"
)

func testPattern(w, h int) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var g uint8 = 255
			switch {
			case y < h/10: // black bar
				g = 0
			case y < h*3/10: // 8-step grey ramp
				g = uint8(x * 8 / w * 255 / 7)
			case y < h*6/10: // checkerboard
				if (x/64+y/64)%2 == 0 {
					g = 0
				}
			}
			img.SetGray(x, y, color.Gray{g})
		}
	}
	return img
}

func runFBTest() int {
	os.MkdirAll(dir, 0755)
	if lf, err := os.OpenFile(filepath.Join(dir, "fbtest.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644); err == nil {
		defer lf.Close()
		log.SetOutput(io.MultiWriter(lf, os.Stderr))
	}
	log.Printf("tenso fbtest, pointer size %d bits", unsafe.Sizeof(uintptr(0))*8)
	d, err := openFB()
	if err != nil {
		log.Printf("FAIL open framebuffer: %v", err)
		return 1
	}
	defer d.Close()

	d.paint(testPattern(d.w, d.h))
	log.Print("pattern painted into the framebuffer; sending updates")
	rect := updRect{0, 0, uint32(d.w), uint32(d.h)}
	accepted := 0
	for v := 1; v <= 4; v++ {
		ok, e := d.sendErr(v, rect, waveGC16, modeFull)
		log.Printf("variant %d: accepted=%v errno=%v", v, ok, e)
		if ok && accepted == 0 {
			accepted = v
			time.Sleep(3 * time.Second)
		}
	}
	if accepted == 0 {
		log.Print("RESULT: no update variant was accepted, the screen cannot be refreshed from here")
		return 2
	}

	done := make(chan string, 1)
	t0 := time.Now()
	go func() {
		marker := [2]uint32{1, 0}
		e := ioctl(d.f.Fd(), mxcfbWaitComplete, unsafe.Pointer(&marker[0]))
		done <- fmt.Sprintf("returned errno=%v after %v", e, time.Since(t0).Round(time.Millisecond))
	}()
	select {
	case r := <-done:
		log.Printf("wait-for-update-complete %s", r)
	case <-time.After(5 * time.Second):
		log.Print("wait-for-update-complete still blocked after 5s (this call must not be used in the GUI loop)")
	}

	log.Printf("RESULT: variant %d works. If the screen showed the pattern, drawing is fine; leaving it up for 10s", accepted)
	time.Sleep(10 * time.Second)
	return 0
}
