package main

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const version = "1.1"

//go:embed web/index.html
var webFS embed.FS

var (
	root    string
	pin     string
	mu      sync.Mutex
	tokens  = map[string]bool{}
	allowed = map[string]bool{".epub": true, ".pdf": true, ".mobi": true, ".azw": true, ".azw3": true,
		".kfx": true, ".txt": true, ".cbz": true, ".fb2": true, ".djvu": true, ".doc": true, ".docx": true, ".rtf": true}
)

type entry struct {
	Name  string `json:"name"`
	Dir   bool   `json:"dir"`
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"`
}

// safe resolves a user path under root; rejects traversal.
func safe(rel string) (string, error) {
	clean := filepath.Clean("/" + rel)
	full := filepath.Join(root, clean)
	if full != root && !strings.HasPrefix(full, root+string(filepath.Separator)) {
		return "", fmt.Errorf("bad path")
	}
	return full, nil
}

func cleanName(n string) (string, error) {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	n = strings.TrimSpace(n)
	if n == "" || n == "." || n == ".." || strings.HasPrefix(n, ".") {
		return "", fmt.Errorf("bad name")
	}
	return n, nil
}

func jerr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func jok(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func authed(r *http.Request) bool {
	if pin == "" {
		return true
	}
	c, err := r.Cookie("bs")
	if err != nil {
		return false
	}
	mu.Lock()
	ok := tokens[c.Value]
	mu.Unlock()
	return ok || isTrusted(c.Value)
}

var (
	failMu   sync.Mutex
	fails    int
	lockedTo time.Time
)

func guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !authed(r) {
			jerr(w, 401, "locked")
			return
		}
		h(w, r)
	}
}

func login(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Pin      string
		Remember bool
	}
	json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&b)
	failMu.Lock()
	if time.Now().Before(lockedTo) {
		failMu.Unlock()
		jerr(w, 429, "Too many wrong PINs. Try again in a minute.")
		return
	}
	if subtle.ConstantTimeCompare([]byte(b.Pin), []byte(pin)) != 1 {
		fails++
		if fails >= 5 {
			fails, lockedTo = 0, time.Now().Add(time.Minute)
		}
		failMu.Unlock()
		jerr(w, 403, "Wrong PIN")
		return
	}
	fails = 0
	failMu.Unlock()
	raw := make([]byte, 16)
	rand.Read(raw)
	t := hex.EncodeToString(raw)
	mu.Lock()
	tokens[t] = true
	mu.Unlock()
	ck := &http.Cookie{Name: "bs", Value: t, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode}
	if b.Remember && loadConfig().RememberClients {
		addTrusted(t, r.UserAgent())
		ck.MaxAge = 90 * 24 * 3600
	}
	http.SetCookie(w, ck)
	jok(w, map[string]bool{"ok": true})
}

func list(w http.ResponseWriter, r *http.Request) {
	dir, err := safe(r.URL.Query().Get("path"))
	if err != nil {
		jerr(w, 400, err.Error())
		return
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		jerr(w, 404, "cannot read folder")
		return
	}
	out := []entry{}
	for _, d := range des {
		if strings.HasPrefix(d.Name(), ".") || strings.HasSuffix(d.Name(), ".sdr") {
			continue
		}
		fi, err := d.Info()
		if err != nil {
			continue
		}
		out = append(out, entry{d.Name(), d.IsDir(), fi.Size(), fi.ModTime().Unix()})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	var st syscall.Statfs_t
	var free, total uint64
	if syscall.Statfs(root, &st) == nil {
		free = uint64(st.Bavail) * uint64(st.Bsize)
		total = uint64(st.Blocks) * uint64(st.Bsize)
	}
	jok(w, map[string]any{"entries": out, "free": free, "total": total})
}

func upload(w http.ResponseWriter, r *http.Request) {
	dir, err := safe(r.URL.Query().Get("path"))
	if err != nil {
		jerr(w, 400, err.Error())
		return
	}
	if sub := r.URL.Query().Get("sub"); sub != "" {
		// keep the structure of an uploaded folder, e.g. sub="Series/Vol 1"
		parts := []string{}
		for _, p := range strings.Split(strings.ReplaceAll(sub, "\\", "/"), "/") {
			if c, e := cleanName(p); e == nil {
				parts = append(parts, c)
			}
		}
		dir = filepath.Join(append([]string{dir}, parts...)...)
		if err := os.MkdirAll(dir, 0755); err != nil {
			jerr(w, 500, "cannot create folder: "+err.Error())
			return
		}
	}
	mr, err := r.MultipartReader()
	if err != nil {
		jerr(w, 400, "expected multipart")
		return
	}
	saved := []string{}
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			jerr(w, 400, err.Error())
			return
		}
		if p.FileName() == "" {
			continue
		}
		name, err := cleanName(p.FileName())
		if err != nil || (!loadConfig().AllowAll && !allowed[strings.ToLower(filepath.Ext(name))]) {
			io.Copy(io.Discard, p)
			jerr(w, 415, "file type not allowed: "+p.FileName())
			return
		}
		tmp, err := os.CreateTemp(dir, ".upload-*")
		if err != nil {
			jerr(w, 500, "cannot write: "+err.Error())
			return
		}
		_, cerr := io.Copy(tmp, p)
		tmp.Close()
		if cerr != nil {
			os.Remove(tmp.Name())
			jerr(w, 500, "upload interrupted")
			return
		}
		dst := filepath.Join(dir, name)
		if _, e := os.Stat(dst); e == nil { // don't overwrite: add suffix
			ext := filepath.Ext(name)
			base := strings.TrimSuffix(name, ext)
			for i := 1; ; i++ {
				dst = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
				if _, e := os.Stat(dst); e != nil {
					break
				}
			}
		}
		if err := os.Rename(tmp.Name(), dst); err != nil {
			os.Remove(tmp.Name())
			jerr(w, 500, err.Error())
			return
		}
		os.Chmod(dst, 0644)
		saved = append(saved, filepath.Base(dst))
	}
	jok(w, map[string]any{"saved": saved})
}

