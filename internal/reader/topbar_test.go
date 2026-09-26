package reader

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

// TestNewTopBar_HasGrayBottomDivider confirms topBar paints a thin gray
// line the *full width* of the bar, flush against its bottom edge.
func TestNewTopBar_HasGrayBottomDivider(t *testing.T) {
	tb := newTopBar(topBarOptions{Mode: PageDisplaySingle, Fit: FitHeight, OnSettings: func() {}, OnPagesChanged: func(PageDisplayMode) {}, OnFitChanged: func(FitMode) {}})
	_ = test.NewTempWindow(t, tb)
	tb.Resize(fyne.NewSize(400, 60))

	if tb.divider.FillColor != topBarDividerColor {
		t.Errorf("divider.FillColor = %v, want %v", tb.divider.FillColor, topBarDividerColor)
	}

	size := tb.divider.Size()
	if size.Width != 400 {
		t.Errorf("divider.Size().Width = %v, want 400 (the full bar width)", size.Width)
	}
	if size.Height != topBarDividerHeight {
		t.Errorf("divider.Size().Height = %v, want %v", size.Height, topBarDividerHeight)
	}

	pos := tb.divider.Position()
	wantY := float32(60) - topBarDividerHeight
	if pos.X != 0 || pos.Y != wantY {
		t.Errorf("divider.Position() = %v, want (0, %v) (flush against the bottom edge)", pos, wantY)
	}
}

func TestTopBar_SettingsButton_InvokesOnSettings(t *testing.T) {
	_ = test.NewApp()
	var settingsCalled bool
	tb := newTopBar(topBarOptions{Mode: PageDisplaySingle, Fit: FitHeight, OnSettings: func() { settingsCalled = true }, OnPagesChanged: func(PageDisplayMode) {}, OnFitChanged: func(FitMode) {}})

	test.Tap(tb.settingsBtn)

	if !settingsCalled {
		t.Error("onSettings was not invoked")
	}
}

// TestNewTopBar_SeedsDropdownFromInitialMode confirms the dropdown's
// initial selection matches whichever PageDisplayMode newTopBar was
// constructed with, for all three options.
func TestNewTopBar_SeedsDropdownFromInitialMode(t *testing.T) {
	cases := []struct {
		mode      PageDisplayMode
		wantIndex int
	}{
		{PageDisplaySingle, 0},
		{PageDisplayTwoPage, 1},
		{PageDisplayTwoPageCover, 2},
	}
	for _, c := range cases {
		tb := newTopBar(topBarOptions{Mode: c.mode, Fit: FitHeight, OnSettings: func() {}, OnPagesChanged: func(PageDisplayMode) {}, OnFitChanged: func(FitMode) {}})
		if tb.pagesDropdown.Selected != c.wantIndex {
			t.Errorf("newTopBar(mode=%d).pagesDropdown.Selected = %d, want %d", c.mode, tb.pagesDropdown.Selected, c.wantIndex)
		}
	}
}

// TestTopBar_PagesDropdown_InvokesOnPagesChanged confirms the dropdown
// built by newTopBar is wired to onPagesChanged -- selecting "2 pages"
// (index 1) should report PageDisplayTwoPage.
func TestTopBar_PagesDropdown_InvokesOnPagesChanged(t *testing.T) {
	_ = test.NewApp()
	var got PageDisplayMode
	called := false
	tb := newTopBar(topBarOptions{Mode: PageDisplaySingle, Fit: FitHeight, OnSettings: func() {}, OnPagesChanged: func(mode PageDisplayMode) { called = true; got = mode }, OnFitChanged: func(FitMode) {}})
	_ = test.NewTempWindow(t, tb)

	tb.pagesDropdown.Choose(1)

	if !called || got != PageDisplayTwoPage {
		t.Errorf("onPagesChanged called = %v with %v, want true with PageDisplayTwoPage", called, got)
	}
}

// TestTopBar_PagesDropdown_ThirdOption_SelectsTwoPageCover covers the new
// "2 pages, first is cover" option added alongside "1 page"/"2 pages".
func TestTopBar_PagesDropdown_ThirdOption_SelectsTwoPageCover(t *testing.T) {
	_ = test.NewApp()
	var got PageDisplayMode
	called := false
	tb := newTopBar(topBarOptions{Mode: PageDisplaySingle, Fit: FitHeight, OnSettings: func() {}, OnPagesChanged: func(mode PageDisplayMode) { called = true; got = mode }, OnFitChanged: func(FitMode) {}})
	_ = test.NewTempWindow(t, tb)

	if len(tb.pagesDropdown.Options) != 4 {
		t.Fatalf("pagesDropdown.Options = %v, want 4 options", tb.pagesDropdown.Options)
	}

	tb.pagesDropdown.Choose(2)

	if !called || got != PageDisplayTwoPageCover {
		t.Errorf("onPagesChanged called = %v with %v, want true with PageDisplayTwoPageCover", called, got)
	}
}

