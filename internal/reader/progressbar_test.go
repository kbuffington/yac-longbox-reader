package reader

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

// testProgressBarOptions returns a baseline progressBarOptions (23
// pages, both skip buttons enabled with no-op callbacks, no neighbor
// covers, synchronous dispatch) for tests to copy and override only the
// fields they actually care about.
func testProgressBarOptions() progressBarOptions {
	return progressBarOptions{
		Total:          23,
		HasPrevious:    true,
		HasNext:        true,
		OnSkipPrevious: func() {},
		OnSkipNext:     func() {},
		OnSeek:         func(int) {},
		Dispatch:       syncDispatch,
	}
}

// newProgressBarForTest builds a progressBar via newProgressBar, first
// draining the cover-decode dispatch(es) opts' non-empty Prev/
// NextCoverPath triggers (see newNeighborCoverWithDecode) -- syncDispatch
// runs those on their own decode goroutine, not the caller's, so anything
// the test does afterward that also touches the same canvas.Image
// (Show/Hide/Resize -- Resize calls Refresh whenever the size actually
// changes, same as Show/Hide) would otherwise race it. opts.Dispatch is
// overwritten; set PrevCoverPath/NextCoverPath as normal.
func newProgressBarForTest(t *testing.T, opts progressBarOptions) *progressBar {
	t.Helper()
	pending := make(chan func(), 2)
	opts.Dispatch = func(fn func()) { pending <- fn }
	p := newProgressBar(opts)
	if opts.PrevCoverPath != "" {
		drainOne(t, pending)
	}
	if opts.NextCoverPath != "" {
		drainOne(t, pending)
	}
	return p
}

func TestOverlayBarColors_RedirectsForegroundToWhite(t *testing.T) {
	base := theme.DefaultTheme()
	pc := overlayBarColors{base}

	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		got := pc.Color(theme.ColorNameForeground, variant)
		if got != color.White {
			t.Errorf("variant %v: Color(ColorNameForeground) = %v, want color.White", variant, got)
		}
	}
}

func TestOverlayBarColors_PassesThroughOtherNames(t *testing.T) {
	base := theme.DefaultTheme()
	pc := overlayBarColors{base}

	got := pc.Color(theme.ColorNamePrimary, theme.VariantLight)
	want := base.Color(theme.ColorNamePrimary, theme.VariantLight)
	if got != want {
		t.Errorf("Color(ColorNamePrimary) = %v, want unchanged %v", got, want)
	}
}

func TestProgressBar_SetCurrentPage_UpdatesLabelsAndSliderValue(t *testing.T) {
	p := newProgressBar(testProgressBarOptions())

	p.SetCurrentPage(11)

	if p.currentLabel.Text != "12" {
		t.Errorf("currentLabel.Text = %q, want %q (1-based)", p.currentLabel.Text, "12")
	}
	if p.totalLabel.Text != "23" {
		t.Errorf("totalLabel.Text = %q, want %q", p.totalLabel.Text, "23")
	}
	if p.slider.Value != 11 {
		t.Errorf("slider.Value = %v, want 11", p.slider.Value)
	}
}

// TestProgressBar_SetCurrentPage_DoesNotFireOnSeek guards against
// reintroducing the trap widget.Slider.SetValue used to set: it fired
// OnChanged/OnChangeEnded even for programmatic updates, not just user
// drags. seekSlider's design rules that out structurally (OnSeek only
// ever fires from Tapped/DragEnd -- see seekslider.go), but this locks
// the observable behavior in at the progressBar level too.
func TestProgressBar_SetCurrentPage_DoesNotFireOnSeek(t *testing.T) {
	var seekCalls []int
	opts := testProgressBarOptions()
	opts.OnSeek = func(page int) { seekCalls = append(seekCalls, page) }
	p := newProgressBar(opts)

	p.SetCurrentPage(5)
	p.SetCurrentPage(6)
	p.SetCurrentPage(0)

	if len(seekCalls) != 0 {
		t.Errorf("onSeek called %d times during SetCurrentPage(), want 0: %v", len(seekCalls), seekCalls)
	}
}

