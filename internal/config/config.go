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

// LibraryConfig is one configured library: its .yacreaderlibrary directory
// path (not the library.ydb file path, and not its parent -- same meaning
// as this package's old, now-removed, flat LibraryDir field) and a
// user-editable friendly name (may be empty; callers displaying it fall
// back to the path).
type LibraryConfig struct {
	Name string `json:"name"`
	Dir  string `json:"dir"`
}

// Config is this app's local settings: the configured libraries and the
// last window size/maximize state. Libraries currently only ever holds
// zero or one entry -- there is no "add library"/switcher UI yet, so
// Libraries[0] (when present) is simply the active library. A future
// multi-library feature would add an explicit "which one is active"
// field; that isn't modeled yet since nothing can exercise it. No window
// *position* field -- Fyne's standard desktop API doesn't expose a
// reliable cross-platform way to get/set window position, only size, so
// persisting one wouldn't be usable. WindowMaximized is set only where a
// native implementation exists to detect/restore real OS-level maximize
// (currently Windows only -- see
// cmd/longbox-reader/windowplacement_windows.go); elsewhere it just stays
// false, which is a harmless no-op on startup. WindowWidth/WindowHeight
// always store the *normal* (non-maximized) size regardless of
// WindowMaximized, so the OS's own "Restore" title bar button has a real,
// correct size to return to. HideDuplicateSeriesNames is the Library
// view's "Hide duplicate series names on issues" setting -- see
// internal/seriesname for the stripping algorithm it controls.
// HideFileExtensions is the Library view's "Hide file extensions on
// issues" setting; unlike every other field here, cmd/longbox-reader's
// main() seeds this one to true (not Go's bool zero value) the first
// time Settings is ever shown for a brand new install -- see main's
// comment at that call site. ReaderBackgroundWhite is the Reader view's
// Reading Settings "Background color" toggle: false (the zero value, so
// also whatever an existing config.json without this key reads as)
// means black, true means white -- chosen specifically so the "default
// to black" requirement falls out of Go's ordinary zero value, unlike
// HideFileExtensions above, with no first-run special-casing needed.
// ReaderPageDisplayMode is the reading top bar's pages-per-screen dropdown
// (see internal/reader's dropdown.go/topbar.go/spread.go): 0 (the zero
// value) means single-page, 1 means two-page, 2 means two-page-with-cover
// -- same zero-value-falls-out reasoning as ReaderBackgroundWhite, mirrored
// by internal/reader.PageDisplayMode's own constants at the package
// boundary (see cmd/longbox-reader/main.go, which casts between the two --
// this package deliberately stores a plain int rather than importing
// internal/reader's type, to keep this a leaf package). Replaces an older
// build's bool-shaped "readerTwoPageMode" key with no migration, same
// deliberate no-migration precedent as Load's old flat "libraryDir" field:
// an existing "2 pages" selection silently resets to "1 page" once after
// upgrading (see docs/superpowers/specs/2026-08-06-reader-two-page-spread-design.md).
// ReaderSpreadAutoDetect is the Reading Settings "Auto-detect double-page
// spreads" checkbox (see internal/reader's spread.go/view_autodetect.go):
// natural polarity, same shape as HideFileExtensions above (not
// ReaderBackgroundWhite's own natural-polarity choice of which state gets
// named "the zero value") -- cmd/longbox-reader's main() seeds this one
// to true only for a brand new install, same call site as
// HideFileExtensions. An existing user upgrading keeps Go's zero value
// false (the key is simply absent from their config.json) until they
// turn it on themselves -- deliberate opt-in, not a silent behavior
// change on upgrade (see
// docs/superpowers/specs/2026-08-07-reader-auto-detect-double-page-spreads-design.md).
// ReaderDetectBorders is the Reading Settings "Detect page borders"
// checkbox (see internal/reader's borders.go/view.go): zero value false
// = off, matching the requested default, so unlike
// ReaderSpreadAutoDetect/HideFileExtensions this field needs no
// brand-new-install seeding -- Go's own zero value already is the
// wanted default, for both new installs and existing users upgrading
// (see docs/superpowers/specs/2026-08-11-reader-detect-page-borders-design.md).
// ReaderBorderDetectionSensitive is the Reading Settings "Border
// sensitivity" Standard/Sensitive toggle (see internal/reader's
// borders.go/readingsettings.go): zero value false = Standard, matching
// ReaderDetectBorders' cropping behavior exactly as it shipped -- no
// seeding needed, same reasoning as ReaderDetectBorders itself. true =
// Sensitive, a stricter color-tolerance/match-fraction preset that
// requires much stronger evidence before cropping, trading some
// under-cropping on ambiguous pages for much less risk of cropping into
// real art. ReaderShowProgressRing is the Reading Settings "Show
// circular progress bar" checkbox (see internal/reader's
// progressring.go/readingsettings.go): an always-visible page-progress
// ring in the bottom-right corner of the Reader screen.
// Seeded true for brand-new installs (see cmd/longbox-reader/main.go's
// new-install branch).
type Config struct {
	Libraries                      []LibraryConfig `json:"libraries"`
	WindowWidth                    int             `json:"windowWidth,omitempty"`
	WindowHeight                   int             `json:"windowHeight,omitempty"`
	WindowMaximized                bool            `json:"windowMaximized,omitempty"`
	LastFolderPath                 string          `json:"lastFolderPath,omitempty"`
	HideDuplicateSeriesNames       bool            `json:"hideDuplicateSeriesNames,omitempty"`
	HideFileExtensions             bool            `json:"hideFileExtensions,omitempty"`
	ReaderBackgroundWhite          bool            `json:"readerBackgroundWhite,omitempty"`
	ReaderPageDisplayMode          int             `json:"readerPageDisplayMode,omitempty"`
	ReaderSpreadAutoDetect         bool            `json:"readerSpreadAutoDetect,omitempty"`
	ReaderDetectBorders            bool            `json:"readerDetectBorders,omitempty"`
	ReaderBorderDetectionSensitive bool            `json:"readerBorderDetectionSensitive,omitempty"`
	ReaderShowProgressRing         bool            `json:"readerShowProgressRing,omitempty"`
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
// doesn't exist yet (first run), its contents are corrupt, the libraries
// list is empty, or its first entry has an empty Dir -- collapses to
// ok=false: per the design spec, "if missing or invalid, the first-run
// picker runs." There is no case where this function should be treated as
// a fatal error by its caller. Deliberately no migration from an older
// build's flat "libraryDir" field: that shape has no "libraries" key at
// all, so it falls straight into the empty-list case below and reads as
// unconfigured, same as first run.
func Load(path string) (cfg Config, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, false
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, false
	}
	if len(cfg.Libraries) == 0 || cfg.Libraries[0].Dir == "" {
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
