package openpath

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"longbox-reader/internal/config"
)

func mkdirs(t *testing.T, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func lib(root string) config.LibraryConfig {
	return config.LibraryConfig{Name: filepath.Base(root), Dir: filepath.Join(root, ".yacreaderlibrary")}
}

func TestClassify(t *testing.T) {
	base := t.TempDir()
	comics := filepath.Join(base, "Comics")
	comics2 := filepath.Join(base, "Comics2")
	inner := filepath.Join(comics, "Inner")
	outside := filepath.Join(base, "Elsewhere")
	mkdirs(t, filepath.Join(comics, "A", "B"), filepath.Join(inner, "X"), comics2, outside)

	libs := []config.LibraryConfig{lib(comics2), lib(comics), lib(inner)}

	tests := []struct {
		name       string
		path       string
		wantOK     bool
		wantLib    int
		wantFolder string
	}{
		{"root file", filepath.Join(comics, "x.cbz"), true, 1, "/"},
		{"nested", filepath.Join(comics, "A", "B", "x.cbz"), true, 1, "/A/B"},
		{"different case", filepath.Join(strings.ToUpper(comics), "A", "x.cbz"), true, 1, "/A"},
		{"sibling prefix", filepath.Join(comics2, "x.cbz"), true, 0, "/"},
		{"nested library wins", filepath.Join(inner, "X", "x.cbz"), true, 2, "/X"},
		{"outside", filepath.Join(outside, "x.cbz"), false, 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Classify(libs, tt.path)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if got.Library != tt.wantLib || !strings.EqualFold(got.FolderPath, tt.wantFolder) || got.FileName != "x.cbz" {
				t.Errorf("got %+v, want library %d folder %q file x.cbz", got, tt.wantLib, tt.wantFolder)
			}
		})
	}
}
