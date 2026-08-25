package reader

import (
	"errors"
	"image"
	"testing"
	"time"

	"fyne.io/fyne/v2"
)

func TestNeighborCover_EmptyPath_StartsHidden(t *testing.T) {
	c := newNeighborCoverWithDecode("", func(string) (image.Image, error) { return nil, nil }, syncDispatch)

	if c.Visible() {
		t.Error("Visible() = true for an empty path, want false (no neighbor to show)")
	}
}

// TestNeighborCover_NonEmptyPath_StartsHidden confirms a neighborCover
// with a real neighbor to show still starts hidden. Without this, the
// cover would flash visible for a frame every time the Reader opens,
// before the very first hideBars() call hides topBar/progressBar's
// own slide-out.
func TestNeighborCover_NonEmptyPath_StartsHidden(t *testing.T) {
	// decode never resolves in this test -- only construction's own
	// synchronous behavior (before any dispatch) is under test here.
	c := newNeighborCoverWithDecode("irrelevant-path", func(string) (image.Image, error) {
		select {} // block forever; this goroutine is abandoned when the test ends
	}, syncDispatch)

	if c.Visible() {
		t.Error("Visible() = true for a non-empty path immediately after construction, want false (visibility is driven by SetBarsVisible)")
	}
}

func TestNeighborCover_SetBarsVisibleTrue_WithNeighbor_Shows(t *testing.T) {
	c := newNeighborCoverWithDecode("irrelevant-path", func(string) (image.Image, error) {
		select {}
	}, syncDispatch)

	c.SetBarsVisible(true)

	if !c.Visible() {
		t.Error("Visible() = false after SetBarsVisible(true) with a neighbor, want true")
	}
}

func TestNeighborCover_SetBarsVisibleTrue_WithoutNeighbor_StaysHidden(t *testing.T) {
	c := newNeighborCoverWithDecode("", func(string) (image.Image, error) { return nil, nil }, syncDispatch)

	c.SetBarsVisible(true)

	if c.Visible() {
		t.Error("Visible() = true after SetBarsVisible(true) with no neighbor (empty path), want false")
	}
}

func TestNeighborCover_SetBarsVisibleFalse_Hides(t *testing.T) {
	c := newNeighborCoverWithDecode("irrelevant-path", func(string) (image.Image, error) {
		select {}
	}, syncDispatch)
	c.SetBarsVisible(true)

	c.SetBarsVisible(false)

	if c.Visible() {
		t.Error("Visible() = true after SetBarsVisible(false), want false")
	}
}

func TestNeighborCover_Load_ValidPath_DecodesAndDisplays(t *testing.T) {
	want := image.NewRGBA(image.Rect(0, 0, 5, 5))
	decode := func(path string) (image.Image, error) { return want, nil }
	pending := make(chan func(), 1)
	c := newNeighborCoverWithDecode("irrelevant-path", decode, func(fn func()) { pending <- fn })

	select {
	case fn := <-pending:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("expected a dispatched cover update, got none within 2s")
	}

	if c.image.Image != image.Image(want) {
		t.Error("image.Image not set to the decoded image after a successful load")
	}
}

func TestNeighborCover_Load_DecodeError_ShowsBroken(t *testing.T) {
	decode := func(path string) (image.Image, error) { return nil, errors.New("boom") }
	pending := make(chan func(), 1)
	c := newNeighborCoverWithDecode("irrelevant-path", decode, func(fn func()) { pending <- fn })

	select {
	case fn := <-pending:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("expected a dispatched cover update, got none within 2s")
	}

	if c.image.Image != image.Image(coverPanelBroken) {
		t.Error("expected coverPanelBroken after a decode error")
	}
}

func TestNeighborCover_MinSize_MatchesFixedDimensions(t *testing.T) {
	c := newNeighborCoverWithDecode("irrelevant-path", func(string) (image.Image, error) {
		select {}
	}, syncDispatch)

	want := fyne.NewSize(neighborCoverWidth, neighborCoverHeight)
	if got := c.MinSize(); got != want {
		t.Errorf("MinSize() = %v, want %v", got, want)
	}
}

func TestNeighborCover_Tapped_CallsOnTap(t *testing.T) {
	c := newNeighborCoverWithDecode("irrelevant-path", func(string) (image.Image, error) {
		select {}
	}, syncDispatch)
	called := false
	c.onTap = func() { called = true }

	c.Tapped(nil)

	if !called {
		t.Error("onTap not called after Tapped()")
	}
}

func TestNeighborCover_Tapped_NilOnTap_DoesNotPanic(t *testing.T) {
	c := newNeighborCoverWithDecode("irrelevant-path", func(string) (image.Image, error) {
		select {}
	}, syncDispatch)

	c.Tapped(nil)
}
