package archive

import "testing"

func TestOpenZip_NaturalOrderAndPageBytes(t *testing.T) {
	a, err := OpenZip("testdata/sample.cbz")
	if err != nil {
		t.Fatalf("OpenZip() error = %v", err)
	}
	defer a.Close()

	pages := a.Pages()
	wantNames := []string{"page1.png", "page2.png", "page3.png", "page10.png", "page20.png"}
	if len(pages) != len(wantNames) {
		t.Fatalf("got %d pages, want %d", len(pages), len(wantNames))
	}
	for i, want := range wantNames {
		if pages[i].Name != want {
			t.Errorf("pages[%d].Name = %q, want %q", i, pages[i].Name, want)
		}
	}

	data, err := a.PageBytes(0)
	if err != nil {
		t.Fatalf("PageBytes(0) error = %v", err)
	}
	if len(data) != 80 {
		t.Errorf("PageBytes(0) length = %d, want 80", len(data))
	}
}

func TestOpenZip_CorruptArchive(t *testing.T) {
	if _, err := OpenZip("testdata/corrupt.cbz"); err == nil {
		t.Fatal("OpenZip() on corrupt file should return an error")
	}
}