func TestTopBar_PagesDropdown_FourthOption_SelectsContinuous(t *testing.T) {
	_ = test.NewApp()
	var got PageDisplayMode
	tb := newTopBar(topBarOptions{Mode: PageDisplaySingle, Fit: FitHeight, OnSettings: func() {}, OnPagesChanged: func(mode PageDisplayMode) { got = mode }, OnFitChanged: func(FitMode) {}})
	_ = test.NewTempWindow(t, tb)

	tb.pagesDropdown.Choose(3)

	if got != PageDisplayContinuous {
		t.Errorf("onPagesChanged got %v, want PageDisplayContinuous", got)
	}
	if tb.pagesDropdown.Options[3] != "Continuous scrolling" {
		t.Errorf("Options[3] = %q, want %q", tb.pagesDropdown.Options[3], "Continuous scrolling")
	}
}

func TestTopBar_RightControls_DropdownThenMangaThenSettings(t *testing.T) {
	_ = test.NewApp()
	tb := newTopBar(topBarOptions{Mode: PageDisplaySingle, Fit: FitHeight, OnSettings: func() {}, OnPagesChanged: func(PageDisplayMode) {}, OnFitChanged: func(FitMode) {}})
	w := test.NewTempWindow(t, tb)
	w.Resize(fyne.NewSize(800, 60))

	drop := tb.pagesDropdown.Position().X
	manga := tb.mangaBtn.Position().X
	settings := tb.settingsBtn.Position().X
	if !(drop < manga && manga < settings) {
		t.Errorf("x positions dropdown=%v manga=%v settings=%v, want increasing", drop, manga, settings)
	}
}

func TestTopBar_PagesDropdown_IconPerMode(t *testing.T) {
	_ = test.NewApp()
	if len(pageDisplayIcons) != len(dropdownPagesPerScreenOptions) {
		t.Fatalf("%d icons for %d options", len(pageDisplayIcons), len(dropdownPagesPerScreenOptions))
	}
	tb := newTopBar(topBarOptions{Mode: PageDisplayContinuous, Fit: FitHeight, OnSettings: func() {}, OnPagesChanged: func(PageDisplayMode) {}, OnFitChanged: func(FitMode) {}})
	if tb.pagesDropdown.LeadingIcon() != pageDisplayIcons[PageDisplayContinuous] {
		t.Error("continuous mode doesn't show the continuous icon")
	}
	tb.pagesDropdown.Choose(int(PageDisplayTwoPage))
	if tb.pagesDropdown.LeadingIcon() != pageDisplayIcons[PageDisplayTwoPage] {
		t.Error("after choosing two-page, icon isn't the two-page icon")
	}
}

func TestTopBar_FitDropdown_SeededAndWired(t *testing.T) {
	var got FitMode = -1
	tb := newTopBar(topBarOptions{Mode: PageDisplaySingle, Fit: FitWidth, OnSettings: func() {}, OnPagesChanged: func(PageDisplayMode) {}, OnFitChanged: func(f FitMode) { got = f }})
	if tb.fitDropdown.Selected != int(FitWidth) {
		t.Errorf("fitDropdown.Selected = %d, want %d", tb.fitDropdown.Selected, FitWidth)
	}
	tb.fitDropdown.Choose(int(FitBoth))
	if got != FitBoth {
		t.Errorf("onFitChanged got %d, want FitBoth", got)
	}
}

func TestTopBar_SetContinuous_SwapsFitAndWidthDropdowns(t *testing.T) {
	tb := newTopBar(topBarOptions{Mode: PageDisplaySingle})
	if !tb.fitDropdown.Visible() || tb.widthDropdown.Visible() {
		t.Fatal("paged mode: want fit shown, width hidden")
	}
	tb.SetContinuous(true)
	if tb.fitDropdown.Visible() || !tb.widthDropdown.Visible() {
		t.Error("continuous: want fit hidden, width shown")
	}
	tb.SetContinuous(false)
	if !tb.fitDropdown.Visible() || tb.widthDropdown.Visible() {
		t.Error("back to paged: want fit shown, width hidden")
	}
}

func TestTopBar_WidthDropdown_SeededAndWired(t *testing.T) {
	var got ContinuousWidth = -1
	tb := newTopBar(topBarOptions{Mode: PageDisplayContinuous, Width: ContinuousWidthTwoThirds, OnWidthChanged: func(w ContinuousWidth) { got = w }})
	if tb.widthDropdown.Selected != int(ContinuousWidthTwoThirds) {
		t.Errorf("widthDropdown.Selected = %d, want %d", tb.widthDropdown.Selected, ContinuousWidthTwoThirds)
	}
	tb.widthDropdown.Choose(int(ContinuousWidthFull))
	if got != ContinuousWidthFull {
		t.Errorf("OnWidthChanged got %d, want Full", got)
	}
}