func mkdir(w http.ResponseWriter, r *http.Request) {
	var b struct{ Path, Name string }
	json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&b)
	dir, err := safe(b.Path)
	n, err2 := cleanName(b.Name)
	if err != nil || err2 != nil {
		jerr(w, 400, "bad path or name")
		return
	}
	if err := os.Mkdir(filepath.Join(dir, n), 0755); err != nil {
		jerr(w, 409, err.Error())
		return
	}
	jok(w, map[string]bool{"ok": true})
}

func rename(w http.ResponseWriter, r *http.Request) {
	var b struct{ Path, Name, To string }
	json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&b)
	dir, err := safe(b.Path)
	from, err2 := cleanName(b.Name)
	to, err3 := cleanName(b.To)
	if err != nil || err2 != nil || err3 != nil {
		jerr(w, 400, "bad path or name")
		return
	}
	dst := filepath.Join(dir, to)
	if _, e := os.Stat(dst); e == nil {
		jerr(w, 409, "name already exists")
		return
	}
	if err := os.Rename(filepath.Join(dir, from), dst); err != nil {
		jerr(w, 500, err.Error())
		return
	}
	jok(w, map[string]bool{"ok": true})
}

func del(w http.ResponseWriter, r *http.Request) {
	var b struct{ Path, Name string }
	json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&b)
	dir, err := safe(b.Path)
	n, err2 := cleanName(b.Name)
	if err != nil || err2 != nil {
		jerr(w, 400, "bad path or name")
		return
	}
	target := filepath.Join(dir, n)
	fi, err := os.Stat(target)
	if err != nil {
		jerr(w, 404, "not found")
		return
	}
	if fi.IsDir() { // only empty folders; keeps accidents small
		if err := os.Remove(target); err != nil {
			jerr(w, 409, "folder not empty")
			return
		}
	} else if err := os.Remove(target); err != nil {
		jerr(w, 500, err.Error())
		return
	}
	jok(w, map[string]bool{"ok": true})
}

// folders lists every folder under the books folder (for the "upload to" picker).
func folders(w http.ResponseWriter, r *http.Request) {
	out := []string{}
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || len(out) >= 500 {
			return filepath.SkipDir
		}
		if !d.IsDir() || p == root {
			return nil
		}
		n := d.Name()
		if strings.HasPrefix(n, ".") || strings.HasSuffix(n, ".sdr") {
			return filepath.SkipDir
		}
		rel, _ := filepath.Rel(root, p)
		if strings.Count(rel, string(filepath.Separator)) >= 4 {
			return filepath.SkipDir
		}
		out = append(out, "/"+filepath.ToSlash(rel))
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	jok(w, map[string]any{"folders": out})
}

// search finds files and folders by name anywhere under the books folder.
func search(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	type hitT struct {
		Path string `json:"path"`
		Dir  bool   `json:"dir"`
		Size int64  `json:"size"`
	}
	out := []hitT{}
	if q != "" {
		filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || len(out) >= 200 {
				return filepath.SkipDir
			}
			if p == root {
				return nil
			}
			n := d.Name()
			if strings.HasPrefix(n, ".") || strings.HasSuffix(n, ".sdr") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.Contains(strings.ToLower(n), q) {
				rel, _ := filepath.Rel(root, p)
				var sz int64
				if fi, e := d.Info(); e == nil && !d.IsDir() {
					sz = fi.Size()
				}
				out = append(out, hitT{"/" + filepath.ToSlash(rel), d.IsDir(), sz})
			}
			return nil
		})
	}
	jok(w, map[string]any{"hits": out})
}

