package library

import (
	"errors"
	"testing"
	"time"

	"longbox-reader/engine/yacreader"
)

func TestOpenContainingFolder_RevealsArchivePath(t *testing.T) {
	v, _ := startBackdropTestView(t, backdropTestEngine(), nil)
	got := make(chan string, 1)
	v.revealInFolder = func(path string) error { got <- path; return nil }

	v.openContainingFolder(yacreader.Comic{Hash: "a1", FileName: "A 1.cbz"})

	select {
	case p := <-got:
		if p != "/lib/A/A 1.cbz" {
			t.Errorf("revealed %q, want %q", p, "/lib/A/A 1.cbz")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("revealInFolder not called")
	}
}

func TestOpenContainingFolder_NotInLibrary_ShowsErrorWithoutRevealing(t *testing.T) {
	v, pending := startBackdropTestView(t, backdropTestEngine(), nil)
	called := false
	v.revealInFolder = func(string) error { called = true; return nil }

	v.openContainingFolder(yacreader.Comic{Hash: "missing", FileName: "Gone.cbz"})
	drainOne(t, pending) // error dialog dispatch

	if called {
		t.Error("revealInFolder called for a comic not in the library")
	}
}

func TestOpenContainingFolder_RevealError_Dispatched(t *testing.T) {
	v, pending := startBackdropTestView(t, backdropTestEngine(), nil)
	v.revealInFolder = func(string) error { return errors.New("boom") }

	v.openContainingFolder(yacreader.Comic{Hash: "a1"})
	drainOne(t, pending) // error dialog dispatch
}

func TestOpenUnindexedContainingFolder_RevealsFilePath(t *testing.T) {
	v, _ := startBackdropTestView(t, backdropTestEngine(), nil)
	got := make(chan string, 1)
	v.revealInFolder = func(path string) error { got <- path; return nil }

	v.openUnindexedContainingFolder(UnindexedComic{Name: "New 01.cbz", FolderPath: "/A"})

	select {
	case p := <-got:
		if p != "/A/New 01.cbz" { // fakeEngine.UnindexedComicPath
			t.Errorf("revealed %q, want %q", p, "/A/New 01.cbz")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("revealInFolder not called")
	}
}
