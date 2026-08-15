package library

import "testing"

func noopOpenBookmark(BookmarkEntry) {}

func TestBuildLibrarySwitcherMenu_OneItemPerLibrary(t *testing.T) {
	libraries := []LibraryEntry{
		{Name: "Marvel", Dir: `F:\Comics\Marvel\.yacreaderlibrary`},
		{Name: "Image", Dir: `E:\Comics\Image\.yacreaderlibrary`},
	}
	menu := buildLibrarySwitcherMenu(libraries, libraries[0].Dir, nil, func(dir string) {}, noopOpenBookmark)

	if got := len(menu.Items); got != 2 {
		t.Fatalf("len(menu.Items) = %d, want 2", got)
	}
	if menu.Items[0].Label != "Marvel" {
		t.Errorf("menu.Items[0].Label = %q, want %q", menu.Items[0].Label, "Marvel")
	}
	if menu.Items[1].Label != "Image" {
		t.Errorf("menu.Items[1].Label = %q, want %q", menu.Items[1].Label, "Image")
	}
}

func TestBuildLibrarySwitcherMenu_ChecksTheActiveLibraryOnly(t *testing.T) {
	libraries := []LibraryEntry{
		{Name: "Marvel", Dir: `F:\Comics\Marvel\.yacreaderlibrary`},
		{Name: "Image", Dir: `E:\Comics\Image\.yacreaderlibrary`},
	}
	menu := buildLibrarySwitcherMenu(libraries, libraries[1].Dir, nil, func(dir string) {}, noopOpenBookmark)

	if menu.Items[0].Checked {
		t.Error("menu.Items[0] (Marvel) Checked = true, want false (Image is active)")
	}
	if !menu.Items[1].Checked {
		t.Error("menu.Items[1] (Image) Checked = false, want true (it's the active library)")
	}
}

func TestBuildLibrarySwitcherMenu_ItemActionInvokesOnSwitchWithDir(t *testing.T) {
	libraries := []LibraryEntry{
		{Name: "Marvel", Dir: `F:\Comics\Marvel\.yacreaderlibrary`},
		{Name: "Image", Dir: `E:\Comics\Image\.yacreaderlibrary`},
	}
	var gotDir string
	menu := buildLibrarySwitcherMenu(libraries, libraries[0].Dir, nil, func(dir string) { gotDir = dir }, noopOpenBookmark)

	menu.Items[1].Action()

	if gotDir != libraries[1].Dir {
		t.Errorf("onSwitch called with %q, want %q", gotDir, libraries[1].Dir)
	}
}

// TestBuildLibrarySwitcherMenu_NoBookmarks_NoSeparator confirms an empty
// bookmarks list adds nothing extra -- no dangling separator with
// nothing below it.
func TestBuildLibrarySwitcherMenu_NoBookmarks_NoSeparator(t *testing.T) {
	libraries := []LibraryEntry{{Name: "Marvel", Dir: `F:\Comics\Marvel\.yacreaderlibrary`}}
	menu := buildLibrarySwitcherMenu(libraries, libraries[0].Dir, nil, func(dir string) {}, noopOpenBookmark)

	if got := len(menu.Items); got != 1 {
		t.Fatalf("len(menu.Items) = %d, want 1 (no separator, no bookmarks)", got)
	}
}

// TestBuildLibrarySwitcherMenu_BookmarksAppearAfterSeparator confirms
// the bookmarks section: a separator, then one item per bookmark,
// labeled "<library name> >> <last path segment>".
func TestBuildLibrarySwitcherMenu_BookmarksAppearAfterSeparator(t *testing.T) {
	libraries := []LibraryEntry{
		{Name: "Marvel", Dir: `F:\Comics\Marvel\.yacreaderlibrary`},
		{Name: "Image", Dir: `E:\Comics\Image\.yacreaderlibrary`},
	}
	bookmarks := []BookmarkEntry{
		{LibraryDir: libraries[0].Dir, Path: "/Moon Knight/v1"},
		{LibraryDir: libraries[1].Dir, Path: "/Saga"},
	}
	menu := buildLibrarySwitcherMenu(libraries, libraries[0].Dir, bookmarks, func(dir string) {}, noopOpenBookmark)

	if got := len(menu.Items); got != 5 { // 2 libraries + 1 separator + 2 bookmarks
		t.Fatalf("len(menu.Items) = %d, want 5", got)
	}
	if !menu.Items[2].IsSeparator {
		t.Errorf("menu.Items[2].IsSeparator = false, want true (divider between libraries and bookmarks)")
	}
	if want := "Marvel >> v1"; menu.Items[3].Label != want {
		t.Errorf("menu.Items[3].Label = %q, want %q", menu.Items[3].Label, want)
	}
	if want := "Image >> Saga"; menu.Items[4].Label != want {
		t.Errorf("menu.Items[4].Label = %q, want %q", menu.Items[4].Label, want)
	}
}

// TestBuildLibrarySwitcherMenu_BookmarkActionInvokesOnOpenBookmark
// confirms tapping a bookmark item passes that exact BookmarkEntry
// through, not just its Path.
func TestBuildLibrarySwitcherMenu_BookmarkActionInvokesOnOpenBookmark(t *testing.T) {
	libraries := []LibraryEntry{{Name: "Marvel", Dir: `F:\Comics\Marvel\.yacreaderlibrary`}}
	bookmarks := []BookmarkEntry{{LibraryDir: libraries[0].Dir, Path: "/Moon Knight/v1"}}

	var got BookmarkEntry
	menu := buildLibrarySwitcherMenu(libraries, libraries[0].Dir, bookmarks, func(dir string) {}, func(b BookmarkEntry) { got = b })

	menu.Items[2].Action()

	if got != bookmarks[0] {
		t.Errorf("onOpenBookmark called with %+v, want %+v", got, bookmarks[0])
	}
}

func TestLastPathSegment(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{"/Saga", "Saga"},
		{"/Moon Knight/v1", "v1"},
		{"/A/B/C", "C"},
	}
	for _, tt := range tests {
		if got := lastPathSegment(tt.path); got != tt.want {
			t.Errorf("lastPathSegment(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}
