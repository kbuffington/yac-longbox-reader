package firstrun

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidate_ValidLibraryDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "library.ydb"), []byte("x"), 0o644); err != nil {
		t.Fatalf("os.WriteFile() error = %v", err)
	}
	if err := validate(dir); err != nil {
		t.Errorf("validate() error = %v, want nil", err)
	}
}

func TestValidate_MissingLibraryYdb(t *testing.T) {
	dir := t.TempDir()
	if err := validate(dir); err == nil {
		t.Error("validate() error = nil, want non-nil (no library.ydb in dir)")
	}
}

func TestDisplayPath_ReturnsParentOfYacreaderlibraryFolder(t *testing.T) {
	got := DisplayPath(filepath.Join("F:", "Comics", "Image", ".yacreaderlibrary"))
	want := filepath.Join("F:", "Comics", "Image")
	if got != want {
		t.Errorf("DisplayPath() = %q, want %q", got, want)
	}
}
