package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Config is edited from the Tenso screen on the Kindle and read live by the server.
type Config struct {
	Dest            string `json:"dest"`       // default upload folder, relative to the books folder
	AllowAll        bool   `json:"allow_all"`  // accept any file type
	PinMode         string `json:"pin_mode"`   // random | fixed | off
	FixedPin        string `json:"fixed_pin"`  // 4 digits, used when pin_mode is fixed
	Port            int    `json:"port"`       // 0 = automatic
	KeepAwake       bool   `json:"keep_awake"` // stop the Kindle sleeping while Tenso runs
	AutoStop        int    `json:"auto_stop"`  // minutes idle before the server stops, 0 = never
	Ver             int    `json:"ver"`
	RememberClients bool   `json:"remember_clients"` // trusted devices skip the PIN
}

func defaultConfig() Config {
	return Config{PinMode: "random", KeepAwake: true, RememberClients: true}
}

func configFile() string { return filepath.Join(dir, "config.json") }

func loadConfig() Config {
	c := defaultConfig()
	if b, err := os.ReadFile(configFile()); err == nil {
		c.Ver = 0
		json.Unmarshal(b, &c)
		if c.Ver < 2 { // older versions served only the documents folder
			c.Dest = strings.Trim("documents/"+strings.Trim(c.Dest, "/"), "/")
			c.Ver = 2
		}
	} else {
		c.Dest, c.Ver = "documents", 2
	}
	switch c.PinMode {
	case "random", "fixed", "off":
	default:
		c.PinMode = "random"
	}
	if c.PinMode == "fixed" && len(c.FixedPin) != 4 {
		c.PinMode = "random"
	}
	return c
}

func saveConfig(c Config) error {
	os.MkdirAll(dir, 0755)
	b, _ := json.MarshalIndent(c, "", "  ")
	tmp := configFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, configFile())
}
