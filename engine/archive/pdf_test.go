package archive

import (
	"path/filepath"
	"sync"
	"testing"
)

func openSamplePdf(t *testing.T) Archive {
	t.Helper()
	a, err := OpenPdf(filepath.Join("testdata", "sample.pdf"))
	if err != nil {
		t.Fatalf("OpenPdf() error = %v", err)
	}
	t.Cleanup(func() { a.Close() })
	return a
}

func TestOpenPdf_PagesInOrder(t *testing.T) {
	pages := openSamplePdf(t).Pages()
	want := []string{"page0001.pdf", "page0002.pdf", "page0003.pdf", "page0004.pdf"}
	if len(pages) != len(want) {
		t.Fatalf("got %d pages, want %d", len(pages), len(want))
	}
	for i, w := range want {
		if pages[i].Name != w {
			t.Errorf("pages[%d].Name = %q, want %q", i, pages[i].Name, w)
		}
	}
}

func TestOpenPdf_PageImageSizeAndPixels(t *testing.T) {
	r := openSamplePdf(t).(PageRenderer)
	cases := []struct {
		page   int
		w, h   int // expected size, +-1 for rounding
		center [3]uint8
	}{
		{0, 1855, 2400, [3]uint8{204, 26, 26}},
		{1, 2400, 1553, [3]uint8{26, 51, 204}},
		{3, 1855, 2400, [3]uint8{229, 140, 140}}, // 50% red over white
	}
	for _, c := range cases {
		img, err := r.PageImage(c.page, 0, 0)
		if err != nil {
			t.Fatalf("PageImage(%d, 0, 0) error = %v", c.page, err)
		}
		b := img.Bounds()
		if abs(b.Dx()-c.w) > 1 || abs(b.Dy()-c.h) > 1 {
			t.Errorf("page %d size = %dx%d, want ~%dx%d", c.page, b.Dx(), b.Dy(), c.w, c.h)
		}
		cr, cg, cb, _ := img.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2).RGBA()
		got := [3]uint8{uint8(cr >> 8), uint8(cg >> 8), uint8(cb >> 8)}
		for k := range got {
			if abs(int(got[k])-int(c.center[k])) > 3 {
				t.Errorf("page %d center = %v, want ~%v", c.page, got, c.center)
				break
			}
		}
	}
}

func TestOpenPdf_VectorPageRendersOnWhite(t *testing.T) {
	img, err := openSamplePdf(t).(PageRenderer).PageImage(2, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Corner is off the diagonal: opaque white, not transparent.
	r, g, b, a := img.At(5, 5).RGBA()
	if r>>8 != 255 || g>>8 != 255 || b>>8 != 255 || a>>8 != 255 {
		t.Errorf("corner = %d,%d,%d,%d, want opaque white", r>>8, g>>8, b>>8, a>>8)
	}
}

func TestOpenPdf_PageBytesIsPNG(t *testing.T) {
	data, err := openSamplePdf(t).PageBytes(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 8 || string(data[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Errorf("PageBytes(0) is not PNG")
	}
}

func TestOpenPdf_OutOfRange(t *testing.T) {
	r := openSamplePdf(t).(PageRenderer)
	for _, i := range []int{-1, 4} {
		if _, err := r.PageImage(i, 0, 0); err == nil {
			t.Errorf("PageImage(%d, 0, 0) should error", i)
		}
	}
}

func TestOpenPdf_Corrupt(t *testing.T) {
	if _, err := OpenPdf(filepath.Join("testdata", "corrupt.pdf")); err == nil {
		t.Fatal("OpenPdf() on corrupt file should return an error")
	}
}

func TestOpenPdf_ClosedArchiveErrors(t *testing.T) {
	a, err := OpenPdf(filepath.Join("testdata", "sample.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.(PageRenderer).PageImage(0, 0, 0); err == nil {
		t.Error("PageImage after Close should error")
	}
	if err := a.Close(); err != nil {
		t.Errorf("second Close() = %v, want nil", err)
	}
}

// Two documents (the pool's max) rendered from many goroutines at once;
// run under verify.ps1 -Race.
func TestOpenPdf_ConcurrentRenders(t *testing.T) {
	docs := []Archive{openSamplePdf(t), openSamplePdf(t)}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			img, err := docs[g%2].(PageRenderer).PageImage(g%3, 0, 0)
			if err != nil {
				t.Errorf("goroutine %d: %v", g, err)
				return
			}
			if img.Bounds().Empty() {
				t.Errorf("goroutine %d: empty image", g)
			}
		}(g)
	}
	wg.Wait()
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func TestOpenPdf_PageImageFitsBox(t *testing.T) {
	r := openSamplePdf(t).(PageRenderer)
	cases := []struct {
		page, maxW, maxH int
		w, h             int // expected, +-1 for rounding
	}{
		{0, 0, 0, 1855, 2400},       // no cap: pdfRenderLongEdge
		{0, 1000, 1000, 773, 1000},  // portrait, height-bound
		{1, 1000, 1000, 1000, 647},  // wide, width-bound
		{0, 1000, 4000, 1000, 1294}, // fit-width-shaped cap
	}
	for _, c := range cases {
		img, err := r.PageImage(c.page, c.maxW, c.maxH)
		if err != nil {
			t.Fatalf("PageImage(%d, %d, %d) error = %v", c.page, c.maxW, c.maxH, err)
		}
		b := img.Bounds()
		if abs(b.Dx()-c.w) > 1 || abs(b.Dy()-c.h) > 1 {
			t.Errorf("PageImage(%d, %d, %d) = %dx%d, want ~%dx%d", c.page, c.maxW, c.maxH, b.Dx(), b.Dy(), c.w, c.h)
		}
	}
}
