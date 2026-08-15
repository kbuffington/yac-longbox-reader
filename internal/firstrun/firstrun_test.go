package firstrun

import (
	"os"
	"path/filepath"
	"testing"
)

// TestResolveLibraryDir_PickedIsYacreaderlibraryFolder confirms that
// picking the hidden .yacreaderlibrary folder directly (library.ydb
// sitting inside it) resolves to that same folder, unchanged.
func TestResolveLibraryDir_PickedIsYacreaderlibraryFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "library.ydb"), []byte("x"), 0o644); err != nil {
		t.Fatalf("os.WriteFile() error = %v", err)
	}
	got, err := resolveLibraryDir(dir)
	if err != nil {
		t.Fatalf("resolveLibraryDir() error = %v, want nil", err)
	}
	if got != dir {
		t.Errorf("resolveLibraryDir() = %q, want %q (unchanged)", got, dir)
	}
}

// TestResolveLibraryDir_PickedIsParentFolder confirms picking the 
// parent of the hidden .yacreaderlibrary folder resolves to that 
// nested .yacreaderlibrary folder.
func TestResolveLibraryDir_PickedIsParentFolder(t *testing.T) {
	parent := t.TempDir()
	nested := filepath.Join(parent, ".yacreaderlibrary")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("os.MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(nested, "library.ydb"), []byte("x"), 0o644); err != nil {
		t.Fatalf("os.WriteFile() error = %v", err)
	}
	got, err := resolveLibraryDir(parent)
	if err != nil {
		t.Fatalf("resolveLibraryDir() error = %v, want nil", err)
	}
	if got != nested {
		t.Errorf("resolveLibraryDir() = %q, want %q (the nested .yacreaderlibrary folder)", got, nested)
	}
}

// TestResolveLibraryDir_NeitherShapeMatches confirms a folder that's
// neither a .yacreaderlibrary folder itself nor the parent of one is
// rejected.
func TestResolveLibraryDir_NeitherShapeMatches(t *testing.T) {
	dir := t.TempDir()
	if _, err := resolveLibraryDir(dir); err == nil {
		t.Error("resolveLibraryDir() error = nil, want non-nil (no library.ydb anywhere relevant)")
	}
}

func TestDisplayPath_ReturnsParentOfYacreaderlibraryFolder(t *testing.T) {
	got := DisplayPath(filepath.Join("F:", "Comics", "Image", ".yacreaderlibrary"))
	want := filepath.Join("F:", "Comics", "Image")
	if got != want {
		t.Errorf("DisplayPath() = %q, want %q", got, want)
	}
}
