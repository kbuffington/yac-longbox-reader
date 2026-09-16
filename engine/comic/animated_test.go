package comic

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIsAnimatedPageName(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"page1.gif", true},
		{"page1.GIF", true},
		{"folder/page1.gif", true},
		{"page1.png", false},
		{"page1.jpg", false},
		{"page1.gif.png", false},
	}
	for _, c := range cases {
		if got := isAnimatedPageName(c.name); got != c.want {
			t.Errorf("isAnimatedPageName(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}

// testGIFBytes returns w x h multi-frame GIF-encoded bytes (frames >= 1),
// small and solid-colored -- content doesn't matter for these tests, only
// that it's valid, decodable GIF data with known dimensions.
func testGIFBytes(t *testing.T, w, h, frames int) []byte {
	t.Helper()
	g := &gif.GIF{}
	for i := 0; i < frames; i++ {
		img := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.White, color.Black})
		g.Image = append(g.Image, img)
		g.Delay = append(g.Delay, 10)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatalf("gif.EncodeAll() error = %v", err)
	}
	return buf.Bytes()
}

// buildTestArchiveWithGIF creates a temp .cbz with pages in this order:
// page1.png (10x10), page2.gif (20x8, 3 frames), page3.png (10x10).
// Returns the archive's path.
func buildTestArchiveWithGIF(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "with_gif.cbz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("os.Create() error = %v", err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	writePNG := func(name string, w, h int) {
		fw, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip.Create(%q) error = %v", name, err)
		}
		if err := png.Encode(fw, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
			t.Fatalf("png.Encode(%q) error = %v", name, err)
		}
	}
	writePNG("page1.png", 10, 10)
	gw, err := zw.Create("page2.gif")
	if err != nil {
		t.Fatalf("zip.Create(page2.gif) error = %v", err)
	}
	if _, err := gw.Write(testGIFBytes(t, 20, 8, 3)); err != nil {
		t.Fatalf("write page2.gif error = %v", err)
	}
	writePNG("page3.png", 10, 10)

	if err := zw.Close(); err != nil {
		t.Fatalf("zip writer Close() error = %v", err)
	}
	return path
}

func TestSession_GIFPage_ReturnsPlaceholderBoundsAndSkipsCache(t *testing.T) {
	store := newTestStore(t)
	s, err := Open(buildTestArchiveWithGIF(t), "gifhash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	img, err := s.PeekPage(1) // page2.gif, 20x8
	if err != nil {
		t.Fatalf("PeekPage(1) error = %v", err)
	}
	b := img.Bounds()
	if b.Dx() != 20 || b.Dy() != 8 {
		t.Errorf("PeekPage(1).Bounds() = %v, want 20x8", b)
	}
	if _, ok := s.cache.Get(1); ok {
		t.Error("cache.Get(1) ok = true, GIF page should never be cached")
	}
}

func TestSession_PrefetchForward_SkipsGIFPages(t *testing.T) {
	store := newTestStore(t)
	// page1.png, page2.gif, page3.png -- current=0 puts both page2 (gif)
	// and page3 (static) within lookahead range.
	s, err := Open(buildTestArchiveWithGIF(t), "gifhash2", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if _, ok := s.cache.Get(2); ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, ok := s.cache.Get(2); !ok {
		t.Fatal("page3 (static, within lookahead) was never prefetched")
	}
	// Give any (incorrect) attempt to prefetch the GIF page time to land.
	time.Sleep(50 * time.Millisecond)
	if _, ok := s.cache.Get(1); ok {
		t.Error("cache.Get(1) ok = true, GIF page should never be prefetched/cached")
	}
}

func TestSession_IsAnimatedPage(t *testing.T) {
	store := newTestStore(t)
	s, err := Open(buildTestArchiveWithGIF(t), "gifhash3", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	cases := []struct {
		i    int
		want bool
	}{
		{0, false}, // page1.png
		{1, true},  // page2.gif
		{2, false}, // page3.png
		{-1, false},
		{99, false},
	}
	for _, c := range cases {
		if got := s.IsAnimatedPage(c.i); got != c.want {
			t.Errorf("IsAnimatedPage(%d) = %v, want %v", c.i, got, c.want)
		}
	}
}

func TestSession_AnimatedPageBytes(t *testing.T) {
	store := newTestStore(t)
	s, err := Open(buildTestArchiveWithGIF(t), "gifhash4", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	data, err := s.AnimatedPageBytes(1)
	if err != nil {
		t.Fatalf("AnimatedPageBytes(1) error = %v", err)
	}
	cfg, err := gif.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("returned bytes aren't valid GIF data: %v", err)
	}
	if cfg.Width != 20 || cfg.Height != 8 {
		t.Errorf("decoded GIF dims = %dx%d, want 20x8", cfg.Width, cfg.Height)
	}

	if _, err := s.AnimatedPageBytes(-1); err == nil {
		t.Error("AnimatedPageBytes(-1) error = nil, want out-of-range error")
	}
	if _, err := s.AnimatedPageBytes(99); err == nil {
		t.Error("AnimatedPageBytes(99) error = nil, want out-of-range error")
	}
}