// TestProgressBar_SliderOnSeek_InvokesProgressBarOnSeek confirms
// newProgressBar wires seekSlider's OnSeek callback through to
// progressBar's own onSeek. seekSlider's own tests (seekslider_test.go)
// cover the tap/drag geometry that leads to OnSeek firing in the first
// place; this test only needs to check the wiring between the two.
func TestProgressBar_SliderOnSeek_InvokesProgressBarOnSeek(t *testing.T) {
	var gotPage int
	var called bool
	opts := testProgressBarOptions()
	opts.OnSeek = func(page int) { gotPage = page; called = true }
	p := newProgressBar(opts)

	p.slider.OnSeek(7)

	if !called {
		t.Fatal("progressBar's onSeek was not called after p.slider.OnSeek(7)")
	}
	if gotPage != 7 {
		t.Errorf("onSeek called with %d, want 7", gotPage)
	}
}

func TestProgressBar_HasPreviousTrue_PrevButtonEnabled(t *testing.T) {
	opts := testProgressBarOptions()
	opts.HasPrevious = true
	opts.HasNext = false
	p := newProgressBar(opts)

	if p.prevBtn.Disabled() {
		t.Error("prevBtn.Disabled() = true, want false (hasPrevious was true)")
	}
}

func TestProgressBar_HasPreviousFalse_PrevButtonDisabled(t *testing.T) {
	opts := testProgressBarOptions()
	opts.HasPrevious = false
	opts.HasNext = true
	p := newProgressBar(opts)

	if !p.prevBtn.Disabled() {
		t.Error("prevBtn.Disabled() = false, want true (hasPrevious was false)")
	}
}

func TestProgressBar_HasNextTrue_NextButtonEnabled(t *testing.T) {
	opts := testProgressBarOptions()
	opts.HasPrevious = false
	opts.HasNext = true
	p := newProgressBar(opts)

	if p.nextBtn.Disabled() {
		t.Error("nextBtn.Disabled() = true, want false (hasNext was true)")
	}
}

func TestProgressBar_HasNextFalse_NextButtonDisabled(t *testing.T) {
	opts := testProgressBarOptions()
	opts.HasPrevious = true
	opts.HasNext = false
	p := newProgressBar(opts)

	if !p.nextBtn.Disabled() {
		t.Error("nextBtn.Disabled() = false, want true (hasNext was false)")
	}
}

func TestProgressBar_PrevButtonTapped_InvokesOnSkipPrevious(t *testing.T) {
	var called bool
	opts := testProgressBarOptions()
	opts.OnSkipPrevious = func() { called = true }
	p := newProgressBar(opts)

	p.prevBtn.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onSkipPrevious was not called")
	}
}

func TestProgressBar_NextButtonTapped_InvokesOnSkipNext(t *testing.T) {
	var called bool
	opts := testProgressBarOptions()
	opts.OnSkipNext = func() { called = true }
	p := newProgressBar(opts)

	p.nextBtn.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onSkipNext was not called")
	}
}

func TestProgressBar_PrevCoverTapped_InvokesOnSkipPrevious(t *testing.T) {
	var called bool
	opts := testProgressBarOptions()
	opts.PrevCoverPath = "irrelevant-path"
	opts.OnSkipPrevious = func() { called = true }
	p := newProgressBar(opts)

	p.prevCover.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onSkipPrevious was not called")
	}
}

func TestProgressBar_NextCoverTapped_InvokesOnSkipNext(t *testing.T) {
	var called bool
	opts := testProgressBarOptions()
	opts.NextCoverPath = "irrelevant-path"
	opts.OnSkipNext = func() { called = true }
	p := newProgressBar(opts)

	p.nextCover.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onSkipNext was not called")
	}
}

func TestProgressBar_EmptyPrevCoverPath_PrevCoverHidden(t *testing.T) {
	opts := testProgressBarOptions()
	opts.PrevCoverPath = ""
	p := newProgressBar(opts)

	if p.prevCover.Visible() {
		t.Error("prevCover.Visible() = true for an empty PrevCoverPath, want false")
	}
}

// TestProgressBar_NonEmptyPrevCoverPath_StartsHidden confirms
// prevCover starts hidden even with a real neighbor -- visibility is
// driven entirely by SetCoversVisible (called in lockstep with
// progressBar's own show/hide cycle), not by construction alone; see
// neighborCover.SetBarsVisible's own doc comment for why.
func TestProgressBar_NonEmptyPrevCoverPath_StartsHidden(t *testing.T) {
	opts := testProgressBarOptions()
	opts.PrevCoverPath = "irrelevant-path"
	p := newProgressBar(opts)

	if p.prevCover.Visible() {
		t.Error("prevCover.Visible() = true immediately after construction, want false (visibility is driven by SetCoversVisible)")
	}
}

