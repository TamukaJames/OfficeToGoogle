package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// These can be baked in at build time:
//
//	go build -ldflags "-X main.builtinClientID=... -X main.builtinClientSecret=..."
//
// otherwise they are read from config.json next to the .exe.
var (
	builtinClientID     string
	builtinClientSecret string
)

type config struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	DriveFolder  string `json:"drive_folder"`
}

type state struct {
	FolderID string            `json:"folder_id"`
	Files    map[string]string `json:"files"` // path|size|mtime -> Google file id
}

func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

func dataDir() string {
	base := os.Getenv("APPDATA")
	if base == "" {
		base, _ = os.UserConfigDir()
	}
	d := filepath.Join(base, appName)
	_ = os.MkdirAll(d, 0o700)
	return d
}

func loadConfig() (config, error) { return loadConfigFrom(exeDir()) }

func loadConfigFrom(dir string) (config, error) {
	cfg := config{ClientID: builtinClientID, ClientSecret: builtinClientSecret}
	if b, err := os.ReadFile(filepath.Join(dir, "config.json")); err == nil {
		var fileCfg config
		if err := json.Unmarshal(b, &fileCfg); err != nil {
			return cfg, fmt.Errorf("config.json is not valid JSON: %w", err)
		}
		if fileCfg.ClientID != "" {
			cfg.ClientID, cfg.ClientSecret = fileCfg.ClientID, fileCfg.ClientSecret
		}
		cfg.DriveFolder = fileCfg.DriveFolder
	}
	if cfg.DriveFolder == "" {
		cfg.DriveFolder = "Opened from PC"
	}
	if cfg.ClientID == "" {
		return cfg, fmt.Errorf("no Google client ID found.\n\nPut config.json (with client_id and client_secret) in:\n%s", dir)
	}
	return cfg, nil
}

func loadState() *state {
	st := &state{Files: map[string]string{}}
	if b, err := os.ReadFile(filepath.Join(dataDir(), "state.json")); err == nil {
		_ = json.Unmarshal(b, st)
	}
	if st.Files == nil {
		st.Files = map[string]string{}
	}
	return st
}

func saveState(st *state) error {
	b, _ := json.MarshalIndent(st, "", "  ")
	return os.WriteFile(filepath.Join(dataDir(), "state.json"), b, 0o600)
}
