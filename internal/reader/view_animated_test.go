//go:build !race

// These tests exercise showSpread's animated-GIF path, which means
// calling the real fyne.io/x/fyne AnimatedGif.Start(), which spawns a
// genuine background goroutine that calls fyne.Do to draw its first
// frame. Under go test -race, this reliably reports a data race against
// showSpread's own trailing pageArea.Refresh() call -- verified (by
// reading both fyne.io/fyne/v2/test's driver.DoFromGoroutine, which just
// calls the function inline with no synchronization, and the real
// internal/driver/glfw driver's DoFromGoroutine, which marshals onto the
// main thread via runOnMainWithWait) to be a Fyne *test driver*
// limitation, not a real concurrency bug: in the production desktop
// driver, fyne.Do queues a call from a background goroutine and only
// runs it once the main thread returns to its event loop, so it can
// never actually overlap with a still-running dispatched callback like
// showSpread. fyne-x's own widget tests (gif_test.go's TestNewAnimatedGif)
// don't attempt to combine a live Start() with concurrent external Fyne
// mutations under -race either -- they just sleep and inspect internal
// state. This file is excluded from -race runs (go test/verify.ps1 -Race)
// for that reason; it still runs under the plain test suite.
package reader

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	xwidget "fyne.io/x/fyne/widget"
)

// testGIFBytes returns w x h multi-frame GIF-encoded bytes -- mirrors
// engine/comic's animated_test.go helper of the same name/purpose (not
// shared across packages; both are small enough to duplicate rather than
// export just for this).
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

// These follow TestView_ShowSpread_LoadErrors_DrivePageAreaCard's
// existing construction pattern: newTestView(win, worker, state,
// firstPage, onBack) with a plain test.NewTempWindow and a nil worker
// (these tests call showSpread directly, never going through
// v.worker.Submit).

func TestView_ShowSpread_AnimatedPage_StartsGIFWidgetAndHidesStaticImage(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, _ := newTestView(win, nil, engine, testPage(), func() {})

	v.showSpread(testPage(), nil, false, false, false, false, testGIFBytes(t, 8, 8, 2), nil)

	if !v.pageGIFLeft.Visible() {
		t.Error("pageGIFLeft.Visible() = false, want true for an animated page")
	}
	if v.pageImageLeft.Visible() {
		t.Error("pageImageLeft.Visible() = true, want false while pageGIFLeft is showing")
	}
	if v.pageArea.leftError.Visible() {
		t.Error("leftError.Visible() = true, want false for valid GIF data")
	}
}

func TestView_ShowSpread_StaticPage_HidesGIFWidget(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, _ := newTestView(win, nil, engine, testPage(), func() {})

	// First show an animated page, then a static one -- pageGIFLeft must
	// end up hidden and stopped, not left showing a stale frame.
	v.showSpread(testPage(), nil, false, false, false, false, testGIFBytes(t, 4, 4, 2), nil)
	v.showSpread(testPage(), nil, false, false, false, false, nil, nil)

	if v.pageGIFLeft.Visible() {
		t.Error("pageGIFLeft.Visible() = true, want false after switching to a static page")
	}
	if !v.pageImageLeft.Visible() {
		t.Error("pageImageLeft.Visible() = false, want true for a static page")
	}
}

// TestView_ShowSpread_CorruptGIFBytes_ShowsErrorCard covers
// showPageSlot's LoadResource error path: gif.DecodeConfig (the header
// read behind IsAnimatedPage/the placeholder) can succeed on data whose
// frame blocks are later found corrupt by gif.DecodeAll (which
// LoadResource calls internally) -- that must surface as a normal failed
// slot, not panic. (This one never actually calls Start(), so it would
// be -race-clean on its own -- kept in this file for cohesion with the
// other animated-path tests.)
func TestView_ShowSpread_CorruptGIFBytes_ShowsErrorCard(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, _ := newTestView(win, nil, engine, testPage(), func() {})

	validHeader := testGIFBytes(t, 8, 8, 1)
	corrupt := validHeader[:len(validHeader)-4] // truncate past the header, into frame data

	v.showSpread(testPage(), nil, false, false, false, false, corrupt, nil)

	if !v.pageArea.leftError.Visible() {
		t.Error("leftError.Visible() = false, want true for corrupt GIF frame data")
	}
	if v.pageGIFLeft.Visible() {
		t.Error("pageGIFLeft.Visible() = true, want false when LoadResource failed")
	}
}

// TestView_ShowSpread_ConsecutiveAnimatedPages_NoRace exercises paging
// through several different animated GIFs back-to-back, with no wall-
// clock gap between one page's Stop() and the next page's LoadResource().
// This is a smoke test for a real crash previously seen exactly here (a
// reused AnimatedGif instance's still-running background goroutine read
// g.src fields that a subsequent LoadResource() had already swapped to a
// different, differently-sized GIF, panicking with an index-out-of-range
// that killed the whole process) -- see
// TestView_ShowSpread_ConsecutivePages_NeverReuseGIFWidget for the
// specific invariant that fixes it. This test can't usefully catch a
// *race* (this whole file is excluded from -race runs -- see the
// file-level comment above), only a panic.
func TestView_ShowSpread_ConsecutiveAnimatedPages_NoRace(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, _ := newTestView(win, nil, engine, testPage(), func() {})

	for i := 0; i < 5; i++ {
		v.showSpread(testPage(), nil, false, false, false, false, testGIFBytes(t, 4, 4, 3), nil)
	}
}

// TestView_ShowSpread_ConsecutivePages_NeverReuseGIFWidget locks in the
// root-cause fix directly: v.pageGIFLeft must be a genuinely different
// *xwidget.AnimatedGif instance after each animated page, never the same
// one reused via LoadResource. Reusing an instance is what let a
// still-running previous animation's background goroutine observe a
// LoadResource() swap out from under it and panic (see the
// _NoRace test above and showPageSlot's doc comment) -- pointer identity
// is the simplest possible regression guard for that invariant.
func TestView_ShowSpread_ConsecutivePages_NeverReuseGIFWidget(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, _ := newTestView(win, nil, engine, testPage(), func() {})

	seen := make(map[*xwidget.AnimatedGif]bool)
	for i := 0; i < 4; i++ {
		v.showSpread(testPage(), nil, false, false, false, false, testGIFBytes(t, 4, 4, 2), nil)
		if seen[v.pageGIFLeft] {
			t.Fatalf("iteration %d: v.pageGIFLeft = %p was already used for an earlier page -- widgets must never be reused", i, v.pageGIFLeft)
		}
		seen[v.pageGIFLeft] = true
	}
}
