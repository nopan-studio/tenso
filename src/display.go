package main

// Direct e-ink framebuffer output, following the approach used by
// KindleTweaks/jobman and slint-kindle-backend (no FBInk needed):
//   mmap /dev/fb0, write gray pixels, then ask the EPDC to refresh a region
//   with MXCFB_SEND_UPDATE. The ioctl struct differs by Kindle generation,
//   so the first refresh probes the four known variants and remembers the winner.

import (
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"
)

type display interface {
	Size() (w, h int)
	Show(img *image.Gray, flash bool) error
	Close()
}

// ---------- test display: writes PNGs instead of touching hardware ----------

type pngDisplay struct {
	w, h int
	path string
	n    int
}

func (p *pngDisplay) Size() (int, int) { return p.w, p.h }
func (p *pngDisplay) Close()           {}
func (p *pngDisplay) Show(img *image.Gray, flash bool) error {
	f, err := os.Create(fmt.Sprintf("%s%d.png", p.path, p.n))
	p.n++
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

// ---------- real framebuffer ----------

type fbBitfield struct{ offset, length, msbRight uint32 }
type fbVarScreeninfo struct {
	xres, yres, xresV, yresV, xoff, yoff, bpp, grayscale uint32
	red, green, blue, transp                             fbBitfield
	nonstd, activate, height, width, accel, pixclock     uint32
	left, right, upper, lower, hsync, vsync, sync, vmode uint32
	rotate, colorspace                                   uint32
	reserved                                             [4]uint32
}
type fbFixScreeninfo struct {
	id                   [16]byte
	smemStart            uintptr
	smemLen, typ, typAux uint32
	visual               uint32
	xpan, ypan, ywrap    uint16
	lineLength           uint32
	mmioStart            uintptr
	mmioLen, accel       uint32
	capabilities         uint16
	reserved             [2]uint16
}

type updRect struct{ top, left, width, height uint32 }
type altBuf struct {
	phys, width, height uint32
	rect                updRect
}

// 72 bytes
type updLegacy struct {
	rect                   updRect
	waveform, mode, marker uint32
	prevBW, prevGray       uint32
	temp                   int32
	flags                  uint32
	alt                    altBuf
}

// 80 bytes
type updRex struct {
	rect                   updRect
	waveform, mode, marker uint32
	temp                   int32
	flags                  uint32
	dither, quant          int32
	alt                    altBuf
	histBW, histGray       uint32
}

// 88 bytes
type updZelda struct {
	rect                   updRect
	waveform, mode, marker uint32
	temp                   int32
	flags                  uint32
	dither, quant          int32
	alt                    altBuf
	histBW, histGray       uint32
	tsPxp, tsEpdc          uint32
}

// 96 bytes
type updMtk struct {
	rect                   updRect
	waveform, mode, marker uint32
	temp                   int32
	flags                  uint32
	dither, quant          int32
	alt                    altBuf
	swipeDir, swipeSteps   uint32
	histBW, histGray       uint32
	tsPxp, tsEpdc          uint32
}

const (
	fbioGetVScreenInfo = 0x4600
	fbioGetFScreenInfo = 0x4602
	mxcfbSendUpdate    = 0x4048462e // 72 bytes
	mxcfbSendUpdateRex = 0x4050462e // 80
	mxcfbSendUpdateZel = 0x4058462e // 88
	mxcfbSendUpdateMtk = 0x4060462e // 96
	mxcfbWaitComplete  = 0xc008462f
	waveGC16           = 2
	waveAuto           = 257
	modePartial        = 0
	modeFull           = 1
	tempAmbient        = 0x1000
)

type fbDisplay struct {
	f       *os.File
	mem     []byte
	w, h    int
	stride  int
	bpp     int // bytes per pixel
	variant int // 0 unknown, 1..4 variants, -1 none works
	rot180  bool
	shown   int // frames pushed so far, only used to limit logging
}

func ioctl(fd, req uintptr, arg unsafe.Pointer) syscall.Errno {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
	return e
}

func openFB() (*fbDisplay, error) {
	f, err := os.OpenFile("/dev/fb0", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	var v fbVarScreeninfo
	var x fbFixScreeninfo
	if e := ioctl(f.Fd(), fbioGetVScreenInfo, unsafe.Pointer(&v)); e != 0 {
		return nil, fmt.Errorf("FBIOGET_VSCREENINFO: %v", e)
	}
	if e := ioctl(f.Fd(), fbioGetFScreenInfo, unsafe.Pointer(&x)); e != 0 {
		return nil, fmt.Errorf("FBIOGET_FSCREENINFO: %v", e)
	}
	d := &fbDisplay{f: f, w: int(v.xres), h: int(v.yres), stride: int(x.lineLength)}
	switch v.bpp {
	case 8:
		d.bpp = 1
	case 32:
		d.bpp = 4
	default:
		return nil, fmt.Errorf("unsupported framebuffer depth %d bpp", v.bpp)
	}
	if d.w == 0 || d.h == 0 || d.stride < d.w*d.bpp {
		return nil, fmt.Errorf("odd framebuffer geometry %dx%d stride %d", d.w, d.h, d.stride)
	}
	d.mem, err = syscall.Mmap(int(f.Fd()), 0, d.stride*d.h, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		return nil, fmt.Errorf("mmap fb0: %v", err)
	}
	d.rot180 = launchFlipped()
	log.Printf("fb0: %dx%d virtual %dx%d offset %d,%d %d bpp stride %d smem_len %d grayscale=%d nonstd=%d rotate=%d flipped=%v",
		d.w, d.h, v.xresV, v.yresV, v.xoff, v.yoff, v.bpp, d.stride, x.smemLen, v.grayscale, v.nonstd, v.rotate, d.rot180)
	return d, nil
}

// launchFlipped: devices with an accelerometer let the framework flip the UI 180 degrees;
// touch then arrives flipped but pixels do not, so we draw flipped too (as slint-kindle-backend does).
func launchFlipped() bool {
	b, _ := os.ReadFile("/proc/bus/input/devices")
	pressureOnly := false
	for _, ln := range strings.Split(string(b), "\n") {
		ln = strings.TrimSpace(ln)
		if !strings.HasPrefix(ln, "B: ABS=") {
			continue
		}
		var axes uint64
		for _, wd := range strings.Fields(strings.TrimPrefix(ln, "B: ABS=")) {
			var u uint64
			fmt.Sscanf(wd, "%x", &u)
			axes = axes<<32 | u
		}
		if axes&(1<<0x18) != 0 && axes&1 == 0 && axes&(1<<0x35) == 0 {
			pressureOnly = true
		}
	}
	if !pressureOnly {
		return false
	}
	out, err := exec.Command("lipc-get-prop", "com.lab126.winmgr", "accelerometer").Output()
	return err == nil && strings.TrimSpace(string(out)) == "D"
}

func (d *fbDisplay) Size() (int, int) { return d.w, d.h }
func (d *fbDisplay) Close() {
	if d.mem != nil {
		syscall.Munmap(d.mem)
	}
	d.f.Close()
}

// paint copies the image into the mapped framebuffer, rotated if the launch orientation is flipped.
func (d *fbDisplay) paint(img *image.Gray) {
	for y := 0; y < d.h; y++ {
		sy := y
		if d.rot180 {
			sy = d.h - 1 - y
		}
		row := d.mem[y*d.stride : y*d.stride+d.w*d.bpp]
		src := img.Pix[sy*img.Stride : sy*img.Stride+d.w]
		for x := 0; x < d.w; x++ {
			sx := x
			if d.rot180 {
				sx = d.w - 1 - x
			}
			g := src[sx]
			if d.bpp == 1 {
				row[x] = g
			} else {
				row[x*4], row[x*4+1], row[x*4+2], row[x*4+3] = g, g, g, 0xff
			}
		}
	}
}

func (d *fbDisplay) Show(img *image.Gray, flash bool) error {
	d.paint(img)
	rect := updRect{0, 0, uint32(d.w), uint32(d.h)}
	wf, mode := uint32(waveAuto), uint32(modePartial)
	if flash {
		wf, mode = waveGC16, modeFull
	}
	d.shown++
	if d.variant == 0 {
		for v := 1; v <= 4; v++ {
			if d.send(v, rect, wf, mode) {
				d.variant = v
				log.Printf("EPDC update variant %d accepted (%dx%d stride %d bpp %d flipped=%v)", v, d.w, d.h, d.stride, d.bpp*8, d.rot180)
				break
			}
		}
		if d.variant == 0 {
			d.variant = -1
		}
	} else if d.variant > 0 {
		ok, e := d.sendErr(d.variant, rect, wf, mode)
		if !ok || d.shown <= 3 {
			log.Printf("frame %d: variant %d flash=%v -> %v (ok=%v)", d.shown, d.variant, flash, e, ok)
		}
	}
	if d.variant < 0 {
		return fmt.Errorf("no EPDC update ioctl variant was accepted")
	}
	// Deliberately no MXCFB_WAIT_FOR_UPDATE_COMPLETE here: the backend we follow only calls it before
	// suspending, and a wait that never returns would freeze the whole GUI after its first frame.
	return nil
}

func (d *fbDisplay) send(variant int, r updRect, wf, mode uint32) bool {
	ok, e := d.sendErr(variant, r, wf, mode)
	if !ok && d.variant == 0 {
		log.Printf("EPDC update variant %d rejected: %v", variant, e)
	}
	return ok
}

func (d *fbDisplay) sendErr(variant int, r updRect, wf, mode uint32) (bool, syscall.Errno) {
	fd := d.f.Fd()
	var e syscall.Errno
	switch variant {
	case 1:
		u := updLegacy{rect: r, waveform: wf, mode: mode, marker: 1, temp: tempAmbient}
		e = ioctl(fd, mxcfbSendUpdate, unsafe.Pointer(&u))
	case 2:
		u := updRex{rect: r, waveform: wf, mode: mode, marker: 1, temp: tempAmbient}
		e = ioctl(fd, mxcfbSendUpdateRex, unsafe.Pointer(&u))
	case 3:
		u := updZelda{rect: r, waveform: wf, mode: mode, marker: 1, temp: tempAmbient}
		e = ioctl(fd, mxcfbSendUpdateZel, unsafe.Pointer(&u))
	case 4:
		u := updMtk{rect: r, waveform: wf, mode: mode, marker: 1, temp: tempAmbient}
		e = ioctl(fd, mxcfbSendUpdateMtk, unsafe.Pointer(&u))
	}
	return e == 0, e
}

func init() {
	// guard the ABI: sizes must match the kernel structs
	if unsafe.Sizeof(updLegacy{}) != 72 || unsafe.Sizeof(updRex{}) != 80 ||
		unsafe.Sizeof(updZelda{}) != 88 || unsafe.Sizeof(updMtk{}) != 96 {
		panic("EPDC struct size mismatch")
	}
}
