package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoad_MissingFile_ReturnsNotOK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does-not-exist.json")
	cfg, ok := Load(path)
	if ok {
		t.Fatalf("Load() ok = true for a missing file, want false (got %+v)", cfg)
	}
}

func TestLoad_CorruptJSON_ReturnsNotOK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{not valid json"), 0o644); err != nil {
		t.Fatalf("os.WriteFile() error = %v", err)
	}
	cfg, ok := Load(path)
	if ok {
		t.Fatalf("Load() ok = true for corrupt JSON, want false (got %+v)", cfg)
	}
}

func TestLoad_EmptyLibrariesList_ReturnsNotOK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"libraries":[]}`), 0o644); err != nil {
		t.Fatalf("os.WriteFile() error = %v", err)
	}
	cfg, ok := Load(path)
	if ok {
		t.Fatalf("Load() ok = true for an empty libraries list, want false (got %+v)", cfg)
	}
}

func TestLoad_LibraryWithEmptyDir_ReturnsNotOK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"libraries":[{"name":"Image","dir":""}]}`), 0o644); err != nil {
		t.Fatalf("os.WriteFile() error = %v", err)
	}
	cfg, ok := Load(path)
	if ok {
		t.Fatalf("Load() ok = true for a library with an empty dir, want false (got %+v)", cfg)
	}
}

// TestLoad_OldFlatLibraryDirField_ReturnsNotOK confirms the deliberate
// no-migration decision: a config written by an older build (a bare
// "libraryDir" field, no "libraries" list) reads as unconfigured rather
// than being silently upgraded -- the Settings dialog opens fresh, same
// as first run.
func TestLoad_OldFlatLibraryDirField_ReturnsNotOK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"libraryDir":"F:\\Comics\\Image\\.yacreaderlibrary"}`), 0o644); err != nil {
		t.Fatalf("os.WriteFile() error = %v", err)
	}
	cfg, ok := Load(path)
	if ok {
		t.Fatalf("Load() ok = true for an old flat-shape config, want false (got %+v)", cfg)
	}
}

func TestActiveLibrary_MatchesActiveLibraryIndex(t *testing.T) {
	cfg := Config{
		Libraries: []LibraryConfig{
			{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
			{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
		},
		ActiveLibraryIndex: 1,
	}
	lib, ok := cfg.ActiveLibrary()
	if !ok {
		t.Fatal("ActiveLibrary() ok = false, want true")
	}
	if lib.Name != "Manga" {
		t.Errorf("ActiveLibrary() = %+v, want the Manga entry", lib)
	}
}

func TestActiveLibrary_ZeroValueIndex_ResolvesToFirst(t *testing.T) {
	cfg := Config{
		Libraries: []LibraryConfig{
			{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
			{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
		},
	}
	lib, ok := cfg.ActiveLibrary()
	if !ok {
		t.Fatal("ActiveLibrary() ok = false, want true")
	}
	if lib.Name != "Image" {
		t.Errorf("ActiveLibrary() = %+v, want Libraries[0] (Image) for the zero-value ActiveLibraryIndex", lib)
	}
}

func TestActiveLibrary_OutOfRangeIndex_FallsBackToFirst(t *testing.T) {
	cfg := Config{
		Libraries:          []LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}},
		ActiveLibraryIndex: 5,
	}
	lib, ok := cfg.ActiveLibrary()
	if !ok {
		t.Fatal("ActiveLibrary() ok = false, want true")
	}
	if lib.Name != "Image" {
		t.Errorf("ActiveLibrary() = %+v, want Libraries[0] fallback for an out-of-range ActiveLibraryIndex", lib)
	}
}

func TestActiveLibrary_NegativeIndex_FallsBackToFirst(t *testing.T) {
	cfg := Config{
		Libraries:          []LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}},
		ActiveLibraryIndex: -1,
	}
	lib, ok := cfg.ActiveLibrary()
	if !ok {
		t.Fatal("ActiveLibrary() ok = false, want true")
	}
	if lib.Name != "Image" {
		t.Errorf("ActiveLibrary() = %+v, want Libraries[0] fallback for a negative ActiveLibraryIndex", lib)
	}
}

func TestActiveLibrary_EmptyLibraries_ReturnsNotOK(t *testing.T) {
	cfg := Config{}
	_, ok := cfg.ActiveLibrary()
	if ok {
		t.Error("ActiveLibrary() ok = true for an empty Libraries list, want false")
	}
}

func TestSave_ThenLoad_RoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	want := Config{
		Libraries:                      []LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}},
		ActiveLibraryIndex:             0,
		WindowWidth:                    1280,
		WindowHeight:                   800,
		WindowMaximized:                true,
		LastFolderPath:                 "/Image/Saga",
		HideDuplicateSeriesNames:       true,
		HideFileExtensions:             true,
		ReaderBackgroundBlack:          true,
		ReaderPageDisplayMode:          2,
		ReaderSpreadAutoDetect:         true,
		ReaderDetectBorders:            true,
		ReaderBorderDetectionSensitive: true,
		ReaderShowProgressRing:         true,
		ReaderShowPageNumber:           true,
		LibraryBlackBackground:         true,
		SelectNextUnreadInFolder:       true,
		Bookmarks: []Bookmark{
			{LibraryDir: `F:\Comics\Image\.yacreaderlibrary`, Path: "/Saga"},
		},
	}

	if err := Save(path, want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	got, ok := Load(path)
	if !ok {
		t.Fatal("Load() ok = false after Save(), want true")
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
}

func TestSave_CreatesParentDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does", "not", "exist", "yet", "config.json")
	if err := Save(path, Config{Libraries: []LibraryConfig{{Dir: "somewhere"}}}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("config file not created: %v", err)
	}
}

func TestPath_UnderUserConfigDir(t *testing.T) {
	p, err := Path()
	if err != nil {
		t.Fatalf("Path() error = %v", err)
	}
	userConfigDir, err := os.UserConfigDir()
	if err != nil {
		t.Skipf("os.UserConfigDir() unavailable in this environment: %v", err)
	}
	wantPrefix := filepath.Join(userConfigDir, "longbox-reader")
	if filepath.Dir(p) != wantPrefix {
		t.Errorf("Path() = %q, want it under %q", p, wantPrefix)
	}
	if filepath.Base(p) != "config.json" {
		t.Errorf("Path() base = %q, want \"config.json\"", filepath.Base(p))
	}
}

func TestBackdropCacheDir_UnderUserCacheDir(t *testing.T) {
	userCacheDir, err := os.UserCacheDir()
	if err != nil {
		t.Skipf("os.UserCacheDir() unavailable in this environment: %v", err)
	}
	want := filepath.Join(userCacheDir, "longbox-reader", "backdrops")
	if got := BackdropCacheDir(); got != want {
		t.Errorf("BackdropCacheDir() = %q, want %q", got, want)
	}
}
