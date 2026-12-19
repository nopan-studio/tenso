package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Trusted devices: a browser that logged in with "remember this device" keeps a long-lived
// token. Tokens live in <dir>/trusted.json so they survive restarts, and the Kindle's
// Settings screen can wipe them. The PIN itself changes every start; trusted devices skip it.

type trustedDev struct {
	Added int64  `json:"added"`
	Agent string `json:"agent"`
}

var (
	tMu    sync.Mutex
	tCache map[string]trustedDev
	tMod   time.Time
)

func trustedFile() string { return filepath.Join(dir, "trusted.json") }

func loadTrusted() map[string]trustedDev {
	tMu.Lock()
	defer tMu.Unlock()
	fi, err := os.Stat(trustedFile())
	if err != nil {
		tCache, tMod = map[string]trustedDev{}, time.Time{}
		return tCache
	}
	if tCache != nil && fi.ModTime().Equal(tMod) {
		return tCache
	}
	m := map[string]trustedDev{}
	if b, err := os.ReadFile(trustedFile()); err == nil {
		json.Unmarshal(b, &m)
	}
	tCache, tMod = m, fi.ModTime()
	return m
}

func saveTrusted(m map[string]trustedDev) {
	tMu.Lock()
	defer tMu.Unlock()
	os.MkdirAll(dir, 0755)
	b, _ := json.Marshal(m)
	tmp := trustedFile() + ".tmp"
	if os.WriteFile(tmp, b, 0600) == nil {
		os.Rename(tmp, trustedFile())
	}
	tCache = nil
}

func addTrusted(tok, agent string) {
	m := loadTrusted()
	nm := map[string]trustedDev{tok: {time.Now().Unix(), agent}}
	for k, v := range m {
		if time.Since(time.Unix(v.Added, 0)) < 90*24*time.Hour {
			nm[k] = v
		}
	}
	saveTrusted(nm)
}

func isTrusted(tok string) bool {
	if !loadConfig().RememberClients {
		return false
	}
	v, ok := loadTrusted()[tok]
	return ok && time.Since(time.Unix(v.Added, 0)) < 90*24*time.Hour
}

func trustedCount() int { return len(loadTrusted()) }

func forgetAllTrusted() { saveTrusted(map[string]trustedDev{}) }