func TestProgressBar_EmptyNextCoverPath_NextCoverHidden(t *testing.T) {
	opts := testProgressBarOptions()
	opts.NextCoverPath = ""
	p := newProgressBar(opts)

	if p.nextCover.Visible() {
		t.Error("nextCover.Visible() = true for an empty NextCoverPath, want false")
	}
}

// TestProgressBar_NonEmptyNextCoverPath_StartsHidden mirrors
// TestProgressBar_NonEmptyPrevCoverPath_StartsHidden for nextCover.
func TestProgressBar_NonEmptyNextCoverPath_StartsHidden(t *testing.T) {
	opts := testProgressBarOptions()
	opts.NextCoverPath = "irrelevant-path"
	p := newProgressBar(opts)

	if p.nextCover.Visible() {
		t.Error("nextCover.Visible() = true immediately after construction, want false (visibility is driven by SetCoversVisible)")
	}
}

func TestProgressBar_SetCoversVisibleTrue_ShowsCoversWithNeighbors(t *testing.T) {
	opts := testProgressBarOptions()
	opts.PrevCoverPath = "irrelevant-path"
	opts.NextCoverPath = "irrelevant-path"
	p := newProgressBarForTest(t, opts)

	p.SetCoversVisible(true)

	if !p.prevCover.Visible() {
		t.Error("prevCover.Visible() = false after SetCoversVisible(true), want true")
	}
	if !p.nextCover.Visible() {
		t.Error("nextCover.Visible() = false after SetCoversVisible(true), want true")
	}
}

func TestProgressBar_SetCoversVisibleTrue_WithoutNeighbors_StaysHidden(t *testing.T) {
	opts := testProgressBarOptions()
	opts.PrevCoverPath = ""
	opts.NextCoverPath = ""
	p := newProgressBar(opts)

	p.SetCoversVisible(true)

	if p.prevCover.Visible() {
		t.Error("prevCover.Visible() = true after SetCoversVisible(true) with no neighbor, want false")
	}
	if p.nextCover.Visible() {
		t.Error("nextCover.Visible() = true after SetCoversVisible(true) with no neighbor, want false")
	}
}

func TestProgressBar_SetCoversVisibleFalse_HidesCovers(t *testing.T) {
	opts := testProgressBarOptions()
	opts.PrevCoverPath = "irrelevant-path"
	opts.NextCoverPath = "irrelevant-path"
	p := newProgressBarForTest(t, opts)
	p.SetCoversVisible(true)

	p.SetCoversVisible(false)

	if p.prevCover.Visible() {
		t.Error("prevCover.Visible() = true after SetCoversVisible(false), want false")
	}
	if p.nextCover.Visible() {
		t.Error("nextCover.Visible() = true after SetCoversVisible(false), want false")
	}
}

// TestProgressBarLayout_Covers_FixedSizeRegardlessOfBarHeight confirms
// prevCover/nextCover are always laid out at their own fixed
// neighborCoverWidth x neighborCoverHeight, not stretched/shrunk to
// whatever height progressBar itself was resized to -- the whole point
// being that they overflow past the (much shorter) bar.
func TestProgressBarLayout_Covers_FixedSizeRegardlessOfBarHeight(t *testing.T) {
	opts := testProgressBarOptions()
	opts.PrevCoverPath = "irrelevant-path"
	opts.NextCoverPath = "irrelevant-path"
	p := newProgressBarForTest(t, opts)
	p.Resize(fyne.NewSize(1000, 60))

	want := fyne.NewSize(neighborCoverWidth, neighborCoverHeight)
	if got := p.prevCover.Size(); got != want {
		t.Errorf("prevCover.Size() = %v, want %v", got, want)
	}
	if got := p.nextCover.Size(); got != want {
		t.Errorf("nextCover.Size() = %v, want %v", got, want)
	}
}

// TestProgressBarLayout_Covers_OverflowAboveBarTopEdge confirms the
// covers actually extend past progressBar's own top edge (todo's own
// "will extend above the top edge of the red bar" requirement) whenever
// the bar itself is shorter than a cover plus its own bottom padding --
// always true in practice, since neighborCoverHeight (230) dwarfs the
// bar's natural height.
func TestProgressBarLayout_Covers_OverflowAboveBarTopEdge(t *testing.T) {
	opts := testProgressBarOptions()
	opts.PrevCoverPath = "irrelevant-path"
	opts.NextCoverPath = "irrelevant-path"
	p := newProgressBarForTest(t, opts)
	p.Resize(fyne.NewSize(1000, 60))

	if got := p.prevCover.Position().Y; got >= 0 {
		t.Errorf("prevCover.Position().Y = %v, want < 0 (overflowing above the bar's own top edge)", got)
	}
	if got := p.nextCover.Position().Y; got >= 0 {
		t.Errorf("nextCover.Position().Y = %v, want < 0 (overflowing above the bar's own top edge)", got)
	}
}

