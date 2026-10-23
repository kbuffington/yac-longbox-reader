package archive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// copyAs copies testdata/src into a temp dir under name, so a test can
// give an archive the wrong extension.
func copyAs(t *testing.T, src, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", src))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOpen_DetectsByContentNotExtension(t *testing.T) {
	cases := []struct{ src, name string }{
		{"sample.cbz", "right.cbz"},
		{"sample.cbr", "right.cbr"},
		{"sample.cbz", "zip-named.cbr"},
		{"sample.cbr", "rar-named.cbz"},
	}
	for _, c := range cases {
		a, err := Open(copyAs(t, c.src, c.name))
		if err != nil {
			t.Errorf("%s as %s: Open() error = %v", c.src, c.name, err)
			continue
		}
		if n := len(a.Pages()); n != 5 {
			t.Errorf("%s as %s: %d pages, want 5", c.src, c.name, n)
		}
		a.Close()
	}
}

// Unrecognized content falls back to the extension's opener, so its
// error still names the expected format.
func TestOpen_UnknownContent_FallsBackToExtension(t *testing.T) {
	_, err := Open(copyAs(t, "corrupt.cbz", "x.cbz"))
	if err == nil || !strings.Contains(err.Error(), "cbz") {
		t.Errorf("corrupt .cbz: err = %v, want a cbz open error", err)
	}
	_, err = Open(copyAs(t, "corrupt.cbr", "x.cbr"))
	if err == nil || !strings.Contains(err.Error(), "cbr") {
		t.Errorf("corrupt .cbr: err = %v, want a cbr open error", err)
	}
	_, err = Open(copyAs(t, "corrupt.cbt", "x.cbt"))
	if err == nil || !strings.Contains(err.Error(), "cbt") {
		t.Errorf("corrupt .cbt: err = %v, want a cbt open error", err)
	}
}

func TestOpen_MissingFile(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "nope.cbz")); err == nil {
		t.Error("Open(missing) error = nil")
	}
}

func TestOpen_DetectsPdfByContent(t *testing.T) {
	for _, name := range []string{"right.pdf", "pdf-named.cbz", "pdf-named.cbr"} {
		a, err := Open(copyAs(t, "sample.pdf", name))
		if err != nil {
			t.Errorf("sample.pdf as %s: Open() error = %v", name, err)
			continue
		}
		if _, ok := a.(PageRenderer); !ok {
			t.Errorf("sample.pdf as %s: not opened as PDF", name)
		}
		a.Close()
	}
}
