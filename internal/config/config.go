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

// Bookmark is one bookmarked folder: which library it belongs to (by
// Dir, matching LibraryConfig's own Dir convention) and the
// folder's Path within that library's tree (yacreader.Folder.Path's
// format, e.g. "/A/B" -- not an OS filesystem path). New bookmarks are
// inserted at index 0 of Config.Bookmarks (most-recently-added first).
type Bookmark struct {
	LibraryDir string `json:"libraryDir"`
	Path       string `json:"path"`
}

// Config is this app's local settings: the configured libraries and the
// last window size/maximize state. Libraries holds every configured
// library; ActiveLibraryIndex is a 0-based index into Libraries naming
// which one is active -- see ActiveLibrary(), which resolves it (falling
// back to Libraries[0] for an out-of-range value) and is what every other
// package should call rather than reading Libraries directly. No window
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
// issues" setting; defaults to true (not Go's bool zero value) the first
// time Settings is ever shown for a brand new install -- see main's
// comment at that call site. ReaderBackgroundBlack is the Reader view's
// Reading Settings "Background color" toggle: true = black, false =
// white. brand-new-install seeds to true.
// ReaderPageDisplayMode is the reading top bar's pages-per-screen dropdown
// (see internal/reader's dropdown.go/topbar.go/spread.go): 0 (the zero
// value) means single-page, 1 means two-page, 2 means two-page-with-cover.
// This package deliberately stores a plain int rather than
// importing internal/reader's type, to keep this a leaf package. See
// docs/superpowers/specs/2026-08-06-reader-two-page-spread-design.md for more.
// ReaderSpreadAutoDetect is the Reading Settings "Auto-detect double-page
// spreads" checkbox (see internal/reader's spread.go/view_autodetect.go):
// natural polarity, same shape as HideFileExtensions/ReaderBackgroundBlack
// above -- cmd/longbox-reader's main() seeds this one to true only for a
// brand new install, same call site as HideFileExtensions. An existing
// user upgrading keeps Go's zero value false (the key is simply absent
// from their config.json) until they turn it on themselves -- deliberate
// opt-in, not a silent behavior change on upgrade (see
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
// new-install branch). ReaderShowPageNumber is the Reading Settings
// "Always show page number" checkbox: the current page number centered
// inside that same ring. Also seeded true for brand-new installs only --
// existing configs upgrading without the field simply get Go's zero
// value (false) rather than any migration. LibraryBlackBackground is the Settings dialog's
// "Background color" Black/White toggle for the Library view.
// SelectNextUnreadInFolder is the Settings dialog's "Select next unread
// in folder" checkbox: zero value false = off (the default), no seeding
// needed. ReaderContinueToNextIssue is the "Auto-continue to next issue"
// checkbox (see internal/reader's view.go). Seeded true for brand-new
// installs only, same as ReaderShowProgressRing/ReaderShowPageNumber.
type Config struct {
	Libraries                      []LibraryConfig `json:"libraries"`
	ActiveLibraryIndex             int             `json:"activeLibraryIndex,omitempty"`
	WindowWidth                    int             `json:"windowWidth,omitempty"`
	WindowHeight                   int             `json:"windowHeight,omitempty"`
	WindowMaximized                bool            `json:"windowMaximized,omitempty"`
	LastFolderPath                 string          `json:"lastFolderPath,omitempty"`
	HideDuplicateSeriesNames       bool            `json:"hideDuplicateSeriesNames,omitempty"`
	HideFileExtensions             bool            `json:"hideFileExtensions,omitempty"`
	ReaderBackgroundBlack          bool            `json:"readerBackgroundBlack,omitempty"`
	ReaderPageDisplayMode          int             `json:"readerPageDisplayMode,omitempty"`
	ReaderSpreadAutoDetect         bool            `json:"readerSpreadAutoDetect,omitempty"`
	ReaderDetectBorders            bool            `json:"readerDetectBorders,omitempty"`
	ReaderBorderDetectionSensitive bool            `json:"readerBorderDetectionSensitive,omitempty"`
	ReaderShowProgressRing         bool            `json:"readerShowProgressRing,omitempty"`
	ReaderShowPageNumber           bool            `json:"readerShowPageNumber,omitempty"`
	ReaderContinueToNextIssue      bool            `json:"readerContinueToNextIssue,omitempty"`
	LibraryBlackBackground         bool            `json:"libraryBlackBackground,omitempty"`
	SelectNextUnreadInFolder       bool            `json:"selectNextUnreadInFolder,omitempty"`
	Bookmarks                      []Bookmark      `json:"bookmarks,omitempty"`
}

// ActiveLibrary returns c.Libraries[c.ActiveLibraryIndex], falling back to
// Libraries[0] if ActiveLibraryIndex is out of range (negative, or past
// the end -- e.g. a stale index left over from a deleted library, or
// hand-edited JSON). ok is false only when Libraries itself is empty.
func (c Config) ActiveLibrary() (lib LibraryConfig, ok bool) {
	if c.ActiveLibraryIndex >= 0 && c.ActiveLibraryIndex < len(c.Libraries) {
		return c.Libraries[c.ActiveLibraryIndex], true
	}
	if len(c.Libraries) > 0 {
		return c.Libraries[0], true
	}
	return LibraryConfig{}, false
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
// list is empty, or ActiveLibrary() resolves to an entry with an empty
// Dir -- collapses to ok=false: per the design spec, "if missing or
// invalid, the first-run picker runs." There is no case where this
// function should be treated as a fatal error by its caller. Deliberately
// no migration from an older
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
	lib, ok := cfg.ActiveLibrary()
	if !ok || lib.Dir == "" {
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
