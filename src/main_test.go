package main

import (
	"path/filepath"
	"testing"
)

func TestSafeStaysInsideRoot(t *testing.T) {
	root = "/srv/books"
	for _, in := range []string{"../../etc/passwd", "/../..", "a/../../b", ""} {
		p, err := safe(in)
		if err != nil {
			continue
		}
		if p != root && filepath.Dir(p)[:len(root)] != root {
			t.Errorf("safe(%q) escaped root: %s", in, p)
		}
	}
}

func TestCleanName(t *testing.T) {
	for _, bad := range []string{"", ".", "..", ".hidden", "a/.."} {
		if n, err := cleanName(bad); err == nil && (n == "" || n[0] == '.') {
			t.Errorf("cleanName(%q) accepted %q", bad, n)
		}
	}
	if n, err := cleanName("dir/My Book.epub"); err != nil || n != "My Book.epub" {
		t.Errorf("got %q, %v", n, err)
	}
}

func TestConfigMigration(t *testing.T) {
	dir = t.TempDir()
	saveConfig(Config{Dest: "Manga", PinMode: "random"}) // Ver 0 = pre-1.1 file
	if c := loadConfig(); c.Dest != "documents/Manga" || c.Ver != 2 {
		t.Errorf("migration: %+v", c)
	}
}
