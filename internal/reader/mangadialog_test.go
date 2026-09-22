package reader

import (
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func TestMangaDialog_TitleFollowsState(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	d := showMangaModeDialog(win, false, func(MangaScope) {}, func() {})
	if got := d.dialog.Title(); got != "Enable Manga Mode" {
		t.Errorf("title = %q, want Enable Manga Mode", got)
	}
	d.hide()
	d = showMangaModeDialog(win, true, func(MangaScope) {}, func() {})
	if got := d.dialog.Title(); got != "Disable Manga Mode" {
		t.Errorf("title = %q, want Disable Manga Mode", got)
	}
}

func TestMangaDialog_Buttons(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	cases := []struct {
		name      string
		btn       func(d *mangaModeDialog) *widget.Button
		wantScope MangaScope
		wantCall  bool
	}{
		{"comic", func(d *mangaModeDialog) *widget.Button { return d.comicBtn }, MangaScopeComic, true},
		{"folder", func(d *mangaModeDialog) *widget.Button { return d.folderBtn }, MangaScopeFolder, true},
		{"cancel", func(d *mangaModeDialog) *widget.Button { return d.cancelBtn }, 0, false},
	}
	for _, c := range cases {
		var called, closed bool
		var got MangaScope
		d := showMangaModeDialog(win, false, func(s MangaScope) { called = true; got = s }, func() { closed = true })
		test.Tap(c.btn(d))
		if called != c.wantCall || (called && got != c.wantScope) {
			t.Errorf("%s: called=%v scope=%v, want %v/%v", c.name, called, got, c.wantCall, c.wantScope)
		}
		if !closed {
			t.Errorf("%s: onClose not called", c.name)
		}
	}
}
