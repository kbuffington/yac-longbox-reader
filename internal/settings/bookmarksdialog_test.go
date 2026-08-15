package settings

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/config"
)

func TestShowBookmarks_RendersOneRowPerBookmark(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Marvel", Dir: `F:\Comics\Marvel\.yacreaderlibrary`}}
	bookmarks := []config.Bookmark{
		{LibraryDir: libraries[0].Dir, Path: "/Moon Knight/v1"},
		{LibraryDir: libraries[0].Dir, Path: "/Saga"},
	}

	d := ShowBookmarks(win, libraries, bookmarks, func(config.Bookmark) {})

	if got := len(d.listContainer.Objects); got != 2 {
		t.Fatalf("listContainer has %d rows, want 2", got)
	}
}

func TestShowBookmarks_EmptyList_ShowsPlaceholder(t *testing.T) {
	win := newWin(t)

	d := ShowBookmarks(win, nil, nil, func(config.Bookmark) {})

	if got := len(d.listContainer.Objects); got != 1 {
		t.Fatalf("listContainer has %d objects, want 1 (placeholder)", got)
	}
	if _, ok := d.listContainer.Objects[0].(*widget.Label); !ok {
		t.Errorf("listContainer.Objects[0] = %T, want *widget.Label (placeholder)", d.listContainer.Objects[0])
	}
}

func TestBookmarkLabel_UsesLibraryNameAndLastPathSegment(t *testing.T) {
	libraries := []config.LibraryConfig{{Name: "Marvel Comics", Dir: `F:\Comics\Marvel\.yacreaderlibrary`}}
	b := config.Bookmark{LibraryDir: libraries[0].Dir, Path: "/Moon Knight/v1"}

	got := bookmarkLabel(libraries, b)
	want := "Marvel Comics > v1"
	if got != want {
		t.Errorf("bookmarkLabel() = %q, want %q", got, want)
	}
}

func TestBookmarkLabel_UnknownLibrary_FallsBackToDir(t *testing.T) {
	b := config.Bookmark{LibraryDir: `F:\Deleted\.yacreaderlibrary`, Path: "/Saga"}

	got := bookmarkLabel(nil, b)
	want := `F:\Deleted\.yacreaderlibrary > Saga`
	if got != want {
		t.Errorf("bookmarkLabel() = %q, want %q", got, want)
	}
}

// TestShowBookmarks_TapX_RemovesRowAndInvokesOnRemove confirms tapping a
// row's X immediately removes it from the dialog's own list and reports
// it via onRemove -- no separate Save step, matching the todo's "clicking
// X will just remove the bookmark from the list."
func TestShowBookmarks_TapX_RemovesRowAndInvokesOnRemove(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Marvel", Dir: `F:\Comics\Marvel\.yacreaderlibrary`}}
	bookmarks := []config.Bookmark{
		{LibraryDir: libraries[0].Dir, Path: "/Moon Knight/v1"},
		{LibraryDir: libraries[0].Dir, Path: "/Saga"},
	}

	var gotRemoved config.Bookmark
	var called bool
	d := ShowBookmarks(win, libraries, bookmarks, func(b config.Bookmark) { called = true; gotRemoved = b })

	row0 := d.listContainer.Objects[0].(*bookmarkRow)
	test.Tap(row0.removeBtn)

	if !called {
		t.Fatal("onRemove was not called")
	}
	if gotRemoved != bookmarks[0] {
		t.Errorf("onRemove called with %+v, want %+v", gotRemoved, bookmarks[0])
	}
	if got := len(d.listContainer.Objects); got != 1 {
		t.Errorf("listContainer has %d rows after removal, want 1", got)
	}
}

// TestShowBookmarks_TapX_RemovingLastBookmark_ShowsPlaceholder confirms
// the list falls back to the empty-state placeholder once its last row
// is removed.
func TestShowBookmarks_TapX_RemovingLastBookmark_ShowsPlaceholder(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Marvel", Dir: `F:\Comics\Marvel\.yacreaderlibrary`}}
	bookmarks := []config.Bookmark{{LibraryDir: libraries[0].Dir, Path: "/Saga"}}

	d := ShowBookmarks(win, libraries, bookmarks, func(config.Bookmark) {})

	row0 := d.listContainer.Objects[0].(*bookmarkRow)
	test.Tap(row0.removeBtn)

	if got := len(d.listContainer.Objects); got != 1 {
		t.Fatalf("listContainer has %d objects, want 1 (placeholder)", got)
	}
	if _, ok := d.listContainer.Objects[0].(*widget.Label); !ok {
		t.Errorf("listContainer.Objects[0] = %T, want *widget.Label (placeholder)", d.listContainer.Objects[0])
	}
}