// move relocates a file or folder into another folder.
func move(w http.ResponseWriter, r *http.Request) {
	var b struct{ Path, Name, To string }
	json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&b)
	from, err := safe(b.Path)
	n, err2 := cleanName(b.Name)
	to, err3 := safe(b.To)
	if err != nil || err2 != nil || err3 != nil {
		jerr(w, 400, "bad path or name")
		return
	}
	src := filepath.Join(from, n)
	if fi, e := os.Stat(to); e != nil || !fi.IsDir() {
		jerr(w, 404, "destination folder not found")
		return
	}
	if src == to || strings.HasPrefix(to+string(filepath.Separator), src+string(filepath.Separator)) {
		jerr(w, 400, "cannot move a folder into itself")
		return
	}
	dst := filepath.Join(to, n)
	if _, e := os.Stat(dst); e == nil {
		jerr(w, 409, "a file with that name already exists there")
		return
	}
	if err := os.Rename(src, dst); err != nil {
		jerr(w, 500, err.Error())
		return
	}
	jok(w, map[string]bool{"ok": true})
}

func download(w http.ResponseWriter, r *http.Request) {
	p, err := safe(r.URL.Query().Get("path"))
	if err != nil {
		jerr(w, 400, err.Error())
		return
	}
	fi, err := os.Stat(p)
	if err != nil || fi.IsDir() {
		jerr(w, 404, "not found")
		return
	}
	if t := mime.TypeByExtension(filepath.Ext(p)); t != "" {
		w.Header().Set("Content-Type", t)
	}
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+strings.ReplaceAll(filepath.Base(p), " ", "%20"))
	http.ServeFile(w, r, p)
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":8080", "listen address")
	rootF := fs.String("root", "/mnt/us", "top folder to serve (the Kindle user storage)")
	pinF := fs.String("pin", "", "PIN required to use the page (empty = open)")
	autoStop := fs.Int("autostop", 0, "stop after this many idle minutes (0 = never)")
	fs.Parse(args)
	var err error
	root, err = filepath.Abs(*rootF)
	if err != nil {
		log.Fatal(err)
	}
	os.MkdirAll(root, 0755)
	pin = *pinF

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		b, _ := webFS.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	})
	mux.HandleFunc("/api/login", login)
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		c := loadConfig()
		dest := "/" + strings.Trim(filepath.ToSlash(c.Dest), "/")
		if p, e := safe(c.Dest); e != nil || func() bool { fi, e := os.Stat(p); return e != nil || !fi.IsDir() }() {
			dest = "/"
		}
		if dest != "/" {
			dest = strings.TrimRight(dest, "/")
		}
		jok(w, map[string]any{"locked": pin != "" && !authed(r), "dest": dest, "allowAll": c.AllowAll, "version": version})
	})
	mux.HandleFunc("/api/list", guard(list))
	mux.HandleFunc("/api/upload", guard(upload))
	mux.HandleFunc("/api/mkdir", guard(mkdir))
	mux.HandleFunc("/api/rename", guard(rename))
	mux.HandleFunc("/api/delete", guard(del))
	mux.HandleFunc("/api/download", guard(download))
	mux.HandleFunc("/api/folders", guard(folders))
	mux.HandleFunc("/api/search", guard(search))
	mux.HandleFunc("/api/move", guard(move))
	mux.HandleFunc("/api/default", guard(func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Path string }
		json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&b)
		p, err := safe(b.Path)
		if fi, e := os.Stat(p); err != nil || e != nil || !fi.IsDir() {
			jerr(w, 400, "folder not found")
			return
		}
		rel, _ := filepath.Rel(root, p)
		if rel == "." {
			rel = ""
		}
		c := loadConfig()
		c.Dest = filepath.ToSlash(rel)
		if saveConfig(c) != nil {
			jerr(w, 500, "could not save")
			return
		}
		jok(w, map[string]string{"dest": "/" + c.Dest})
	}))
	mux.HandleFunc("/api/shutdown", guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			jerr(w, 405, "POST only")
			return
		}
		jok(w, map[string]bool{"ok": true})
		go func() { time.Sleep(400 * time.Millisecond); stopServer(); os.Exit(0) }()
	}))

	log.Printf("serving %s on %s (pin=%v)", root, *addr, pin != "")
	var last int64 = time.Now().Unix()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.StoreInt64(&last, time.Now().Unix())
		mux.ServeHTTP(w, r)
	})
	if *autoStop > 0 {
		go func() {
			for range time.Tick(30 * time.Second) {
				if time.Since(time.Unix(atomic.LoadInt64(&last), 0)) > time.Duration(*autoStop)*time.Minute {
					log.Print("idle, stopping")
					stopServer()
					os.Exit(0)
				}
			}
		}()
	}
	srv := &http.Server{Addr: *addr, Handler: handler, ReadHeaderTimeout: 15e9}
	log.Fatal(srv.ListenAndServe())
}