// TestProgressBarLayout_Covers_BottomEdgeInsetFromBarBottom confirms
// each cover's bottom edge sits neighborCoverBottomPadding above
// progressBar's own bottom edge -- not flush with it -- per todo's own
// "some ... padding ... to the bottom of them" requirement.
func TestProgressBarLayout_Covers_BottomEdgeInsetFromBarBottom(t *testing.T) {
	opts := testProgressBarOptions()
	opts.PrevCoverPath = "irrelevant-path"
	opts.NextCoverPath = "irrelevant-path"
	p := newProgressBarForTest(t, opts)
	p.Resize(fyne.NewSize(1000, 60))

	wantBottomY := float32(60) - neighborCoverBottomPadding
	if got := p.prevCover.Position().Y + p.prevCover.Size().Height; got != wantBottomY {
		t.Errorf("prevCover bottom edge = %v, want %v", got, wantBottomY)
	}
	if got := p.nextCover.Position().Y + p.nextCover.Size().Height; got != wantBottomY {
		t.Errorf("nextCover bottom edge = %v, want %v", got, wantBottomY)
	}
}

// TestProgressBarLayout_Covers_SideEdgesInsetFromBarEdges confirms each
// cover sits neighborCoverSidePadding in from progressBar's own left/
// right edge.
func TestProgressBarLayout_Covers_SideEdgesInsetFromBarEdges(t *testing.T) {
	opts := testProgressBarOptions()
	opts.PrevCoverPath = "irrelevant-path"
	opts.NextCoverPath = "irrelevant-path"
	p := newProgressBarForTest(t, opts)
	p.Resize(fyne.NewSize(1000, 60))

	if got := p.prevCover.Position().X; got != neighborCoverSidePadding {
		t.Errorf("prevCover.Position().X = %v, want %v", got, neighborCoverSidePadding)
	}
	wantNextX := float32(1000) - neighborCoverSidePadding - neighborCoverWidth
	if got := p.nextCover.Position().X; got != wantNextX {
		t.Errorf("nextCover.Position().X = %v, want %v", got, wantNextX)
	}
}

// TestProgressBarLayout_Bar_InsetToAvoidCoverOverlap confirms bar
// (prevBtn/divider/scrubber/divider/nextBtn) is inset by
// progressBarCoverReserve on each side when covers are present -- not
// left spanning the full width, which would render prevBtn/nextBtn
// directly underneath prevCover/nextCover instead of beside them.
func TestProgressBarLayout_Bar_InsetToAvoidCoverOverlap(t *testing.T) {
	opts := testProgressBarOptions()
	opts.PrevCoverPath = "irrelevant-path"
	opts.NextCoverPath = "irrelevant-path"
	p := newProgressBarForTest(t, opts)
	p.Resize(fyne.NewSize(1000, 60))

	if got := p.bar.Position().X; got != progressBarCoverReserve {
		t.Errorf("bar.Position().X = %v, want %v (inset to avoid the covers)", got, progressBarCoverReserve)
	}
	wantWidth := float32(1000) - 2*progressBarCoverReserve
	if got := p.bar.Size().Width; got != wantWidth {
		t.Errorf("bar.Size().Width = %v, want %v", got, wantWidth)
	}
}

// TestProgressBarLayout_Bar_NoReserveWithoutEitherCover confirms bar
// spans the widget's full width, unreserved, when neither side has a
// neighbor to show -- a disabled skip button shouldn't leave dead space
// behind for a cover that will never appear.
func TestProgressBarLayout_Bar_NoReserveWithoutEitherCover(t *testing.T) {
	opts := testProgressBarOptions()
	opts.PrevCoverPath = ""
	opts.NextCoverPath = ""
	p := newProgressBar(opts)
	p.Resize(fyne.NewSize(1000, 60))

	if got := p.bar.Position().X; got != 0 {
		t.Errorf("bar.Position().X = %v, want 0 (no covers, no reserve)", got)
	}
	if got := p.bar.Size().Width; got != 1000 {
		t.Errorf("bar.Size().Width = %v, want 1000 (full width)", got)
	}
}

