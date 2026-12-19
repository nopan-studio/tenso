package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// ---------- drawing helpers (design units: 1072 wide) ----------

type hit struct {
	r  rect // screen pixels
	id string
}

type view struct {
	sc   screen
	dst  *image.Gray
	hits []hit
}

func newView(sc screen) *view {
	v := &view{sc: sc, dst: image.NewGray(image.Rect(0, 0, sc.W, sc.H))}
	draw.Draw(v.dst, v.dst.Bounds(), &image.Uniform{color.Gray{255}}, image.Point{}, draw.Src)
	return v
}

func (v *view) pxRect(r rect, slop int) rect {
	return rect{v.sc.px(r.x0) - slop, v.sc.px(r.y0) - slop, v.sc.px(r.x1) + slop, v.sc.px(r.y1) + slop}
}

// rrect draws a rounded rectangle in screen pixels.
func (v *view) rrect(r rect, rad int, fill int, outline int, ow int) {
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			if x < 0 || y < 0 || x >= v.sc.W || y >= v.sc.H {
				continue
			}
			cx, cy := x, y
			if x < r.x0+rad {
				cx = r.x0 + rad
			} else if x >= r.x1-rad {
				cx = r.x1 - rad - 1
			}
			if y < r.y0+rad {
				cy = r.y0 + rad
			} else if y >= r.y1-rad {
				cy = r.y1 - rad - 1
			}
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy > rad*rad {
				continue
			}
			g := fill
			if outline >= 0 {
				// inside the inner rect -> fill, else outline
				ir := rect{r.x0 + ow, r.y0 + ow, r.x1 - ow, r.y1 - ow}
				ird := rad - ow
				if ird < 0 {
					ird = 0
				}
				icx, icy := x, y
				if x < ir.x0+ird {
					icx = ir.x0 + ird
				} else if x >= ir.x1-ird {
					icx = ir.x1 - ird - 1
				}
				if y < ir.y0+ird {
					icy = ir.y0 + ird
				} else if y >= ir.y1-ird {
					icy = ir.y1 - ird - 1
				}
				idx, idy := x-icx, y-icy
				if !(ir.has(x, y) && idx*idx+idy*idy <= ird*ird) {
					g = outline
				}
			}
			v.dst.SetGray(x, y, color.Gray{uint8(g)})
		}
	}
}

// ---------- text ----------

const fontChars = " !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`abcdefghijklmnopqrstuvwxyz{|}~\u203a\u2039\u00b7\u2026\u2014"

type pfont struct {
	img            *image.Gray
	cw, ch, pad, n int
	adv            map[rune]int
}

var fontCache = map[string]*pfont{}

func loadFont(name string) *pfont {
	if f, ok := fontCache[name]; ok {
		return f
	}
	b, err := assetFS.ReadFile("assets/font_" + name + ".txt")
	if err != nil {
		log.Fatalf("missing font %s", name)
	}
	lines := strings.SplitN(string(b), "\n", 2)
	f := &pfont{img: asset("font_" + name), adv: map[rune]int{}}
	fmt.Sscan(lines[0], &f.cw, &f.ch, &f.pad, &f.n)
	i := 0
	for _, w := range strings.Fields(lines[1]) {
		var a int
		fmt.Sscan(w, &a)
		r := []rune(fontChars)
		if i < len(r) {
			f.adv[r[i]] = a
		}
		i++
	}
	fontCache[name] = f
	return f
}

func (f *pfont) width(s string) int {
	w := 0
	for _, r := range s {
		a, ok := f.adv[r]
		if !ok {
			a = f.adv['?']
		}
		w += a
	}
	return w
}

