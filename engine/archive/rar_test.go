package archive

import "testing"

func TestOpenRar_NaturalOrderAndPageBytes(t *testing.T) {
	a, err := OpenRar("testdata/sample.cbr")
	if err != nil {
		t.Fatalf("OpenRar() error = %v", err)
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

	data, err := a.PageBytes(2)
	if err != nil {
		t.Fatalf("PageBytes(2) error = %v", err)
	}
	if len(data) != 81 {
		t.Errorf("PageBytes(2) length = %d, want 81", len(data))
	}
}

func TestOpenRar_CorruptArchive(t *testing.T) {
	if _, err := OpenRar("testdata/corrupt.cbr"); err == nil {
		t.Fatal("OpenRar() on corrupt file should return an error")
	}
}
