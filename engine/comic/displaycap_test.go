package comic

import (
	"archive/zip"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// newRealImagePageZip creates a temp .cbz with one real PNG-encoded page
// per entry in sizes (page i sized sizes[i].X x sizes[i].Y). Unlike
// session_test.go's newBadPageZip (placeholder bytes that never decode),
// these must decode successfully -- the tests below inspect actual
// decoded pixel bounds to confirm capping.
func newRealImagePageZip(t *testing.T, sizes []image.Point) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "real.cbz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create real.cbz: %v", err)
	}
	zw := zip.NewWriter(f)
	for i, size := range sizes {
		entry, err := zw.Create(fmt.Sprintf("page%d.png", i+1))
		if err != nil {
			t.Fatalf("create zip entry %d: %v", i, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, size.X, size.Y))
		if err := png.Encode(entry, img); err != nil {
			t.Fatalf("encode page %d: %v", i, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close real.cbz: %v", err)
	}
	return path
}

func sixLargePages() []image.Point {
	sizes := make([]image.Point, 6)
	for i := range sizes {
		sizes[i] = image.Point{X: 800, Y: 600}
	}
	return sizes
}

// waitForCachedPage polls s's page cache for page i, matching
// engine/cache/prefetch_test.go's deadline-loop idiom for waiting on
// background prefetch to land.
func waitForCachedPage(t *testing.T, s *Session, i int) image.Image {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if img, ok := s.cache.Get(i); ok {
			return img
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("page %d did not appear in cache within timeout", i)
	return nil
}

// TestSession_SetDisplayCap_CapsSubsequentlyPrefetchedPages_NotOnDemand
// is the central behavior this whole feature exists for: a page reached
// via prefetch gets downscaled to the cap, but a page reached via the
// synchronous on-demand path (PeekPage/SetCurrentPage on a cache miss)
// never does, regardless of the cap.
func TestSession_SetDisplayCap_CapsSubsequentlyPrefetchedPages_NotOnDemand(t *testing.T) {
	store := newTestStore(t)
	path := newRealImagePageZip(t, sixLargePages())
	s, err := Open(path, "displaycap-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	// Let Open's own initial (uncapped) prefetch of page 1 land first --
	// otherwise SetDisplayCap's re-prefetch below could race an
	// in-flight uncapped decode that Prefetcher's pending-set dedup has
	// already claimed, which would land in the cache after the capped
	// one and make this test flaky for reasons unrelated to what it's
	// actually checking.
	waitForCachedPage(t, s, 1)

	s.SetDisplayCap(200, 150)

	img := waitForCachedPage(t, s, 1)
	if b := img.Bounds(); b.Dx() != 200 || b.Dy() != 150 {
		t.Fatalf("prefetched page 1 bounds = %v, want exactly 200x150 (capped, aspect-preserving scale of 800x600)", b)
	}

	// Page 5 sits outside prefetch's lookahead window from page 0
	// (lookahead=4 reaches only pages 1-4), so it's never been
	// prefetched -- PeekPage decodes it synchronously via the uncapped
	// on-demand path.
	onDemand, err := s.PeekPage(5)
	if err != nil {
		t.Fatalf("PeekPage(5) error = %v", err)
	}
	if b := onDemand.Bounds(); b.Dx() != 800 || b.Dy() != 600 {
		t.Errorf("on-demand page 5 bounds = %v, want unchanged 800x600 (on-demand decode must stay uncapped)", b)
	}
}

// TestSession_SetDisplayCap_NoOp_DoesNotClearCache confirms a
// SetDisplayCap call with the same w,h as the current cap (e.g. a
// window resize that settles back to its previous size) is a true
// no-op -- checked synchronously, with no polling needed, precisely
// because a real cap change WOULD clear the cache immediately.
func TestSession_SetDisplayCap_NoOp_DoesNotClearCache(t *testing.T) {
	store := newTestStore(t)
	path := newRealImagePageZip(t, sixLargePages())
	s, err := Open(path, "displaycap-noop-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	s.SetDisplayCap(200, 150)
	waitForCachedPage(t, s, 1)

	s.SetDisplayCap(200, 150) // same values again -- must be a no-op

	if _, ok := s.cache.Get(1); !ok {
		t.Error("page 1 evicted by a same-value SetDisplayCap call, want the cache left untouched (no-op)")
	}
}