// text draws proportional text. align 0=left at x, 1=centred on x, 2=right edge at x.
// tone is the ink grey (20 = black, 120 = soft grey); invert draws light text on dark.
func (v *view) text(font, str string, x, y, maxW, align, tone int, invert bool) {
	f := loadFont(font)
	if str == "" {
		return
	}
	tw := f.width(str)
	tmp := image.NewGray(image.Rect(0, 0, tw+2*f.pad, f.ch))
	draw.Draw(tmp, tmp.Bounds(), &image.Uniform{color.Gray{255}}, image.Point{}, draw.Src)
	runes := []rune(fontChars)
	pos := f.pad
	for _, r := range str {
		idx := -1
		for i, c := range runes {
			if c == r {
				idx = i
				break
			}
		}
		if idx < 0 {
			idx = strings.IndexRune(fontChars, '?')
			r = '?'
		}
		sx, sy := (idx%f.n)*f.cw, (idx/f.n)*f.ch
		for yy := 0; yy < f.ch; yy++ {
			for xx := 0; xx < f.cw; xx++ {
				dx := pos - f.pad + xx
				if dx < 0 || dx >= tmp.Bounds().Dx() {
					continue
				}
				g := f.img.GrayAt(sx+xx, sy+yy).Y
				if g < tmp.GrayAt(dx, yy).Y {
					tmp.SetGray(dx, yy, color.Gray{g})
				}
			}
		}
		pos += f.adv[r]
	}
	fw := tmp.Bounds().Dx()
	scale := 1.0
	if tw > maxW {
		scale = float64(maxW) / float64(tw)
	}
	w, h := v.sc.px(int(float64(fw)*scale)), v.sc.px(int(float64(f.ch)*scale))
	if w < 1 || h < 1 {
		return
	}
	img := scaleGray(tmp, w, h)
	px := v.sc.px(x) - v.sc.px(int(float64(f.pad)*scale))
	switch align {
	case 1:
		px = v.sc.px(x) - w/2
	case 2:
		px = v.sc.px(x) - w + v.sc.px(int(float64(f.pad)*scale))
	}
	v.blend(img, px, v.sc.px(y), tone, invert)
}

func (v *view) blend(img *image.Gray, px, py, tone int, invert bool) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	for yy := 0; yy < h; yy++ {
		for xx := 0; xx < w; xx++ {
			dx, dy := px+xx, py+yy
			if dx < 0 || dy < 0 || dx >= v.sc.W || dy >= v.sc.H {
				continue
			}
			a := 255 - int(img.GrayAt(xx, yy).Y) // ink coverage 0..255
			d := int(v.dst.GrayAt(dx, dy).Y)
			if invert {
				d = d + (255-d)*a/255
			} else {
				d = d - (d-tone)*a/255
			}
			v.dst.SetGray(dx, dy, color.Gray{uint8(d)})
		}
	}
}

// mono draws the large monospace address / PIN digits.
func (v *view) mono(str string, x, y, maxW, track int) {
	at := asset("atlas_big")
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
	w, h := v.sc.px(int(float64(tw)*f)), v.sc.px(int(float64(ch)*f))
	v.blend(scaleGray(tmp, w, h), v.sc.px(x)-w/2, v.sc.px(y), 14, false)
}

func (v *view) blit(name string, x, y int) { // x<0: centred
	a := asset(name)
	w, h := v.sc.px(a.Bounds().Dx()), v.sc.px(a.Bounds().Dy())
	img := scaleGray(a, w, h)
	px := (v.sc.W - w) / 2
	if x >= 0 {
		px = v.sc.px(x)
	}
	draw.Draw(v.dst, image.Rect(px, v.sc.px(y), px+w, v.sc.px(y)+h), img, image.Point{}, draw.Src)
}

func (v *view) line(x0, x1, y, grey int) {
	v.rrect(rect{v.sc.px(x0), v.sc.px(y), v.sc.px(x1), v.sc.px(y) + 2}, 0, grey, -1, 0)
}

// button: filled = primary action, outlined = secondary.
func (v *view) button(r rect, label string, filled bool, id string) {
	pr := v.pxRect(r, 0)
	rad := v.sc.px(24)
	if filled {
		v.rrect(pr, rad, 20, -1, 0)
	} else {
		v.rrect(pr, rad, 255, 20, v.sc.px(4))
	}
	v.text("btn", label, (r.x0+r.x1)/2, (r.y0+r.y1)/2-32, r.x1-r.x0-40, 1, 20, filled)
	v.hits = append(v.hits, hit{v.pxRect(r, 8), id})
}

// row: label on the left, value and chevron on the right.
func (v *view) row(y int, label, value, id string) {
	r := rect{40, y, 1032, y + 104}
	v.text("body", label, 64, y+22, 500, 0, 20, false)
	v.text("head", "\u203a", 1008, y+20, 40, 2, 120, false)
	if value != "" {
		v.text("head", value, 970, y+20, 460, 2, 50, false)
	}
	v.line(64, 1008, y+103, 205)
	v.hits = append(v.hits, hit{v.pxRect(r, 0), id})
}

