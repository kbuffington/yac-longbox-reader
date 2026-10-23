package archive

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

var samplePageNames = []string{"page1.png", "page2.png", "page3.png", "page10.png", "page20.png"}

// checkSample asserts a's pages are sample.cbz's, in natural order, with
// the non-image entry and directory skipped, and that every page's bytes
// match sample.cbz's.
func checkSample(t *testing.T, a Archive) {
	t.Helper()
	ref, err := OpenZip("testdata/sample.cbz")
	if err != nil {
		t.Fatal(err)
	}
	defer ref.Close()

	pages := a.Pages()
	if len(pages) != len(samplePageNames) {
		t.Fatalf("got %d pages, want %d", len(pages), len(samplePageNames))
	}
	for i, want := range samplePageNames {
		if pages[i].Name != want {
			t.Errorf("pages[%d].Name = %q, want %q", i, pages[i].Name, want)
		}
		got, err := a.PageBytes(i)
		if err != nil {
			t.Fatalf("PageBytes(%d) error = %v", i, err)
		}
		wantBytes, _ := ref.PageBytes(i)
		if !bytes.Equal(got, wantBytes) {
			t.Errorf("PageBytes(%d) differs from sample.cbz's", i)
		}
		if pages[i].Size != int64(len(got)) {
			t.Errorf("pages[%d].Size = %d, want %d", i, pages[i].Size, len(got))
		}
	}
	if _, err := a.PageBytes(len(pages)); err == nil {
		t.Error("PageBytes(out of range) error = nil")
	}
}

// checkConcurrentAndBackward reads pages from several goroutines and in
// reverse -- the prefetcher's access pattern plus a backward jump.
func checkConcurrentAndBackward(t *testing.T, a Archive) {
	t.Helper()
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := len(a.Pages()) - 1; i >= 0; i-- {
				if _, err := a.PageBytes(i); err != nil {
					t.Errorf("PageBytes(%d) error = %v", i, err)
				}
			}
		}()
	}
	wg.Wait()
}

func TestOpen7z_NaturalOrderAndPageBytes(t *testing.T) {
	a, err := Open7z("testdata/sample.cb7")
	if err != nil {
		t.Fatalf("Open7z() error = %v", err)
	}
	defer a.Close()
	checkSample(t, a)
	checkConcurrentAndBackward(t, a)
}

func TestOpenTar_NaturalOrderAndPageBytes(t *testing.T) {
	a, err := OpenTar("testdata/sample.cbt")
	if err != nil {
		t.Fatalf("OpenTar() error = %v", err)
	}
	defer a.Close()
	checkSample(t, a)
	checkConcurrentAndBackward(t, a)
}

func TestOpen7zAndTar_CorruptArchive(t *testing.T) {
	if _, err := Open7z("testdata/corrupt.cb7"); err == nil {
		t.Error("Open7z(corrupt) error = nil")
	}
	if _, err := OpenTar("testdata/corrupt.cbt"); err == nil {
		t.Error("OpenTar(corrupt) error = nil")
	}
}

// A header claiming more data than the file holds must fail at open, not
// allocate the claimed size later.
func TestOpenTar_TruncatedEntry(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{Name: "page1.png", Typeflag: tar.TypeReg, Size: 1 << 30}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "truncated.cbt")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if a, err := OpenTar(path); err == nil {
		a.Close()
		t.Error("OpenTar(truncated) error = nil")
	}
}

func TestOpen_Detects7zAndTarByContent(t *testing.T) {
	cases := []struct{ src, name string }{
		{"sample.cb7", "right.cb7"},
		{"sample.cbt", "right.cbt"},
		{"sample.cb7", "7z-named.cbz"},
		{"sample.cbt", "tar-named.cbr"},
		{"sample.cbz", "zip-named.cb7"},
		{"sample.cbr", "rar-named.cbt"},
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