// TestSizedTextTheme_Size_RedirectsTextToGivenSize confirms the redirect
// -- same redirect-one-lookup-through-the-embedded-Theme pattern as
// mutedTheme (internal/library/tile.go), just for Size instead of Color,
// and parameterized rather than a fixed target (see rowTextSize/
// bookmarkRow.MouseIn's two different callers).
func TestSizedTextTheme_Size_RedirectsTextToGivenSize(t *testing.T) {
	base := theme.DefaultTheme()
	st := sizedTextTheme{base, 13}

	if got := st.Size(theme.SizeNameText); got != 13 {
		t.Errorf("Size(SizeNameText) = %v, want 13", got)
	}
}

func TestSizedTextTheme_Size_PassesThroughOtherNames(t *testing.T) {
	base := theme.DefaultTheme()
	st := sizedTextTheme{base, 13}

	got := st.Size(theme.SizeNamePadding)
	want := base.Size(theme.SizeNamePadding)
	if got != want {
		t.Errorf("Size(SizeNamePadding) = %v, want unchanged %v", got, want)
	}
}

// TestRowTextSize_BetweenTextAndCaptionSize confirms the row label uses
// an intermediate size -- full caption size read as too small at the
// row's normal width, per manual testing, but the default text size was
// the original "these names might be wide" complaint.
func TestRowTextSize_BetweenTextAndCaptionSize(t *testing.T) {
	base := theme.DefaultTheme()
	text := base.Size(theme.SizeNameText)
	caption := base.Size(theme.SizeNameCaptionText)

	got := rowTextSize()
	if got <= caption || got >= text {
		t.Errorf("rowTextSize() = %v, want strictly between caption (%v) and text (%v)", got, caption, text)
	}
}

func TestBookmarkFullPath_JoinsLibraryDisplayPathWithBookmarkPath(t *testing.T) {
	libraries := []config.LibraryConfig{{Name: "Marvel", Dir: `F:\Comics\Marvel\.yacreaderlibrary`}}
	b := config.Bookmark{LibraryDir: libraries[0].Dir, Path: "/Moon Knight"}

	got := bookmarkFullPath(libraries, b)
	want := `F:\Comics\Marvel\Moon Knight`
	if got != want {
		t.Errorf("bookmarkFullPath() = %q, want %q", got, want)
	}
}

func TestBookmarkFullPath_UnknownLibrary_FallsBackToBookmarkPath(t *testing.T) {
	b := config.Bookmark{LibraryDir: `F:\Deleted\.yacreaderlibrary`, Path: "/Saga"}

	got := bookmarkFullPath(nil, b)
	if got != b.Path {
		t.Errorf("bookmarkFullPath() = %q, want %q (raw Path, library not found)", got, b.Path)
	}
}

// TestNewBookmarkRow_TruncatesWithEllipsis confirms a wide bookmark name
// truncates rather than overflowing the row or wrapping to multiple
// lines.
func TestNewBookmarkRow_TruncatesWithEllipsis(t *testing.T) {
	r := newBookmarkRow(newWin(t), "a very long bookmark label", `F:\Comics\Marvel\Moon Knight`, func() {})

	if r.label.Truncation != fyne.TextTruncateEllipsis {
		t.Errorf("label.Truncation = %v, want fyne.TextTruncateEllipsis", r.label.Truncation)
	}
}

// TestBookmarkRow_Hover_ShowsAndHidesTooltip confirms MouseIn/MouseOut
// show and hide a tooltip -- added specifically so the bookmark's real
// full path (drive letter included -- more useful than the truncated
// display label for confirming which folder this is) can still be
// confirmed before tapping X, per user feedback ("we don't want the
// user to delete the wrong bookmark").
func TestBookmarkRow_Hover_ShowsAndHidesTooltip(t *testing.T) {
	r := newBookmarkRow(newWin(t), "Marvel Comics > Moon Knight v1", `F:\Comics\Marvel\Moon Knight\v1`, func() {})

	if r.tooltip != nil {
		t.Fatal("setup: tooltip already non-nil before any hover")
	}

	r.MouseIn(&desktop.MouseEvent{})
	if r.tooltip == nil {
		t.Fatal("tooltip is nil after MouseIn, want a shown popup")
	}

	r.MouseOut()
	if r.tooltip != nil {
		t.Error("tooltip is non-nil after MouseOut, want nil (hidden)")
	}
}

// TestShowBookmarks_Close_DoesNotPanic is a thin smoke test -- Fyne's
// dialog.CustomDialog keeps its own hidden state unexported, so there's
// nothing further to assert here (same boundary as firstrun.PickLibrary
// not being deeply tested either).
func TestShowBookmarks_Close_DoesNotPanic(t *testing.T) {
	win := newWin(t)

	d := ShowBookmarks(win, nil, nil, func(config.Bookmark) {})
	test.Tap(d.closeBtn)
}