func (v *view) caption(s string, y int) {
	v.text("small", strings.ToUpper(s), 64, y, 800, 0, 120, false)
}

func (v *view) topBar(title, backLabel string) {
	v.text("title", title, 536, 36, 700, 1, 14, false)
	if backLabel != "" {
		v.text("body", "\u2039 "+backLabel, 56, 70, 260, 0, 50, false)
		v.hits = append(v.hits, hit{v.pxRect(rect{20, 40, 300, 150}, 0), "back"})
	}
	v.line(40, 1032, 150, 20)
}

// ---------- app state ----------

type app struct {
	screen   string // home | settings | folders | keypad
	cfg      Config
	st       State
	msg      string
	pickPath string // relative to books
	pickPage int
	pickDirs []string
	keybuf   string
}

var portChoices = []int{0, 8080, 8765, 9090, 9876}
var stopChoices = []int{0, 15, 30, 60}

func destLabel(rel string) string {
	rel = strings.Trim(rel, "/")
	if rel == "" {
		return "Kindle"
	}
	return "Kindle \u203a " + strings.ReplaceAll(rel, "/", " \u203a ")
}

func freeSpace() string {
	var st syscall.Statfs_t
	if syscall.Statfs(books, &st) != nil {
		return ""
	}
	return fmtBytes(uint64(st.Bavail) * uint64(st.Bsize))
}

