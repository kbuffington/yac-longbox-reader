// Package config persists this app's own local settings -- separate from
// library.ydb and the progress store -- as a small JSON file in the OS
// user-config directory.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Config is this app's local settings: the configured .yacreaderlibrary
// directory path (not the library.ydb file path, and not its parent) and
// the last window size. No window *position* field -- Fyne's standard
// desktop API doesn't expose a reliable cross-platform way to get/set
// window position, only size, so persisting one wouldn't be usable.
type Config struct {
	LibraryDir     string `json:"libraryDir"`
	WindowWidth    int    `json:"windowWidth,omitempty"`
	WindowHeight   int    `json:"windowHeight,omitempty"`
	LastFolderPath string `json:"lastFolderPath,omitempty"`
}

// Path returns this app's config file path in the OS user-config
// directory. Does not check whether the file or its parent directory
// actually exist yet.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("determine user config dir: %w", err)
	}
	return filepath.Join(dir, "longbox-reader", "config.json"), nil
}

// Load reads and parses the config file at path. Any failure -- the file
// doesn't exist yet (first run), its contents are corrupt, or LibraryDir
// is empty -- collapses to ok=false: per the design spec, "if missing or
// invalid, the first-run picker runs." There is no case where this
// function should be treated as a fatal error by its caller.
func Load(path string) (cfg Config, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, false
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, false
	}
	if cfg.LibraryDir == "" {
		return Config{}, false
	}
	return cfg, true
}

// Save writes cfg to path as indented JSON, creating path's parent
// directory if it doesn't exist yet.
func Save(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write config file: %w", err)
	}
	return nil
}
