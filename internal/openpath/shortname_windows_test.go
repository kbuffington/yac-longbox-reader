package openpath

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"

	"longbox-reader/internal/config"
)

// A path through an 8.3 short name (e.g. CI's C:\Users\RUNNER~1\...) to a
// file that doesn't exist must still classify: EvalSymlinks only expands
// short names on paths that exist.
func TestClassify_ShortNameToMissingFile(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Long Comics Folder")
	if err := os.MkdirAll(filepath.Join(root, "A"), 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, windows.MAX_PATH)
	n, err := windows.GetShortPathName(p, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		t.Skipf("GetShortPathName: %v", err)
	}
	short := windows.UTF16ToString(buf[:n])
	if filepath.Base(short) == filepath.Base(root) {
		t.Skip("8.3 names disabled on this volume")
	}

	got, ok := Classify([]config.LibraryConfig{lib(root)}, filepath.Join(short, "A", "missing.cbz"))
	if !ok {
		t.Fatalf("ok = false for short path %q", short)
	}
	if got.FolderPath != "/A" || got.FileName != "missing.cbz" {
		t.Errorf("got %+v, want folder /A file missing.cbz", got)
	}
}