func fmtBytes(n uint64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/float64(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%d KB", n>>10)
}

func (a *app) listDirs() {
	a.pickDirs = nil
	des, _ := os.ReadDir(filepath.Join(books, a.pickPath))
	for _, d := range des {
		n := d.Name()
		if d.IsDir() && !strings.HasPrefix(n, ".") && !strings.HasSuffix(n, ".sdr") {
			a.pickDirs = append(a.pickDirs, n)
		}
	}
	sort.Slice(a.pickDirs, func(i, j int) bool { return strings.ToLower(a.pickDirs[i]) < strings.ToLower(a.pickDirs[j]) })
}

// ---------- screens ----------

func (a *app) render(sc screen, hasWifi bool) *view {
	v := newView(sc)
	switch a.screen {
	case "settings":
		a.viewSettings(v)
	case "folders":
		a.viewFolders(v)
	case "keypad":
		a.viewKeypad(v)
	default:
		a.viewHome(v, hasWifi)
	}
	if a.msg != "" {
		v.text("small", a.msg, 536, 1398, 980, 1, 50, false)
	}
	return v
}

func (v *view) card(r rect) {
	v.rrect(v.pxRect(r, 0), v.sc.px(28), 255, 170, v.sc.px(3))
}

func (a *app) viewHome(v *view, hasWifi bool) {
	st := a.st
	v.blit("header", 0, 20)
	// status
	label, tone := "Stopped", 120
	if st.Running {
		label, tone = "Running", 14
	}
	v.text("title", label, 590, 388, 500, 1, tone, false)
	lw := loadFont("title").width(label)
	cx := 590 - lw/2 - 56
	if st.Running {
		v.rrect(rect{v.sc.px(cx - 24), v.sc.px(414), v.sc.px(cx + 24), v.sc.px(462)}, v.sc.px(24), 20, -1, 0)
	} else {
		v.rrect(rect{v.sc.px(cx - 24), v.sc.px(414), v.sc.px(cx + 24), v.sc.px(462)}, v.sc.px(24), 255, 120, v.sc.px(5))
	}
	// card
	v.card(rect{40, 520, 1032, 890})
	if st.Running {
		v.text("small", "WEB ADDRESS", 536, 548, 600, 1, 120, false)
		v.mono(fmt.Sprintf("http://%s:%d", st.IP, st.Port), 536, 582, 930, 0)
		v.line(90, 982, 705, 205)
		v.text("small", "PIN", 536, 722, 300, 1, 120, false)
		if st.PIN != "" {
			v.mono(st.PIN, 536, 758, 250, 20)
		} else {
			v.text("head", "Not required", 536, 780, 700, 1, 50, false)
		}
	} else {
		if hasWifi {
			v.text("head", "Ready to receive books", 536, 590, 900, 1, 14, false)
			v.text("body", "Tap Start, then open the address", 536, 668, 900, 1, 70, false)
			v.text("body", "shown here in your phone's browser.", 536, 724, 900, 1, 70, false)
			v.text("small", "Your phone and Kindle must be on the same Wi-Fi.", 536, 800, 900, 1, 120, false)
		} else {
			v.text("head", "No Wi-Fi connection", 536, 610, 900, 1, 14, false)
			v.text("body", "Connect your Kindle to Wi-Fi,", 536, 690, 900, 1, 70, false)
			v.text("body", "then tap Start.", 536, 746, 900, 1, 70, false)
		}
	}
	// info
	v.text("body", "Upload folder", 64, 912, 400, 0, 90, false)
	v.text("head", destLabel(a.cfg.Dest), 1008, 910, 560, 2, 20, false)
	if free := freeSpace(); free != "" {
		v.line(64, 1008, 972, 215)
		v.text("body", "Free space", 64, 990, 400, 0, 90, false)
		v.text("head", free, 1008, 988, 400, 2, 20, false)
	}
	// actions
	if st.Running {
		v.button(rect{40, 1070, 1032, 1190}, "Stop Tenso", true, "toggle")
	} else {
		v.button(rect{40, 1070, 1032, 1190}, "Start Tenso", true, "toggle")
	}
	v.button(rect{40, 1222, 526, 1342}, "Settings", false, "settings")
	v.button(rect{546, 1222, 1032, 1342}, "Library", false, "library")
}

func (a *app) viewSettings(v *view) {
	c := a.cfg
	v.topBar("Settings", "Back")
	pin := "Automatic"
	switch c.PinMode {
	case "fixed":
		pin = "Custom (" + c.FixedPin + ")"
	case "off":
		pin = "Off"
	}
	port := "Automatic"
	if c.Port > 0 {
		port = fmt.Sprint(c.Port)
	}
	stop := "Never"
	if c.AutoStop > 0 {
		stop = fmt.Sprintf("After %d min", c.AutoStop)
	}
	types := "Books only"
	if c.AllowAll {
		types = "All files"
	}
	saved := "None"
	if n := trustedCount(); n > 0 {
		saved = fmt.Sprintf("Forget %d", n)
	}
	v.caption("Uploads", 172)
	v.row(210, "Default folder", destLabel(c.Dest), "pickdest")
	v.row(314, "File types", types, "allowall")
	v.caption("Security", 432)
	v.row(470, "Access PIN", pin, "pin")
	v.row(574, "Remember devices", onOff(c.RememberClients), "remember")
	v.row(678, "Saved devices", saved, "forget")
	v.caption("Connection", 796)
	v.row(834, "Port", port, "port")
	v.row(938, "Keep screen awake", onOff(c.KeepAwake), "awake")
	v.row(1042, "Stop when idle", stop, "autostop")
	note1 := "A new PIN is generated each time you start Tenso."
	note2 := "Folder, file type and device changes apply instantly."
	if c.PinMode == "off" {
		note1 = "Without a PIN, anyone on your Wi-Fi can upload files."
	}
	v.text("small", note1, 536, 1160, 980, 1, 120, false)
	v.text("small", note2, 536, 1198, 980, 1, 120, false)
	v.button(rect{40, 1262, 1032, 1382}, "Done", true, "back")
}

const pageRows = 6

func (a *app) viewFolders(v *view) {
	v.topBar("Upload folder", "Back")
	v.text("small", "CURRENT LOCATION", 64, 172, 600, 0, 120, false)
	v.text("head", destLabel(a.pickPath), 64, 208, 940, 0, 14, false)
	v.line(40, 1032, 272, 170)
	type item struct{ label, id string }
	var items []item
	if a.pickPath != "" {
		items = append(items, item{"\u2039  Parent folder", "up"})
	}
	for i, d := range a.pickDirs {
		items = append(items, item{d, fmt.Sprintf("dir%d", i)})
	}
	pages := (len(items) + pageRows - 1) / pageRows
	if a.pickPage >= pages {
		a.pickPage = pages - 1
	}
	if a.pickPage < 0 {
		a.pickPage = 0
	}
	start := a.pickPage * pageRows
	y := 284
	if len(items) == 0 {
		v.text("body", "No folders here yet.", 536, y+60, 900, 1, 120, false)
	}
	for i := start; i < len(items) && i < start+pageRows; i++ {
		r := rect{40, y, 1032, y + 96}
		v.text("body", items[i].label, 64, y+20, 880, 0, 20, false)
		if items[i].id != "up" {
			v.text("head", "\u203a", 1008, y+16, 40, 2, 120, false)
		}
		v.line(64, 1008, y+95, 205)
		v.hits = append(v.hits, hit{v.pxRect(r, 0), items[i].id})
		y += 96
	}
	if pages > 1 {
		v.text("small", fmt.Sprintf("Page %d of %d", a.pickPage+1, pages), 536, 892, 400, 1, 120, false)
		v.button(rect{40, 862, 280, 952}, "Previous", false, "pgup")
		v.button(rect{792, 862, 1032, 952}, "Next", false, "pgdn")
	}
	v.button(rect{40, 990, 1032, 1110}, "Select this folder", true, "use")
	v.button(rect{40, 1142, 526, 1262}, "New folder: Inbox", false, "newinbox")
	v.button(rect{546, 1142, 1032, 1262}, "Cancel", false, "cancel")
}

func (a *app) viewKeypad(v *view) {
	v.topBar("Access PIN", "Cancel")
	v.text("body", "Choose a 4-digit PIN for the web page.", 536, 182, 940, 1, 70, false)
	for i := 0; i < 4; i++ {
		x0 := 148 + i*196
		v.rrect(v.pxRect(rect{x0, 262, x0 + 164, 402}, 0), v.sc.px(22), 255, 20, v.sc.px(4))
		if i < len(a.keybuf) {
			v.mono(string(a.keybuf[i]), x0+82, 252, 120, 0)
		}
	}
	labels := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "Delete", "0", "Done"}
	for i, l := range labels {
		col, row := i%3, i/3
		x0 := 40 + col*(316+22)
		y0 := 452 + row*(150+18)
		v.button(rect{x0, y0, x0 + 316, y0 + 150}, l, l == "Done", "key"+l)
	}
}

