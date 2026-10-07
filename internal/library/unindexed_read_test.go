package library

import (
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/engine/localscan"
	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/engineworker"
)

func TestUnindexedComicMenuItems(t *testing.T) {
	cases := []struct {
		name string
		uc   UnindexedComic
		want []string
	}{
		{"never opened", UnindexedComic{}, []string{comicMenuLabelMarkRead}},
		// Read without HasProgress is a meaningless zero value, not "read".
		{"stale read flag", UnindexedComic{Read: true}, []string{comicMenuLabelMarkRead}},
		{"in progress", UnindexedComic{HasProgress: true, CurrentPage: 2}, []string{comicMenuLabelMarkRead, comicMenuLabelMarkUnread}},
		{"read", UnindexedComic{HasProgress: true, Read: true}, []string{comicMenuLabelMarkUnread}},
	}
	for _, tc := range cases {
		items := unindexedComicMenuItems(tc.uc, func() {}, func() {})
		var got []string
		for _, it := range items {
			got = append(got, it.Label)
		}
		if len(got) != len(tc.want) {
			t.Errorf("%s: labels = %v, want %v", tc.name, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s: labels = %v, want %v", tc.name, got, tc.want)
				break
			}
		}
	}
}

func TestSetUnindexedRead_UpdatesEngineAndTile(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		scanResults: map[string]localscan.Result{
			"/": {Files: []localscan.ScannedFile{{Name: "New 01.cbz", Hash: "n1", NumPages: 10}}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	unindexed := func() *UnindexedComic {
		for _, it := range v.cachedItems {
			if it.unindexedComic != nil {
				return it.unindexedComic
			}
		}
		t.Fatal("no unindexed item in cachedItems")
		return nil
	}

	v.setUnindexedRead(*unindexed(), true)
	drainUntil(t, pending, func() bool { return unindexed().HasProgress })
	if uc := unindexed(); !uc.HasProgress || !uc.Read || uc.CurrentPage != 9 {
		t.Errorf("after mark read: %+v, want HasProgress/Read, CurrentPage 9", *uc)
	}

	v.setUnindexedRead(*unindexed(), false)
	drainUntil(t, pending, func() bool { return !unindexed().HasProgress })
	if uc := unindexed(); uc.HasProgress || uc.Read || uc.CurrentPage != 0 {
		t.Errorf("after mark unread: %+v, want no progress", *uc)
	}

	want := []setReadCall{{"n1", true}, {"n1", false}}
	if len(engine.unindexedReadCalls) != 2 || engine.unindexedReadCalls[0] != want[0] || engine.unindexedReadCalls[1] != want[1] {
		t.Errorf("engine calls = %+v, want %+v", engine.unindexedReadCalls, want)
	}
}
