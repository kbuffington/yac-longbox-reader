package localscan

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScan_ReportsOnlyUnknownDirsAndComicFiles(t *testing.T) {
	dir := t.TempDir()
	mustMkdir(t, filepath.Join(dir, "KnownSeries"))
	mustMkdir(t, filepath.Join(dir, "NewSeries"))
	mustWriteFile(t, filepath.Join(dir, "Known 01.cbz"), "known")
	mustWriteFile(t, filepath.Join(dir, "New 01.cbz"), "new")
	mustWriteFile(t, filepath.Join(dir, "New 02.cbr"), "new")
	mustWriteFile(t, filepath.Join(dir, "readme.txt"), "not a comic")

	res, err := Scan(dir, map[string]bool{"KnownSeries": true}, map[string]bool{"Known 01.cbz": true})
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(res.Dirs) != 1 || res.Dirs[0] != "NewSeries" {
		t.Errorf("Dirs = %v, want [NewSeries]", res.Dirs)
	}
	if len(res.Files) != 2 || !containsFile(res.Files, "New 01.cbz") || !containsFile(res.Files, "New 02.cbr") {
		t.Errorf("Files = %v, want [New 01.cbz New 02.cbr]", res.Files)
	}
}

func TestScan_EverythingKnown_ReportsNothing(t *testing.T) {
	dir := t.TempDir()
	mustMkdir(t, filepath.Join(dir, "KnownSeries"))
	mustWriteFile(t, filepath.Join(dir, "Known 01.cbz"), "known")

	res, err := Scan(dir, map[string]bool{"KnownSeries": true}, map[string]bool{"Known 01.cbz": true})
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(res.Dirs) != 0 || len(res.Files) != 0 {
		t.Errorf("Result = %+v, want empty", res)
	}
}

func TestScan_EmptyKnownSets_ReportsEverything(t *testing.T) {
	dir := t.TempDir()
	mustMkdir(t, filepath.Join(dir, "Sub"))
	mustWriteFile(t, filepath.Join(dir, "Issue 01.cbz"), "x")

	res, err := Scan(dir, nil, nil)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(res.Dirs) != 1 || res.Dirs[0] != "Sub" {
		t.Errorf("Dirs = %v, want [Sub]", res.Dirs)
	}
	if len(res.Files) != 1 || res.Files[0].Name != "Issue 01.cbz" {
		t.Errorf("Files = %v, want [Issue 01.cbz]", res.Files)
	}
}

func TestScan_UnreadableDir_ReturnsZeroResultNoError(t *testing.T) {
	res, err := Scan(filepath.Join(t.TempDir(), "does-not-exist"), nil, nil)
	if err != nil {
		t.Fatalf("Scan() error = %v, want nil (a missing/unreadable dir reports nothing, not an error)", err)
	}
	if len(res.Dirs) != 0 || len(res.Files) != 0 {
		t.Errorf("Result = %+v, want empty", res)
	}
}

// TestScan_SkipsDotPrefixedDirectories guards against the real bug a plan
// review caught: a library root's ".yacreaderlibrary" metadata folder is a
// direct sibling of the real comic folders on disk, so without this
// exclusion every root-level Scan would report it as a spurious unindexed
// folder.
func TestScan_SkipsDotPrefixedDirectories(t *testing.T) {
	dir := t.TempDir()
	mustMkdir(t, filepath.Join(dir, ".yacreaderlibrary"))
	mustMkdir(t, filepath.Join(dir, "Saga"))

	res, err := Scan(dir, map[string]bool{"Saga": true}, nil)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(res.Dirs) != 0 {
		t.Errorf("Dirs = %v, want empty (.yacreaderlibrary must be skipped, Saga is already known)", res.Dirs)
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
}

func mustWriteFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func containsFile(files []ScannedFile, name string) bool {
	for _, f := range files {
		if f.Name == name {
			return true
		}
	}
	return false
}