// ---------- event loop ----------

func runApp(disp display, sc screen, taps chan rawTap, mp mapper) int {
	W, H := sc.W, sc.H
	a := &app{screen: "home", cfg: loadConfig(), st: readState()}
	var cur *view
	first := true
	failed := false
	redraw := func(flash bool) {
		cur = a.render(sc, wifiIP() != "")
		if err := disp.Show(cur.dst, flash || first); err != nil {
			log.Print(err)
			failed = true
		}
		first = false
	}
	save := func() {
		if err := saveConfig(a.cfg); err != nil {
			a.msg = "Couldn't save settings."
			log.Print(a.msg)
		}
	}
	redraw(true)
	if failed {
		log.Print("cannot update the e-ink display; exiting so the launcher can restore the home screen")
		return 1
	}

	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	began := time.Now()
	lastPaint := time.Now()
	for {
		select {
		case t := <-taps:
			if t.x < 0 {
				return 0
			}
			x, y := mp.toScreen(t, W, H)
			id := ""
			for i := len(cur.hits) - 1; i >= 0; i-- { // later hits (buttons) win
				if cur.hits[i].r.has(x, y) {
					id = cur.hits[i].id
					break
				}
			}
			log.Printf("tap %d,%d raw %d,%d screen=%s -> %q", x, y, t.x, t.y, a.screen, id)
			a.msg = ""
			flash := false
			switch a.screen {
			case "home":
				switch id {
				case "library":
					return 0
				case "settings":
					a.cfg = loadConfig()
					a.screen, flash = "settings", true
				case "toggle":
					if a.st.Running {
						a.msg = "Stopping\u2026"
						redraw(false)
						stopServer()
						a.st = State{}
						a.msg = ""
					} else {
						a.msg = "Starting\u2026"
						redraw(false)
						ns, err := startServer()
						if err != nil {
							log.Printf("start: %v", err)
							a.msg = friendlyErr(err)
						} else {
							a.st, a.msg = ns, ""
						}
					}
					flash = true
				}
			case "settings":
				c := &a.cfg
				switch id {
				case "back":
					a.screen, flash = "home", true
				case "pickdest":
					a.pickPath, a.pickPage = strings.Trim(c.Dest, "/"), 0
					a.listDirs()
					a.screen, flash = "folders", true
				case "pin":
					if c.PinMode == "random" {
						c.PinMode = "off"
					} else {
						c.PinMode = "random"
					}
					save()
				case "remember":
					c.RememberClients = !c.RememberClients
					save()
				case "forget":
					if trustedCount() > 0 {
						forgetAllTrusted()
						a.msg = "Saved devices cleared. They'll need the PIN again."
					}
				case "allowall":
					c.AllowAll = !c.AllowAll
					save()
				case "port":
					i := 0
					for k, p := range portChoices {
						if p == c.Port {
							i = k
						}
					}
					c.Port = portChoices[(i+1)%len(portChoices)]
					save()
				case "awake":
					c.KeepAwake = !c.KeepAwake
					save()
				case "autostop":
					i := 0
					for k, p := range stopChoices {
						if p == c.AutoStop {
							i = k
						}
					}
					c.AutoStop = stopChoices[(i+1)%len(stopChoices)]
					save()
				}
			case "folders":
				switch {
				case id == "cancel":
					a.screen, flash = "settings", true
				case id == "use":
					a.cfg.Dest = a.pickPath
					save()
					a.screen, flash = "settings", true
				case id == "up":
					a.pickPath = filepath.ToSlash(filepath.Dir(a.pickPath))
					if a.pickPath == "." || a.pickPath == "/" {
						a.pickPath = ""
					}
					a.pickPage = 0
					a.listDirs()
					flash = true
				case id == "pgup":
					a.pickPage--
				case id == "pgdn":
					a.pickPage++
				case id == "newinbox":
					os.MkdirAll(filepath.Join(books, a.pickPath, "Inbox"), 0755)
					a.pickPath = filepath.ToSlash(filepath.Join(a.pickPath, "Inbox"))
					a.pickPage = 0
					a.listDirs()
					flash = true
				case strings.HasPrefix(id, "dir"):
					var n int
					fmt.Sscanf(id, "dir%d", &n)
					if n >= 0 && n < len(a.pickDirs) {
						a.pickPath = filepath.ToSlash(filepath.Join(a.pickPath, a.pickDirs[n]))
						a.pickPage = 0
						a.listDirs()
						flash = true
					}
				}
			case "keypad":
				switch {
				case id == "cancel":
					a.screen, flash = "settings", true
				case id == "keyDelete":
					if len(a.keybuf) > 0 {
						a.keybuf = a.keybuf[:len(a.keybuf)-1]
					}
				case id == "keyDone":
					if len(a.keybuf) == 4 {
						a.cfg.PinMode, a.cfg.FixedPin = "fixed", a.keybuf
						save()
						a.screen, flash = "settings", true
					} else {
						a.msg = "Enter all 4 digits first."
					}
				case strings.HasPrefix(id, "key") && len(id) == 4 && id[3] >= '0' && id[3] <= '9':
					if len(a.keybuf) < 4 {
						a.keybuf += id[3:]
					}
				}
			}
			redraw(flash)
		case <-tick.C:
			if a.screen != "home" {
				if time.Since(began) < 20*time.Second || time.Since(lastPaint) > 30*time.Second {
					redraw(false)
					lastPaint = time.Now()
				}
				continue
			}
			ns := readState()
			if ns != a.st {
				a.st = ns
				redraw(true)
				lastPaint = time.Now()
			} else if time.Since(began) < 20*time.Second || time.Since(lastPaint) > 30*time.Second {
				// The Kindle's own blank page can finish loading after we first draw and paint
				// over us; keep repainting (partial refresh, no flash) so the screen always recovers.
				redraw(false)
				lastPaint = time.Now()
			}
		}
	}
}

func onOff(b bool) string {
	if b {
		return "On"
	}
	return "Off"
}

func friendlyErr(err error) string {
	if strings.Contains(err.Error(), "no wifi") {
		return "Couldn't start: no Wi-Fi connection."
	}
	return "Couldn't start Tenso. See tenso/server.log."
}
