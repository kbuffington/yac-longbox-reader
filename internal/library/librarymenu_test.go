package library

import "testing"

func TestBuildLibrarySwitcherMenu_OneItemPerLibrary(t *testing.T) {
	libraries := []LibraryEntry{
		{Name: "Marvel", Dir: `F:\Comics\Marvel\.yacreaderlibrary`},
		{Name: "Image", Dir: `E:\Comics\Image\.yacreaderlibrary`},
	}
	menu := buildLibrarySwitcherMenu(libraries, libraries[0].Dir, func(dir string) {})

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
	menu := buildLibrarySwitcherMenu(libraries, libraries[1].Dir, func(dir string) {})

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
	menu := buildLibrarySwitcherMenu(libraries, libraries[0].Dir, func(dir string) { gotDir = dir })

	menu.Items[1].Action()

	if gotDir != libraries[1].Dir {
		t.Errorf("onSwitch called with %q, want %q", gotDir, libraries[1].Dir)
	}
}