// TestProgressBarLayout_Bar_ReservesOnlyThePrevSide confirms the
// reserve is applied independently per side: a neighbor only on the
// left reserves space only there, not on the right too.
func TestProgressBarLayout_Bar_ReservesOnlyThePrevSide(t *testing.T) {
	opts := testProgressBarOptions()
	opts.PrevCoverPath = "irrelevant-path"
	opts.NextCoverPath = ""
	p := newProgressBarForTest(t, opts)
	p.Resize(fyne.NewSize(1000, 60))

	if got := p.bar.Position().X; got != progressBarCoverReserve {
		t.Errorf("bar.Position().X = %v, want %v (reserved for prevCover)", got, progressBarCoverReserve)
	}
	wantWidth := float32(1000) - progressBarCoverReserve
	if got := p.bar.Size().Width; got != wantWidth {
		t.Errorf("bar.Size().Width = %v, want %v (only the left side reserved)", got, wantWidth)
	}
}

// TestProgressBarLayout_Bar_ReservesOnlyTheNextSide is
// TestProgressBarLayout_Bar_ReservesOnlyThePrevSide's mirror image.
func TestProgressBarLayout_Bar_ReservesOnlyTheNextSide(t *testing.T) {
	opts := testProgressBarOptions()
	opts.PrevCoverPath = ""
	opts.NextCoverPath = "irrelevant-path"
	p := newProgressBarForTest(t, opts)
	p.Resize(fyne.NewSize(1000, 60))

	if got := p.bar.Position().X; got != 0 {
		t.Errorf("bar.Position().X = %v, want 0 (no reserve on the left)", got)
	}
	wantWidth := float32(1000) - progressBarCoverReserve
	if got := p.bar.Size().Width; got != wantWidth {
		t.Errorf("bar.Size().Width = %v, want %v (only the right side reserved)", got, wantWidth)
	}
}

// TestProgressBar_MinSize_UnaffectedByCovers confirms progressBar's own
// reported MinSize is still driven by the button/scrubber row alone,
// not inflated by the (much taller) neighbor covers -- they overflow
// past the widget's own bounds rather than growing them.
func TestProgressBar_MinSize_UnaffectedByCovers(t *testing.T) {
	without := testProgressBarOptions()
	withoutCovers := newProgressBar(without)

	with := testProgressBarOptions()
	with.PrevCoverPath = "irrelevant-path"
	with.NextCoverPath = "irrelevant-path"
	withCovers := newProgressBar(with)

	if got, want := withCovers.MinSize(), withoutCovers.MinSize(); got != want {
		t.Errorf("MinSize() with covers = %v, want %v (same as without)", got, want)
	}
}

func TestProgressBar_SetRightToLeft_SwapsSides(t *testing.T) {
	_ = test.NewApp()
	p := newProgressBarForTest(t, testProgressBarOptions())
	p.SetRightToLeft(true)
	layoutInWindow(t, p)

	if !p.slider.RightToLeft {
		t.Error("slider.RightToLeft = false, want true")
	}
	objs := p.content.(*fyne.Container).Objects
	if objs[2] != p.nextCover || objs[3] != p.prevCover {
		t.Error("covers not swapped: want nextCover left, prevCover right")
	}
	if absX(p.prevBtn) >= absX(p.nextBtn) {
		t.Error("prevBtn should stay left of nextBtn in RTL (skip buttons never mirror)")
	}
	if absX(p.totalLabel) >= absX(p.currentLabel) {
		t.Error("totalLabel should be left of currentLabel in RTL")
	}
}

func TestProgressBar_SetRightToLeft_FalseRestoresLTR(t *testing.T) {
	_ = test.NewApp()
	p := newProgressBarForTest(t, testProgressBarOptions())
	p.SetRightToLeft(true)
	p.SetRightToLeft(false)
	layoutInWindow(t, p)

	if p.slider.RightToLeft {
		t.Error("slider.RightToLeft still true")
	}
	objs := p.content.(*fyne.Container).Objects
	if objs[2] != p.prevCover || objs[3] != p.nextCover {
		t.Error("covers not restored")
	}
	if absX(p.prevBtn) >= absX(p.nextBtn) || absX(p.currentLabel) >= absX(p.totalLabel) {
		t.Error("LTR order not restored")
	}
}

func layoutInWindow(t *testing.T, o fyne.CanvasObject) {
	t.Helper()
	w := test.NewTempWindow(t, o)
	w.Resize(fyne.NewSize(800, 80))
}

func absX(o fyne.CanvasObject) float32 {
	return fyne.CurrentApp().Driver().AbsolutePositionForObject(o).X
}
