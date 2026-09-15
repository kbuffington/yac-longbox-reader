# Inline Page-Load-Error Indicator Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the `dialog.ShowError` popup shown when a comic page fails to decode (corrupt data, an unsupported format like animated GIF, a truncated archive entry) with an inline "Page can not be loaded" indicator drawn directly in the Reader's page area, so reading can continue past the broken page instead of being interrupted by a dialog.

**Architecture:** A new `comic.ErrPageLoadFailed` sentinel threads from `engine/comic`'s decode path up through `enginestate.State.OpenComic`, `internal/reader/spread.go`'s pure spread-resolution functions, and `internal/reader/view.go`'s navigation methods -- every layer distinguishes "this page's pixels didn't decode" (tolerated, shown inline) from every other failure mode (still a popup, unchanged). A new `pageArea` widget (`pagearea.go`) renders the inline card, following the existing `moreIcon`/`continueIndicator` pattern already in that package.

**Tech Stack:** Go 1.25, Fyne v2.8.0, SQLite (`modernc.org/sqlite`) -- no new dependencies.

**Spec:** `docs/superpowers/specs/2026-09-15-reader-page-load-error-indicator-design.md` (read this first for the full rationale behind each change below).

---

## Task 1: `engine/comic` -- `ErrPageLoadFailed` sentinel and `SetCurrentPage` restructure

**Files:**
- Modify: `engine/comic/session.go:22-28` (const block, add sentinel after it), `engine/comic/session.go:237-247` (`pageImage`), `engine/comic/session.go:260-312` (`SetCurrentPage` + its doc comment)
- Test: `engine/comic/session_test.go`

- [ ] **Step 1: Write the failing tests**

Add to `engine/comic/session_test.go` (needs new imports `"errors"` and `"fmt"` alongside the existing `"archive/zip"`, `"database/sql"`, `"os"`, `"path/filepath"`, `"strings"`, `"testing"`):

```go
// newBadPageZip creates a temp .cbz with pageCount recognized image-name
// entries ("page1.jpg", "page2.jpg", ...); the entry at badIndex (0-based)
// contains bytes that open fine (archive.OpenZip only filters by
// extension, see isImageName) but fail to decode as an image. Every
// other entry is a placeholder too -- these tests never navigate to a
// page other than badIndex, so no entry needs to be real image data.
// Mirrors internal/enginestate/state_test.go's identical fixture.
func newBadPageZip(t *testing.T, pageCount, badIndex int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bad.cbz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create bad.cbz: %v", err)
	}
	zw := zip.NewWriter(f)
	for i := 0; i < pageCount; i++ {
		entry, err := zw.Create(fmt.Sprintf("page%d.jpg", i+1))
		if err != nil {
			t.Fatalf("create zip entry %d: %v", i, err)
		}
		content := []byte("placeholder, never decoded by these tests")
		if i == badIndex {
			content = []byte("not actually a jpeg")
		}
		if _, err := entry.Write(content); err != nil {
			t.Fatalf("write zip entry %d: %v", i, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close bad.cbz: %v", err)
	}
	return path
}

// TestSession_SetCurrentPage_DecodeFailure_NotLastPage_AdvancesButDoesNotMarkRead
// covers the core behavior change: a page that fails to decode still
// advances s.current and persists the position, and (since it's not the
// last page) does not touch the read flag.
func TestSession_SetCurrentPage_DecodeFailure_NotLastPage_AdvancesButDoesNotMarkRead(t *testing.T) {
	store := newTestStore(t)
	path := newBadPageZip(t, 2, 0) // 2 pages total, page 0 (index 0) is bad
	s, err := Open(path, "bad-mid-hash", 1, true, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	img, err := s.SetCurrentPage(0)
	if img != nil {
		t.Errorf("SetCurrentPage() image = %v, want nil", img)
	}
	if !errors.Is(err, ErrPageLoadFailed) {
		t.Fatalf("SetCurrentPage() error = %v, want ErrPageLoadFailed", err)
	}
	if s.CurrentPage() != 0 {
		t.Errorf("CurrentPage() = %d, want 0 (position still advances despite the decode failure)", s.CurrentPage())
	}

	rec, ok, err := store.Get("bad-mid-hash")
	if err != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, err)
	}
	if rec.CurrentPage != 0 {
		t.Errorf("stored CurrentPage = %d, want 0 (position persisted despite the decode failure)", rec.CurrentPage)
	}
	if rec.Read {
		t.Error("comic should be auto-unmarked read after navigating away from the last page to a page that fails to decode")
	}
}

// TestSession_SetCurrentPage_DecodeFailure_LastPage_StillAutoMarksRead
// covers the last-page auto-mark-read path: the position was reached,
// which is what triggers the mark -- whether the pixels rendered is
// orthogonal.
func TestSession_SetCurrentPage_DecodeFailure_LastPage_StillAutoMarksRead(t *testing.T) {
	store := newTestStore(t)
	path := newBadPageZip(t, 1, 0) // 1 page total, and it's bad
	s, err := Open(path, "bad-last-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	img, err := s.SetCurrentPage(0)
	if img != nil {
		t.Errorf("SetCurrentPage() image = %v, want nil", img)
	}
	if !errors.Is(err, ErrPageLoadFailed) {
		t.Fatalf("SetCurrentPage() error = %v, want ErrPageLoadFailed", err)
	}

	rec, ok, err := store.Get("bad-last-hash")
	if err != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, err)
	}
	if !rec.Read {
		t.Error("comic should be auto-marked read on reaching the last page, even though its image failed to decode")
	}
}

// TestSession_PeekPage_DecodeFailure_ReturnsErrPageLoadFailed confirms
// PeekPage's error is wrapped the same way, with no side effects (it
// never touches s.current or the progress store).
func TestSession_PeekPage_DecodeFailure_ReturnsErrPageLoadFailed(t *testing.T) {
	store := newTestStore(t)
	path := newBadPageZip(t, 2, 1) // page index 1 is bad
	s, err := Open(path, "peek-bad-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	img, err := s.PeekPage(1)
	if img != nil {
		t.Errorf("PeekPage() image = %v, want nil", img)
	}
	if !errors.Is(err, ErrPageLoadFailed) {
		t.Fatalf("PeekPage() error = %v, want ErrPageLoadFailed", err)
	}
	if s.CurrentPage() != 0 {
		t.Errorf("CurrentPage() = %d, want 0 (PeekPage must not move current)", s.CurrentPage())
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./engine/comic/... -run TestSession_SetCurrentPage_DecodeFailure -v` and `.\test.ps1 ./engine/comic/... -run TestSession_PeekPage_DecodeFailure -v`
Expected: FAIL -- compile error (`ErrPageLoadFailed` undefined), or once that's stubbed, assertion failures (current behavior returns `nil, err` immediately without advancing position/persisting).

- [ ] **Step 3: Implement**

In `engine/comic/session.go`, add the sentinel after the existing const block (after line 28, before `type Session struct`):

```go
// ErrPageLoadFailed wraps a page decode/archive-read failure. Callers use
// errors.Is against it to tell "this page's pixels couldn't be produced"
// apart from SetCurrentPage/PeekPage's other failure modes (progress
// persistence, checkpoint push), which a UI needs to handle differently.
var ErrPageLoadFailed = errors.New("page failed to load")
```

Change `pageImage` (lines 237-247) to wrap its decode error:

```go
func (s *Session) pageImage(i int) (image.Image, error) {
	if img, ok := s.cache.Get(i); ok {
		return img, nil
	}
	img, err := decodeArchivePage(s.arc, i)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPageLoadFailed, err)
	}
	s.cache.Put(i, img)
	return img, nil
}
```

Replace `SetCurrentPage`'s doc comment and body (lines 260-312) with:

```go
// SetCurrentPage moves to page i, returning its decoded pixels. s.current
// never advances ahead of what's durably persisted in the Progress Store:
// it is only updated after the current-page write has been committed --
// regardless of whether the page's image itself decoded successfully (a
// decode failure is reported via the returned error, wrapping
// ErrPageLoadFailed, but does not block position tracking; see that
// sentinel's doc comment). Reaching the last page automatically marks the
// comic read; navigating away from it (to any other page, having
// previously reached it) automatically clears that flag again -- the read
// status always reflects whether the last page is the one actually on
// screen, independent of whether that page's pixels rendered. If marking/
// unmarking the comic read fails, that's a best-effort step reported via
// the returned error, but the already-successfully-decoded page data (if
// any) is still returned rather than discarded.
//
// s.read mirrors the Store's own value so ordinary navigation through
// the bulk of an unread comic never issues a redundant SetRead/
// Checkpoint round trip -- only an actual read->unread or unread->read
// transition does.
func (s *Session) SetCurrentPage(i int) (image.Image, error) {
	if i < 0 || i >= s.PageCount() {
		return nil, fmt.Errorf("page index %d out of range (0-%d)", i, s.PageCount()-1)
	}
	data, loadErr := s.pageImage(i)
	if err := s.progress.SetCurrentPage(s.hash, i); err != nil {
		return nil, fmt.Errorf("persist current page %d: %w", i, err)
	}
	s.current = i
	switch {
	case i == s.PageCount()-1:
		if err := s.progress.SetRead(s.hash, true); err != nil {
			s.prefetchForward(i)
			return data, fmt.Errorf("mark comic read: %w", err)
		}
		s.read = true
		if err := Checkpoint(s.progress, s.writer, s.hash); err != nil {
			s.prefetchForward(i)
			return data, fmt.Errorf("checkpoint after auto mark read: %w", err)
		}
	case s.read:
		if err := s.progress.SetRead(s.hash, false); err != nil {
			s.prefetchForward(i)
			return data, fmt.Errorf("mark comic unread: %w", err)
		}
		s.read = false
		if err := Checkpoint(s.progress, s.writer, s.hash); err != nil {
			s.prefetchForward(i)
			return data, fmt.Errorf("checkpoint after auto mark unread: %w", err)
		}
	}
	s.prefetchForward(i)
	return data, loadErr
}
```

(`PeekPage` and `CurrentPageImage` need no code changes -- per the spec, every error either can return is already `ErrPageLoadFailed`-wrapped once `pageImage` wraps it.)

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./engine/comic/... -v`
Expected: PASS -- including the pre-existing tests (`TestSession_NavigationAndAutoRead`, `TestSession_SetCurrentPage_OutOfRange`, etc.), which exercise only successful decodes and are unaffected by this restructure.

- [ ] **Step 5: Commit**

```bash
git add engine/comic/session.go engine/comic/session_test.go
git commit -m "$(cat <<'EOF'
engine/comic: add ErrPageLoadFailed, decouple position from decode success

SetCurrentPage now advances s.current and persists the position even
when a page fails to decode, so Next/Prev can step past a broken page
instead of recomputing the same target forever. Only a genuine
persist/checkpoint failure still blocks position tracking.

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 2: `internal/enginestate` -- `OpenComic` tolerates a broken opening/resumed page

**Files:**
- Modify: `internal/enginestate/state.go:1-15` (imports), `internal/enginestate/state.go:182-212` (`OpenComic`)
- Test: `internal/enginestate/state_test.go` (rewrite `TestOpenComic_FailedPageDecode_DoesNotLeaveSessionStuck`, lines 620-726)

- [ ] **Step 1: Rewrite the existing test to assert the new behavior (and watch it fail)**

The existing `TestOpenComic_FailedPageDecode_DoesNotLeaveSessionStuck` (`state_test.go:620-726`) opens a bad comic expecting a hard failure, then opens a *different* comic without closing the first, expecting that to succeed -- both assumptions are wrong under the new design. Replace lines 715-725 (leave lines 711-714's `badComics, err := s.ComicsInFolder(3)` / length-check setup untouched -- the replacement below still references `badComics`, so that declaration must stay in scope) with:

```go
	if img, err := s.OpenComic(badComics[0]); img != nil || !errors.Is(err, comic.ErrPageLoadFailed) {
		t.Fatalf("OpenComic(bad) = %v, %v, want nil, ErrPageLoadFailed", img, err)
	}

	// The session is committed even though the page failed to decode, so a
	// second OpenComic (for a *different* comic) without closing the first
	// must now report "already open" -- not succeed.
	goodComics, err := s.ComicsInFolder(2)
	if err != nil || len(goodComics) != 1 {
		t.Fatalf("ComicsInFolder(good) = %+v, %v", goodComics, err)
	}
	if _, err := s.OpenComic(goodComics[0]); err == nil {
		t.Fatal("OpenComic(good) without closing the failed one first = nil error, want \"already open\"")
	}

	// Closing the stuck-open bad comic, then opening the good one, must
	// work normally.
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}
	if _, err := s.OpenComic(goodComics[0]); err != nil {
		t.Fatalf("OpenComic(good) after CloseComic() error = %v, want nil", err)
	}
```

Rename the test to `TestOpenComic_FailedPageDecode_StillCommitsSession` (its old name/premise, "does not leave session stuck," is no longer accurate -- the new premise is "the session commits, and the normal `CloseComic` -> open-the-next-one sequence is what recovers it"). Update its leading doc comment (`state_test.go:608-619`) too, which currently describes the old bug this test used to prove was fixed ("OpenComic set State.session as soon as comic.Open succeeded... OpenComic correctly reported the error, but had already left State.session pointing at a Session...") -- replace it with a comment describing the new premise, e.g.:

```go
// TestOpenComic_FailedPageDecode_StillCommitsSession confirms OpenComic
// commits sess to State.session even when the opening page fails to
// decode (comic.ErrPageLoadFailed) -- a comic whose archive opens fine
// but whose first page isn't valid image data must still open (so the
// Reader can show an inline error on that page), which means a second
// OpenComic for a different comic now correctly hits the "already open"
// guard until CloseComic runs, exactly like any other open comic.
```

Add `"errors"` and `"longbox-reader/engine/comic"` to `state_test.go`'s import block (currently `"archive/zip"`, `"database/sql"`, `"fmt"`, `"os"`, `"path/filepath"`, `"testing"`, `_ "modernc.org/sqlite"`, `"longbox-reader/engine/progress"`, `"longbox-reader/engine/yacreader"`).

- [ ] **Step 2: Run the test to verify it fails**

Run: `.\test.ps1 ./internal/enginestate/... -run TestOpenComic_FailedPageDecode_StillCommitsSession -v`
Expected: FAIL -- `OpenComic(bad)` currently returns a non-`ErrPageLoadFailed`-comparable state (session never committed), so the new assertions don't hold.

- [ ] **Step 3: Implement**

Add `"errors"` to `state.go`'s import block (currently `"fmt"`, `"image"`, `"path/filepath"`, `"longbox-reader/engine/comic"`, `"longbox-reader/engine/progress"`, `"longbox-reader/engine/yacreader"` -- `"longbox-reader/engine/comic"` is already there).

Replace `OpenComic`'s final block (`state.go:196-211`, everything from the "Only commit sess..." comment through the final `return img, nil`) with:

```go
	// sess is committed to s.session once comic.Open succeeds, regardless
	// of whether the opening/resumed page's image itself decodes -- comic.Open
	// succeeding only means the archive opened and listed at least one page
	// (see its own doc comment), not that the page is valid image data. A
	// decode failure here is reported via the returned error (wrapping
	// comic.ErrPageLoadFailed) but does not block committing sess: the
	// Reader still opens (showing an inline error on that page -- see
	// internal/reader) and CloseComic works normally afterward. Committing
	// sess unconditionally on any comic.Open success (not just a decode
	// success) is what avoids the failure mode this comment used to warn
	// about: leaving s.session nil after a failed open, permanently
	// tripping the "already open" guard above once the Reader never got a
	// chance to call CloseComic.
	img, err := sess.CurrentPageImage()
	if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
		sess.Close()
		return nil, err
	}
	s.session = sess
	s.sessionFolderID = c.FolderID
	s.sessionHash = c.Hash
	return img, err
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/enginestate/... -v`
Expected: PASS -- including every other existing `OpenComic`/`CloseComic` test, which exercise only successful decodes and are unaffected.

- [ ] **Step 5: Commit**

```bash
git add internal/enginestate/state.go internal/enginestate/state_test.go
git commit -m "$(cat <<'EOF'
enginestate: OpenComic tolerates a broken opening/resumed page

Previously any decode failure on the opening page closed the session
and refused to open the comic at all -- the single most likely trigger
for a page-load-error indicator (a broken page at exactly the position
a comic opens or resumes to) never reached the Reader. Now the session
commits regardless, and the caller distinguishes the tolerated case via
errors.Is(err, comic.ErrPageLoadFailed).

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 3: `internal/reader/spread.go` -- per-slot load-failure tracking

**Files:**
- Modify: `internal/reader/spread.go:1-3` (imports), `:83-179` (`spreadResolution`, `resolveArbitrary`, `resolveFrom`)
- Test: `internal/reader/spread_test.go`

- [ ] **Step 1: Write the failing tests**

Add `"longbox-reader/engine/comic"` to `spread_test.go`'s import block (currently `"errors"`, `"image"`, `"testing"`) -- needed for `comic.ErrPageLoadFailed` in the `fetchTracker.fetch` change below.

Extend `spread_test.go`'s `fetchTracker` (currently `pages map[int]image.Image` + `calls []int`, its `fetch` method always returning `nil` error) to support a page that fails, and add table-driven failure-path tests:

```go
// fails, if set, makes fetch return comic.ErrPageLoadFailed for that page
// index instead of its pages[] entry.
type fetchTracker struct {
	pages map[int]image.Image
	fails map[int]bool
	calls []int
}

func (f *fetchTracker) fetch(i int) (image.Image, error) {
	f.calls = append(f.calls, i)
	if f.fails[i] {
		return nil, comic.ErrPageLoadFailed
	}
	return f.pages[i], nil
}
```

(This is a change to the existing `fetchTracker`/`fetch` -- every existing test using them keeps working unchanged, since `fails` defaults to a nil map and `nil[i]` is always `false`.)

Add:

```go
func TestResolveArbitrary_LeftFails_ContinuesWithRightShown(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{1: tallTestImage()}, fails: map[int]bool{0: true}}
	res, err := resolveArbitrary(PageDisplayTwoPage, 4, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v, want nil (load failure must not abort the resolution)", err)
	}
	if !res.leftFailed || res.rightFailed {
		t.Errorf("resolveArbitrary() leftFailed=%v rightFailed=%v, want true, false", res.leftFailed, res.rightFailed)
	}
	if res.left != 0 || res.right != 1 || !res.hasRight || res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=0 right=1 hasRight=true showMore=false", res)
	}
	if res.rightImg == nil {
		t.Error("res.rightImg = nil, want the successfully-fetched right page")
	}
}

func TestResolveArbitrary_RightFails_ContinuesWithLeftShown(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{0: tallTestImage()}, fails: map[int]bool{1: true}}
	res, err := resolveArbitrary(PageDisplayTwoPage, 4, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v, want nil", err)
	}
	if res.leftFailed || !res.rightFailed {
		t.Errorf("resolveArbitrary() leftFailed=%v rightFailed=%v, want false, true", res.leftFailed, res.rightFailed)
	}
	if res.left != 0 || res.right != 1 || !res.hasRight || res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=0 right=1 hasRight=true showMore=false (a failed decode is never treated as wide)", res)
	}
	if res.leftImg == nil {
		t.Error("res.leftImg = nil, want the successfully-fetched left page")
	}
}

func TestResolveArbitrary_BothFail_ResolutionStillCompletes(t *testing.T) {
	f := &fetchTracker{fails: map[int]bool{0: true, 1: true}}
	res, err := resolveArbitrary(PageDisplayTwoPage, 4, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v, want nil", err)
	}
	if !res.leftFailed || !res.rightFailed {
		t.Errorf("resolveArbitrary() leftFailed=%v rightFailed=%v, want true, true", res.leftFailed, res.rightFailed)
	}
	if res.left != 0 || res.right != 1 || !res.hasRight {
		t.Errorf("resolveArbitrary() = %+v, want left=0 right=1 hasRight=true", res)
	}
}

// TestResolveArbitrary_TargetNotLeft_FetchLeftTargetFails covers the one
// branch (target != left) where a failure's image field isn't a fixed
// 1:1 mapping from which callback failed: in the fallthrough (neither
// page wide) case, targetImg (fetchLeft(target)'s result) becomes the
// resolution's rightImg -- target displays as the spread's right member
// here -- so a fetchLeft(target) failure surfaces as rightFailed, not
// leftFailed.
func TestResolveArbitrary_TargetNotLeft_FetchLeftTargetFails(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{21: tallTestImage()}, fails: map[int]bool{22: true}}
	res, err := resolveArbitrary(PageDisplayTwoPageCover, 23, 22, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v, want nil", err)
	}
	if res.leftFailed || !res.rightFailed {
		t.Errorf("resolveArbitrary() leftFailed=%v rightFailed=%v, want false, true", res.leftFailed, res.rightFailed)
	}
	if res.left != 21 || res.right != 22 || !res.hasRight {
		t.Errorf("resolveArbitrary() = %+v, want left=21 right=22 hasRight=true", res)
	}
}

// TestResolveArbitrary_TargetNotLeft_PeekRightLeftFails covers the same
// branch's other callback: peekRight(left)'s result becomes leftImg
// (left is genuinely the resolution's left here), so a peekRight(left)
// failure surfaces as leftFailed, not rightFailed -- the mirror image of
// the test above.
func TestResolveArbitrary_TargetNotLeft_PeekRightLeftFails(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{22: tallTestImage()}, fails: map[int]bool{21: true}}
	res, err := resolveArbitrary(PageDisplayTwoPageCover, 23, 22, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v, want nil", err)
	}
	if !res.leftFailed || res.rightFailed {
		t.Errorf("resolveArbitrary() leftFailed=%v rightFailed=%v, want true, false", res.leftFailed, res.rightFailed)
	}
	if res.left != 21 || res.right != 22 || !res.hasRight {
		t.Errorf("resolveArbitrary() = %+v, want left=21 right=22 hasRight=true", res)
	}
}

func TestResolveFrom_AnchorFails_ContinuesWithRightShown(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{3: tallTestImage()}, fails: map[int]bool{2: true}}
	res, err := resolveFrom(PageDisplayTwoPage, 6, 2, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom() error = %v, want nil", err)
	}
	if !res.leftFailed || res.rightFailed {
		t.Errorf("resolveFrom() leftFailed=%v rightFailed=%v, want true, false", res.leftFailed, res.rightFailed)
	}
	if res.left != 2 || res.right != 3 || !res.hasRight {
		t.Errorf("resolveFrom() = %+v, want left=2 right=3 hasRight=true", res)
	}
}

func TestResolveFrom_RightFails_ContinuesWithLeftShown(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{2: tallTestImage()}, fails: map[int]bool{3: true}}
	res, err := resolveFrom(PageDisplayTwoPage, 6, 2, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom() error = %v, want nil", err)
	}
	if res.leftFailed || !res.rightFailed {
		t.Errorf("resolveFrom() leftFailed=%v rightFailed=%v, want false, true", res.leftFailed, res.rightFailed)
	}
	if res.left != 2 || res.right != 3 || !res.hasRight {
		t.Errorf("resolveFrom() = %+v, want left=2 right=3 hasRight=true", res)
	}
}

// TestResolveArbitrary_FetchLeftError_Propagates (already existing,
// unmodified) must still pass unchanged: a non-ErrPageLoadFailed error
// still aborts the whole resolution.
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./internal/reader/... -run TestResolveArbitrary_.*Fail -v` and `.\test.ps1 ./internal/reader/... -run TestResolveFrom_.*Fail -v`
Expected: FAIL -- compile error (`leftFailed`/`rightFailed` fields, `comic` import undefined), or once stubbed, every current call site returns `spreadResolution{}, err` immediately on any error.

- [ ] **Step 3: Implement**

Add imports to `spread.go` (currently only `"image"`):

```go
import (
	"errors"
	"image"

	"longbox-reader/engine/comic"
)
```

Add `leftFailed, rightFailed bool` to `spreadResolution` (line ~94, after `hasRight, showMore bool`):

```go
type spreadResolution struct {
	left, right        int
	leftImg, rightImg  image.Image
	hasRight, showMore bool
	leftFailed, rightFailed bool
}
```

Replace `resolveArbitrary` (lines 105-145) with:

```go
func resolveArbitrary(mode PageDisplayMode, total, target int, fetchLeft, peekRight func(int) (image.Image, error)) (spreadResolution, error) {
	left, right, hasRight := spreadFor(mode, total, target)

	if target != left {
		targetImg, err := fetchLeft(target)
		targetFailed := false
		if err != nil {
			if !errors.Is(err, comic.ErrPageLoadFailed) {
				return spreadResolution{}, err
			}
			targetFailed = true
		}
		if isWidePage(targetImg) {
			return spreadResolution{left: target, leftImg: targetImg, leftFailed: targetFailed}, nil
		}
		leftImg, err := peekRight(left)
		leftFailed := false
		if err != nil {
			if !errors.Is(err, comic.ErrPageLoadFailed) {
				return spreadResolution{}, err
			}
			leftFailed = true
		}
		if isWidePage(leftImg) {
			return spreadResolution{left: target, leftImg: targetImg, leftFailed: targetFailed}, nil
		}
		return spreadResolution{left: left, right: target, leftImg: leftImg, rightImg: targetImg,
			hasRight: true, leftFailed: leftFailed, rightFailed: targetFailed}, nil
	}

	leftImg, err := fetchLeft(left)
	leftFailed := false
	if err != nil {
		if !errors.Is(err, comic.ErrPageLoadFailed) {
			return spreadResolution{}, err
		}
		leftFailed = true
	}
	if !hasRight {
		return spreadResolution{left: left, leftImg: leftImg, leftFailed: leftFailed}, nil
	}
	if isWidePage(leftImg) {
		return spreadResolution{left: left, right: right, leftImg: leftImg, showMore: true, leftFailed: leftFailed}, nil
	}

	rightImg, err := peekRight(right)
	rightFailed := false
	if err != nil {
		if !errors.Is(err, comic.ErrPageLoadFailed) {
			return spreadResolution{}, err
		}
		rightFailed = true
	}
	if isWidePage(rightImg) {
		return spreadResolution{left: left, right: right, leftImg: leftImg, rightImg: rightImg, showMore: true,
			leftFailed: leftFailed, rightFailed: rightFailed}, nil
	}
	return spreadResolution{left: left, right: right, leftImg: leftImg, rightImg: rightImg, hasRight: true,
		leftFailed: leftFailed, rightFailed: rightFailed}, nil
}
```

Replace `resolveFrom` (lines 153-179) with:

```go
func resolveFrom(mode PageDisplayMode, total, anchor int, fetchLeft, peekRight func(int) (image.Image, error)) (spreadResolution, error) {
	leftImg, err := fetchLeft(anchor)
	leftFailed := false
	if err != nil {
		if !errors.Is(err, comic.ErrPageLoadFailed) {
			return spreadResolution{}, err
		}
		leftFailed = true
	}
	if mode == PageDisplayTwoPageCover && anchor == 0 {
		return spreadResolution{left: 0, leftImg: leftImg, leftFailed: leftFailed}, nil
	}
	if isWidePage(leftImg) {
		return spreadResolution{left: anchor, leftImg: leftImg, leftFailed: leftFailed}, nil
	}

	right := anchor + 1
	if right >= total {
		return spreadResolution{left: anchor, leftImg: leftImg, leftFailed: leftFailed}, nil
	}

	rightImg, err := peekRight(right)
	rightFailed := false
	if err != nil {
		if !errors.Is(err, comic.ErrPageLoadFailed) {
			return spreadResolution{}, err
		}
		rightFailed = true
	}
	if isWidePage(rightImg) {
		return spreadResolution{left: anchor, right: right, leftImg: leftImg, rightImg: rightImg, showMore: true,
			leftFailed: leftFailed, rightFailed: rightFailed}, nil
	}
	return spreadResolution{left: anchor, right: right, leftImg: leftImg, rightImg: rightImg, hasRight: true,
		leftFailed: leftFailed, rightFailed: rightFailed}, nil
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/reader/... -run "TestResolveArbitrary|TestResolveFrom|TestIsWidePage|TestSpreadFor|TestDesiredCurrentPage" -v`
Expected: PASS -- all new and pre-existing spread.go tests. (`internal/reader`'s other files won't compile yet -- `view.go`/`view_autodetect.go` still call `resolveArbitrary`/`resolveFrom`/build `spreadResolution` literals the old way in some spots, but nothing in `spread.go`/`spread_test.go` itself references anything not yet defined, and Go type-checks per-file within a package incrementally enough that `go test ./internal/reader/...` will still fail to *build* the package as a whole until Task 4/5 land. Confirm with `go vet ./internal/reader/...` that the only errors remaining are in `view.go`/`view_autodetect.go`/`pagearea.go`, not `spread.go`.)

- [ ] **Step 5: Commit**

```bash
git add internal/reader/spread.go internal/reader/spread_test.go
git commit -m "$(cat <<'EOF'
reader/spread: track per-slot load failures through spread resolution

resolveArbitrary/resolveFrom no longer abort the whole spread
resolution on a page-load failure -- they record which slot failed
and continue, since isWidePage(nil) is already false by design (a
failed decode is never treated as wide).

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 4: `internal/reader/pagearea.go` -- the inline error card widget

**Files:**
- Modify: `internal/reader/pagearea.go` (add widget, wire into `pageArea`, update `pageSpreadLayout.Layout`)
- Test: `internal/reader/pagearea_test.go`

- [ ] **Step 1: Write the failing tests**

Add to `pagearea_test.go`:

```go
// TestPageArea_SetLoadErrors_TogglesCardVisibility covers the cards' own
// show/hide lifecycle in isolation -- View.showSpread is what actually
// drives it in practice (see view_test.go).
func TestPageArea_SetLoadErrors_TogglesCardVisibility(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newPageArea(left, right, color.Black, func(tapZone) {})

	if p.leftError.Visible() || p.rightError.Visible() {
		t.Error("leftError/rightError visible at construction, want both hidden")
	}

	p.SetLoadErrors(true, false)
	if !p.leftError.Visible() || p.rightError.Visible() {
		t.Errorf("after SetLoadErrors(true, false): leftError.Visible()=%v rightError.Visible()=%v, want true, false",
			p.leftError.Visible(), p.rightError.Visible())
	}

	p.SetLoadErrors(false, true)
	if p.leftError.Visible() || !p.rightError.Visible() {
		t.Errorf("after SetLoadErrors(false, true): leftError.Visible()=%v rightError.Visible()=%v, want false, true",
			p.leftError.Visible(), p.rightError.Visible())
	}

	p.SetLoadErrors(false, false)
	if p.leftError.Visible() || p.rightError.Visible() {
		t.Error("after SetLoadErrors(false, false): want both hidden")
	}
}

// TestPageArea_Layout_RightHidden_LeftErrorCentersOverFullArea covers
// single-page mode (and a two-page mode's dangling last page): the
// failed slot is the whole visible area.
func TestPageArea_Layout_RightHidden_LeftErrorCentersOverFullArea(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	p := newPageArea(left, right, color.Black, func(tapZone) {})
	p.SetLoadErrors(true, false)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	wantCenter := fyne.NewPos(150, 50)
	gotCenter := p.leftError.Position().Add(fyne.NewPos(p.leftError.Size().Width/2, p.leftError.Size().Height/2))
	if gotCenter != wantCenter {
		t.Errorf("leftError center = %v, want %v (centered over the full area)", gotCenter, wantCenter)
	}
}

// TestPageArea_Layout_MoreIndicator_LeftErrorCentersOverLeftHalf covers
// the moreIcon-visible branch: left's box is the flush-seam half, and a
// failed left slot can legitimately coexist with a visible moreIcon (see
// the design doc's spread.go section -- left failing doesn't prevent
// right from independently turning out wide).
func TestPageArea_Layout_MoreIndicator_LeftErrorCentersOverLeftHalf(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	p := newPageArea(left, right, color.Black, func(tapZone) {})
	p.ShowMoreIndicator(true)
	p.SetLoadErrors(true, false)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if !p.leftError.Visible() {
		t.Fatal("leftError not visible")
	}
	wantCenter := fyne.NewPos(75, 50) // centered over [0,150]x[0,100]
	gotCenter := p.leftError.Position().Add(fyne.NewPos(p.leftError.Size().Width/2, p.leftError.Size().Height/2))
	if gotCenter != wantCenter {
		t.Errorf("leftError center = %v, want %v (centered over the left half box)", gotCenter, wantCenter)
	}
}

// TestPageArea_Layout_BalancedSpread_ErrorsCenterOverEachPagesOwnBox is
// the headline scenario: an ordinary two-page spread where each page has
// its own aspect-derived box (via layoutBalancedSpread), not a fixed
// half-width -- the error card must center over the SAME box the real
// page image ends up in, read back from left/right's own post-layout
// Position()/Size(), not recomputed independently.
func TestPageArea_Layout_BalancedSpread_ErrorsCenterOverEachPagesOwnBox(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	left.Image = image.NewRGBA(image.Rect(0, 0, 100, 1000)) // natural width 10 at height 100
	right := canvas.NewImageFromResource(nil)
	right.Image = image.NewRGBA(image.Rect(0, 0, 50, 1000)) // natural width 5 at height 100
	p := newPageArea(left, right, color.Black, func(tapZone) {})
	p.SetLoadErrors(true, true)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	wantLeftCenter := left.Position().Add(fyne.NewPos(left.Size().Width/2, left.Size().Height/2))
	gotLeftCenter := p.leftError.Position().Add(fyne.NewPos(p.leftError.Size().Width/2, p.leftError.Size().Height/2))
	if gotLeftCenter != wantLeftCenter {
		t.Errorf("leftError center = %v, want %v (left's own rendered box, not a fixed half)", gotLeftCenter, wantLeftCenter)
	}

	wantRightCenter := right.Position().Add(fyne.NewPos(right.Size().Width/2, right.Size().Height/2))
	gotRightCenter := p.rightError.Position().Add(fyne.NewPos(p.rightError.Size().Width/2, p.rightError.Size().Height/2))
	if gotRightCenter != wantRightCenter {
		t.Errorf("rightError center = %v, want %v (right's own rendered box, not a fixed half)", gotRightCenter, wantRightCenter)
	}

	// left and right have different natural widths (10 vs 5), so this
	// assertion would trivially pass even with the old fixed-half-width
	// math if left/right's boxes happened to be equal -- confirm they
	// aren't, so the two centers above are a real test of per-box reading.
	if left.Size() == right.Size() {
		t.Fatal("test setup: left and right must render at different sizes for this assertion to be meaningful")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./internal/reader/... -run TestPageArea_SetLoadErrors -v` and `.\test.ps1 ./internal/reader/... -run TestPageArea_Layout_.*Error -v`
Expected: FAIL -- compile error (`p.leftError`/`p.rightError`/`SetLoadErrors` undefined).

- [ ] **Step 3: Implement**

Add near the top of `pagearea.go`, after the existing `moreIndicatorIconSize` const (line 45):

```go
// pageLoadErrorIconSize/Padding/Gap/CornerRadius size the inline
// "page can't load" card -- same visual treatment as continueIndicator
// (translucent rounded card, forced-white content via overlayBarColors),
// centered over the failed slot's own box instead of edge-anchored.
const (
	pageLoadErrorIconSize     float32 = 48
	pageLoadErrorPadding      float32 = 16
	pageLoadErrorGap          float32 = 10
	pageLoadErrorCornerRadius float32 = 8
)

var pageLoadErrorLabel = "Page can not be loaded"

// pageLoadError is the inline card shown in place of a page's image when
// that page failed to decode -- one instance per slot (pageArea's
// leftError/rightError), positioned by pageSpreadLayout.
type pageLoadError struct {
	widget.BaseWidget
	bg      *canvas.Rectangle
	icon    *widget.Icon
	label   *widget.Label
	content fyne.CanvasObject
}

func newPageLoadError() *pageLoadError {
	e := &pageLoadError{
		bg:    canvas.NewRectangle(continueIndicatorBgColor),
		icon:  widget.NewIcon(theme.ErrorIcon()),
		label: widget.NewLabel(pageLoadErrorLabel),
	}
	e.bg.CornerRadius = pageLoadErrorCornerRadius
	e.label.Alignment = fyne.TextAlignCenter
	iconBox := container.NewGridWrap(fyne.NewSize(pageLoadErrorIconSize, pageLoadErrorIconSize), e.icon)
	inner := container.New(layout.NewCustomPaddedVBoxLayout(pageLoadErrorGap), container.NewCenter(iconBox), e.label)
	padded := container.New(layout.NewCustomPaddedLayout(
		pageLoadErrorPadding, pageLoadErrorPadding, pageLoadErrorPadding, pageLoadErrorPadding), inner)
	e.content = container.NewThemeOverride(container.NewStack(e.bg, padded), overlayBarColors{theme.DefaultTheme()})
	e.ExtendBaseWidget(e)
	e.Hide()
	return e
}

func (e *pageLoadError) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(e.content) }

// setVisible is the same if Show() else Hide() shape as the existing
// ShowMoreIndicator body, generalized so SetLoadErrors doesn't repeat it
// twice (ShowMoreIndicator itself is untouched -- this is a new shared
// helper for the two new setters, not a refactor of existing code).
func setVisible(obj fyne.CanvasObject, visible bool) {
	if visible {
		obj.Show()
	} else {
		obj.Hide()
	}
}
```

Add `"fyne.io/fyne/v2/layout"` to `pagearea.go`'s imports (currently `"image"`, `"image/color"`, `"fyne.io/fyne/v2"`, `"fyne.io/fyne/v2/canvas"`, `"fyne.io/fyne/v2/container"`, `"fyne.io/fyne/v2/driver/desktop"`, `"fyne.io/fyne/v2/theme"`, `"fyne.io/fyne/v2/widget"`).

Add `leftError, rightError *pageLoadError` to the `pageArea` struct (after `moreIcon *widget.Icon`), construct them in `newPageArea`:

```go
type pageArea struct {
	widget.BaseWidget
	left, right     *canvas.Image
	seamLine        *canvas.Rectangle
	moreIcon        *widget.Icon
	leftError, rightError *pageLoadError
	bg              *canvas.Rectangle
	dismissOverlay  *canvas.Rectangle
	onZoneTapped    func(zone tapZone)
	onScrolled      func(deltaY float32)
	onMouseActivity func()
}

func newPageArea(left, right *canvas.Image, bgColor color.Color, onZoneTapped func(zone tapZone)) *pageArea {
	p := &pageArea{
		left:           left,
		right:          right,
		seamLine:       canvas.NewRectangle(pageSpreadSeamColor),
		moreIcon:       widget.NewIcon(theme.ContentRedoIcon()),
		leftError:      newPageLoadError(),
		rightError:     newPageLoadError(),
		bg:             canvas.NewRectangle(bgColor),
		dismissOverlay: canvas.NewRectangle(pageAreaDismissOverlayColor),
		onZoneTapped:   onZoneTapped,
	}
	p.seamLine.Hide()
	p.moreIcon.Hide()
	p.dismissOverlay.Hide()
	p.ExtendBaseWidget(p)
	return p
}

func (p *pageArea) CreateRenderer() fyne.WidgetRenderer {
	spread := container.New(pageSpreadLayout{}, p.left, p.right, p.seamLine, p.moreIcon, p.leftError, p.rightError)
	return widget.NewSimpleRenderer(container.NewStack(p.bg, spread, p.dismissOverlay))
}

// SetLoadErrors shows/hides each slot's inline "page can't load" card --
// called from View.showSpread whenever a resolved spread has a failed
// slot (see spread.go's spreadResolution.leftFailed/rightFailed).
func (p *pageArea) SetLoadErrors(left, right bool) {
	setVisible(p.leftError, left)
	setVisible(p.rightError, right)
}
```

Replace `pageSpreadLayout.Layout` (lines 125-154) to unpack and position the two new objects:

```go
func (pageSpreadLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	left, right, seam, moreIcon := objects[0].(*canvas.Image), objects[1].(*canvas.Image), objects[2].(*canvas.Rectangle), objects[3].(*widget.Icon)
	leftError, rightError := objects[4].(*pageLoadError), objects[5].(*pageLoadError)

	if moreIcon.Visible() {
		half := size.Width / 2
		leftSize := layoutFlushAgainstSeam(left, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), true)

		seam.Show()
		seam.Move(fyne.NewPos(half, 0))
		seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))

		// moreIcon mirrors left's own rendered width (leftSize, from
		// layoutFlushAgainstSeam's return value above), not the raw
		// half-box -- preserves the existing
		// TestPageArea_Layout_MoreIndicator_MatchesLeftsRenderedWidth
		// behavior exactly. leftError, by contrast, centers over the full
		// half box (see TestPageArea_Layout_MoreIndicator_LeftErrorCentersOverLeftHalf) --
		// the two use different boxes deliberately.
		centerIn(moreIcon, fyne.NewPos(half, 0), fyne.NewSize(leftSize.Width, size.Height), fyne.NewSize(moreIndicatorIconSize, moreIndicatorIconSize))
		if leftError.Visible() {
			centerIn(leftError, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), leftError.MinSize())
		}
		return
	}

	if !right.Visible() {
		seam.Hide()
		left.Move(fyne.NewPos(0, 0))
		left.Resize(size)
		if leftError.Visible() {
			centerIn(leftError, fyne.NewPos(0, 0), size, leftError.MinSize())
		}
		return
	}
	seamX := layoutBalancedSpread(left, right, size.Width, size.Height)

	seam.Show()
	seam.Move(fyne.NewPos(seamX, 0))
	seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))

	if leftError.Visible() {
		centerIn(leftError, left.Position(), left.Size(), leftError.MinSize())
	}
	if rightError.Visible() {
		centerIn(rightError, right.Position(), right.Size(), rightError.MinSize())
	}
}

// centerIn positions obj's own MinSize centered within the box described
// by boxPos/boxSize -- shared by moreIcon's placement (mirrored box:
// left's rendered width, at the seam) and both error cards' placement.
func centerIn(obj fyne.CanvasObject, boxPos fyne.Position, boxSize, objSize fyne.Size) {
	x := boxPos.X + (boxSize.Width-objSize.Width)/2
	y := boxPos.Y + (boxSize.Height-objSize.Height)/2
	obj.Move(fyne.NewPos(x, y))
	obj.Resize(objSize)
}
```

Run the existing `TestPageArea_Layout_MoreIndicator_MatchesLeftsRenderedWidth` test (unchanged) in Step 4 below as confirmation this refactor didn't alter `moreIcon`'s own placement -- it exercises exactly the `leftSize.Width` box computed above.

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/reader/... -run TestPageArea -v`
Expected: PASS -- all new tests, plus every pre-existing `pagearea_test.go` test (`TestPageArea_Layout_MoreIndicator_MatchesLeftsRenderedWidth` in particular, per the note above).

- [ ] **Step 5: Commit**

```bash
git add internal/reader/pagearea.go internal/reader/pagearea_test.go
git commit -m "$(cat <<'EOF'
reader/pagearea: add inline page-load-error card

Same visual treatment as continueIndicator (translucent card, forced-
white content), centered over each slot's own box -- including the
balanced two-page-spread branch, where a slot's box is aspect-derived
rather than a fixed half-width, read back from the real page image's
own post-layout Position()/Size().

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 5: `internal/reader` -- wire the failure flags through `view.go`/`view_autodetect.go`

**Files:**
- Modify: `internal/reader/view.go:22-34` (imports), `:219-262` (`Options`, initial `showSpread` call), `:297-312` (`New`/`newView` -- no code change, context only), `:501-522` (`showSpread`), `:992-1057` (`spreadResult`, `turnToSpreadPlain`, `syncCurrentPageForSpread`), `internal/reader/view_autodetect.go:1-56` (imports, `turnToSpreadAuto`), `:119-146` (`resolveFromAndShow`)
- Test: `internal/reader/view_test.go` (also fixes an existing direct `showSpread` call site, line 821 -- see Step 3)

Every `.showSpread(` call site in the package (confirmed via `grep -rn '\.showSpread(' internal/reader`): `view.go:410` and `:1041`, `view_autodetect.go:53` and `:143` (all four covered by the code changes below), plus one in the test file itself, `view_test.go:821` (`TestView_ShowSpread_ShowMoreCase_RightStaysHiddenWhenDetectBordersOn`) -- a direct 4-arg call that Step 3 below must also update, or the package won't compile once `showSpread` takes 6 parameters.

- [ ] **Step 1: Write the failing tests**

Extend `view_test.go`'s `fakeEngine.SetCurrentPage` so a load-failure error still advances `f.current` (matching the real Engine's new behavior from Task 1) -- add `"errors"` and `"longbox-reader/engine/comic"` to `view_test.go`'s imports (currently `"image"`, `"image/color"`, `"image/draw"`, `"math"`, `"testing"`, `"time"`, `"fyne.io/fyne/v2"`, `"fyne.io/fyne/v2/test"`, `"fyne.io/fyne/v2/widget"`, `"longbox-reader/internal/engineworker"`):

```go
func (f *fakeEngine) SetCurrentPage(i int) (image.Image, error) {
	if f.seekErr != nil {
		if errors.Is(f.seekErr, comic.ErrPageLoadFailed) {
			f.current = i // load failures still advance position -- see engine/comic.Session.SetCurrentPage
		}
		return nil, f.seekErr
	}
	f.current = i
	if i == len(f.pages)-1 {
		f.markReadCalled = true
	}
	return f.pages[f.current], nil
}
```

Add new tests:

```go
// TestView_TurnToSpreadPlain_LeftLoadFailure_ShowsErrorNotDialog covers
// the plain (non-auto-detect) single-page path: a load failure shows the
// inline card, not a popup, and navigation position still advances.
func TestView_TurnToSpreadPlain_LeftLoadFailure_ShowsErrorNotDialog(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3), seekErr: comic.ErrPageLoadFailed}
	v, pending := newTestView(win, nil, engine, testPage(), func() {})

	v.turnToSpreadPlain(1)
	drainOne(t, pending)

	if !v.pageArea.leftError.Visible() {
		t.Error("leftError not visible after a load-failure navigation")
	}
	if v.busy {
		t.Error("v.busy = true after the navigation completed, want false (must not get stuck)")
	}
	if engine.current != 1 {
		t.Errorf("engine.current = %d, want 1 (position still advances on a load failure)", engine.current)
	}
}

// TestView_TurnToSpreadPlain_NonLoadFailure_StillShowsDialog confirms a
// genuine non-load error (progress persistence, checkpoint push) keeps
// today's popup behavior -- this test only asserts the error reaches
// showSpread's caller unchanged (busy resets, position doesn't advance).
// It can't assert dialog.ShowError was actually called -- that's a real
// Fyne dialog with no test hook in this package -- so this only proves
// the popup path was NOT bypassed (no inline card shown), not that the
// dialog itself appeared.
func TestView_TurnToSpreadPlain_NonLoadFailure_StillShowsDialog(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	wantErr := errors.New("boom")
	engine := &fakeEngine{pages: testPages(3), seekErr: wantErr}
	v, pending := newTestView(win, nil, engine, testPage(), func() {})

	v.turnToSpreadPlain(1)
	drainOne(t, pending)

	if v.pageArea.leftError.Visible() {
		t.Error("leftError visible for a non-load-failure error, want it to stay hidden (popup path instead)")
	}
	if v.busy {
		t.Error("v.busy = true after the navigation completed, want false")
	}
	if engine.current != 0 {
		t.Errorf("engine.current = %d, want 0 (a non-load failure must not advance position)", engine.current)
	}
}

// TestView_ShowSpread_LoadErrors_DrivePageAreaCard confirms showSpread's
// new parameters reach pageArea.SetLoadErrors correctly, independent of
// navigation (isolating this from turnToSpreadPlain's own logic, mirroring
// the existing TestView_ShowSpread_* crop tests' style).
func TestView_ShowSpread_LoadErrors_DrivePageAreaCard(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, _ := newTestView(win, nil, engine, testPage(), func() {})

	v.showSpread(nil, testPage(), true, false, true, false)

	if !v.pageArea.leftError.Visible() || v.pageArea.rightError.Visible() {
		t.Errorf("leftError.Visible()=%v rightError.Visible()=%v, want true, false",
			v.pageArea.leftError.Visible(), v.pageArea.rightError.Visible())
	}
}

// TestView_New_FirstPageFailed_ShowsErrorImmediately covers the single-
// page-mode initial render: Options.FirstPageFailed must reach the card
// on construction, since enginestate.State.OpenComic can now hand back a
// nil FirstPage with a load failure already known (see Task 2).
func TestView_New_FirstPageFailed_ShowsErrorImmediately(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          nil,
		FirstPageFailed:    true,
		OnBack:             func() {},
		BackgroundBlack:    true,
		PageMode:           PageDisplaySingle,
		OnToggleFullScreen: testToggleFullScreen(win),
	}
	v := newView(win, nil, engine, opts, func(fn func()) { pending <- fn })

	if !v.pageArea.leftError.Visible() {
		t.Error("leftError not visible immediately after construction with FirstPageFailed=true")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./internal/reader/... -run "TestView_TurnToSpreadPlain_.*LoadFailure|TestView_ShowSpread_LoadErrors|TestView_New_FirstPageFailed" -v`
Expected: FAIL -- compile errors (`showSpread` arity, `Options.FirstPageFailed`, `comic` import) until Step 3 lands.

- [ ] **Step 3: Implement**

In `view.go`, add `"errors"` and `"longbox-reader/engine/comic"` to the import block (currently `"image"`, `"image/color"`, `"time"`, `"fyne.io/fyne/v2"`, `"fyne.io/fyne/v2/canvas"`, `"fyne.io/fyne/v2/container"`, `"fyne.io/fyne/v2/dialog"`, `"fyne.io/fyne/v2/layout"`, `"longbox-reader/internal/engineworker"`).

Add to `Options` (`view.go:219-262`, alongside the existing `FirstPage image.Image` field):

```go
	// FirstPage is the comic's current page, already fetched by the caller
	// via enginestate.State.OpenComic -- nil when FirstPageFailed is true.
	FirstPage image.Image
	// FirstPageFailed is true when the opening/resumed page itself failed
	// to decode (enginestate.State.OpenComic still succeeds in that case --
	// see its own doc comment). New's initial single-page-mode render
	// passes this through to showSpread instead of assuming success (two-
	// page modes instead route the initial render through turnToSpread,
	// which gets its own flags the normal way).
	FirstPageFailed bool
```

Change `New`'s initial single-page-mode call (`view.go:410`, inside the `if v.pageMode == PageDisplaySingle` branch) from `v.showSpread(opts.FirstPage, nil, false, false)` to:

```go
		v.showSpread(opts.FirstPage, nil, false, false, opts.FirstPageFailed, false)
```

Change `showSpread`'s signature and body (`view.go:501-522`):

```go
func (v *View) showSpread(left, right image.Image, hasRight, showMore, leftFailed, rightFailed bool) {
	if v.detectBorders && !leftFailed {
		left = cropToContent(left, v.borderSensitive)
	}
	v.pageImageLeft.Image = left
	if hasRight {
		if v.detectBorders && !rightFailed {
			right = cropToContent(right, v.borderSensitive)
		}
		v.pageImageRight.Image = right
		v.pageImageRight.Show()
	} else {
		v.pageImageRight.Image = nil
		v.pageImageRight.Hide()
	}
	v.pageArea.ShowMoreIndicator(showMore)
	v.pageArea.SetLoadErrors(leftFailed, rightFailed)
	v.pageArea.Refresh()
	v.progressBar.SetCurrentPage(v.state.CurrentPage())
	v.progressRing.SetProgress(float64(v.state.CurrentPage()+1) / float64(v.state.PageCount()))
	v.progressRing.SetPage(v.state.CurrentPage())
	v.syncContinueIndicator()
}
```

(The `!leftFailed`/`!rightFailed` guards on the border-crop calls are needed because `cropToContent` isn't nil-safe the way `isWidePage` is -- a failed slot's image is already `nil`, and cropping a `nil` image isn't a case that function needs to handle for any other caller. Confirm this against `borders.go`'s `cropToContent` doc comment before writing this line -- if it already tolerates `nil`, the guard is still harmless but may be redundant.)

Change `spreadResult` and `turnToSpreadPlain` (`view.go:997-1044`):

```go
type spreadResult struct {
	left, right             image.Image
	hasRight                bool
	leftFailed, rightFailed bool
}

func (v *View) turnToSpreadPlain(target int) {
	if v.busy {
		return
	}
	total := v.state.PageCount()
	if target < 0 || target >= total {
		return
	}
	left, right, hasRight := spreadFor(v.pageMode, total, target)

	v.busy = true
	v.worker.Submit(func() (any, error) {
		leftImg, err := v.state.SetCurrentPage(left)
		leftFailed := false
		if err != nil {
			if !errors.Is(err, comic.ErrPageLoadFailed) {
				return nil, err
			}
			leftFailed = true
		}
		var rightImg image.Image
		rightFailed := false
		if hasRight {
			rightImg, err = v.state.PeekPage(right)
			if err != nil {
				if !errors.Is(err, comic.ErrPageLoadFailed) {
					return nil, err
				}
				rightFailed = true
			}
		}
		if err := v.syncCurrentPageForSpread(target, left, right, hasRight, total); err != nil {
			return nil, err
		}
		return spreadResult{left: leftImg, right: rightImg, hasRight: hasRight, leftFailed: leftFailed, rightFailed: rightFailed}, nil
	}, func(result any, err error) {
		v.dispatch(func() {
			v.busy = false
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			res := result.(spreadResult)
			v.showSpread(res.left, res.right, res.hasRight, false, res.leftFailed, res.rightFailed)
		})
	})
}
```

Change `syncCurrentPageForSpread` (`view.go:1050-1057`):

```go
func (v *View) syncCurrentPageForSpread(target, left, right int, hasRight bool, total int) error {
	desired := desiredCurrentPage(target, left, right, hasRight, total)
	if desired == left {
		return nil
	}
	_, err := v.state.SetCurrentPage(desired)
	if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
		return err
	}
	return nil
}
```

`view_autodetect.go` needs no import changes -- it currently imports only `"fyne.io/fyne/v2/dialog"`, and the one edit below (appending two already-computed `spreadResolution` fields to two existing calls) references neither `errors` nor `comic`. Update `turnToSpreadAuto`'s callback (`:43-55`) and `resolveFromAndShow`'s callback (`:131-145`) -- both currently call `v.showSpread(res.left/leftImg, res.right/rightImg, res.hasRight, res.showMore)` (some use `res.leftImg`/`res.rightImg`, check the exact field names at the call site) with 4 args; add the two new trailing args:

```go
			v.showSpread(res.leftImg, res.rightImg, res.hasRight, res.showMore, res.leftFailed, res.rightFailed)
```

(No other logic in `view_autodetect.go` changes -- `resolveArbitrary`/`resolveFrom` from Task 3 already only return a non-nil `err` for the non-load-failure case now, so these two functions' existing `if err != nil { dialog.ShowError(...); return }` blocks are correct unchanged.)

Finally, fix the test-only direct call site at `view_test.go:821` (inside `TestView_ShowSpread_ShowMoreCase_RightStaysHiddenWhenDetectBordersOn`) -- change `v.showSpread(testBorderedPage(), testBorderedPage(), false, true)` to:

```go
	v.showSpread(testBorderedPage(), testBorderedPage(), false, true, false, false)
```

(This test asserts on border-cropping/`pageImageRight` behavior, unrelated to load failures -- `false, false` keeps it exercising exactly what it did before.)

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/reader/... -v`
Expected: PASS -- the full `internal/reader` package test suite, including every pre-existing `view.go`/`view_autodetect.go`/`spread.go`/`pagearea.go` test from Tasks 3-4 and before.

- [ ] **Step 5: Commit**

```bash
git add internal/reader/view.go internal/reader/view_autodetect.go internal/reader/view_test.go
git commit -m "$(cat <<'EOF'
reader/view: wire load-failure flags into showSpread

turnToSpreadPlain/turnToSpreadAuto/resolveFromAndShow now tolerate
comic.ErrPageLoadFailed instead of popping a dialog -- the failed
slot's index still advances the session position (syncCurrentPageForSpread
tolerates the same sentinel on its own corrective SetCurrentPage call),
and showSpread drives pageArea's new inline card. Options.FirstPageFailed
covers the initial single-page-mode render, where opts.FirstPage may
already be nil per Task 2's OpenComic change.

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 6: `cmd/longbox-reader/main.go` -- `openComicInReader`, and manual verification

**Files:**
- Modify: `cmd/longbox-reader/main.go:1-23` (imports), `:466-520` (`openComicInReader`)

`cmd/longbox-reader` has no existing test file (confirmed: no `*_test.go` under this directory), and `application.state` is a concrete `*enginestate.State` rather than an interface -- there's no established pattern in this package for unit-testing `openComicInReader` in isolation, and introducing one (a fake `Engine`-shaped interface just for this one method) would be new test infrastructure well beyond this task's scope. This task's correctness is already covered end-to-end by Tasks 1-2's `enginestate` tests (which exercise the exact `OpenComic` behavior this wiring depends on) and Task 5's `view.go` tests (which exercise `Options.FirstPageFailed`'s effect); this task itself is a mechanical propagation of already-tested behavior. Per CLAUDE.md's guidance on GUI changes, verify this step manually (Step 3 below) rather than claiming automated coverage that doesn't exist.

- [ ] **Step 1: Implement**

Add `"errors"` and `"longbox-reader/engine/comic"` to `main.go`'s import block (currently `"fmt"`, `"image"`, `"os"`, `"path/filepath"`, `"runtime/debug"`, `"strings"`, `"fyne.io/fyne/v2"`, `"fyne.io/fyne/v2/app"`, `"fyne.io/fyne/v2/dialog"`, `"longbox-reader/engine/yacreader"`, `"longbox-reader/internal/config"`, `"longbox-reader/internal/enginestate"`, `"longbox-reader/internal/engineworker"`, `"longbox-reader/internal/firstrun"`, `"longbox-reader/internal/library"`, `"longbox-reader/internal/reader"`, `"longbox-reader/internal/settings"`).

Replace `openComicInReader`'s worker submission and callback (`main.go:466-488`, through the `Read: c.Read,` line inside the `reader.Options{...}` literal -- everything after that line in the literal, and the rest of the function, stays as-is):

```go
	a.worker.Submit(func() (any, error) {
		img, err := a.state.OpenComic(c)
		if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
			return nil, err
		}
		if landOnLastPageIfRead && c.Read && a.state.CurrentPage() != a.state.PageCount()-1 {
			img, err = a.state.SetCurrentPage(a.state.PageCount() - 1)
			if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
				return nil, err
			}
		}
		return img, err
	}, func(result any, err error) {
		fyne.Do(func() {
			loading.Stop()
			if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
				a.backToLibrary()
				dialog.ShowError(err, a.win)
				return
			}
			firstPage, _ := result.(image.Image)
			a.currentComic = c
			view := reader.New(a.win, a.worker, a.state, reader.Options{
				Title:                        title,
				CoverPath:                    coverPath,
				FirstPage:                    firstPage,
				FirstPageFailed:              errors.Is(err, comic.ErrPageLoadFailed),
				Read:                         c.Read,
```

(Keep every other field in the `reader.Options{...}` literal exactly as it already is -- only `FirstPage`/`FirstPageFailed` change; the rest of the function body after this point is untouched.)

- [ ] **Step 2: Build and vet**

Run: `.\verify.ps1`
Expected: `go build ./...`, `go vet ./...`, `gofmt -l .` (no output), and `go test ./...` all pass -- this exercises every package touched by Tasks 1-6 together for the first time as a whole build.

- [ ] **Step 3: Manual GUI verification**

Build a small, fully self-contained synthetic library under the repo's `/scratch` directory (per CLAUDE.md's guidance to use `/scratch` for temporary artifacts) so this doesn't depend on or disturb any real YACReaderLibrary the developer running this plan may have configured:

1. Write a short throwaway Go program (or adapt `internal/enginestate/state_test.go`'s `newTestLibrary`-style raw-SQL approach) that creates `scratch\testlib\.yacreaderlibrary\library.ydb` with one folder and one comic whose `.cbz` file has a single undecodable page (same `zip.NewWriter` + non-image-bytes trick used throughout this plan's tests), placed at `scratch\testlib\Bad\Bad 01.cbz`.
2. Back up the real config first: `Copy-Item (Join-Path (Split-Path (& { (Get-Content -Raw) }) ...) ...` -- more simply, locate the actual path via `go run` of a one-liner calling `internal/config.Path()`, or just check `$env:APPDATA\longbox-reader\config.json` on Windows (matches `os.UserConfigDir()`); copy it aside if present (`Copy-Item $configPath "$configPath.bak" -ErrorAction SilentlyContinue`).
3. Write a temporary `config.json` at that path pointing `Libraries[0].Dir` at `scratch\testlib\.yacreaderlibrary` (see `internal/config.Config`'s shape).
4. `.\build-gui.ps1` then `.\run-gui.ps1` (no `-Release`, so console output is visible).
5. `.\send-keys.ps1` to navigate into the "Bad" folder and open "Bad 01" (arrow keys + Enter, per `send-keys.ps1`'s SendKeys syntax).
6. `.\screenshot.ps1 -Path scratch\pageload-error.png`, then read it back (the `Read` tool can view PNGs) to confirm the inline card renders: error icon, "Page can not be loaded" label, no popup dialog, and the rest of the Reader chrome (progress bar, title) unaffected.
7. Press Right/Left via `send-keys.ps1` to confirm navigation still works past the broken page (no popup, no stuck state) -- screenshot again if the book has further real pages to confirm those still render normally.
8. Close the app, then restore the real config: delete the temporary one and restore from the `.bak` copy made in step 2 (or delete entirely if none existed before).

If no real `config.json` existed before step 2 (fresh machine / never configured), skip the backup/restore and just delete the temporary one afterward, leaving the app unconfigured again (its normal first-run state).

- [ ] **Step 4: Full verification with race detector**

CLAUDE.md flags this codebase's history of concurrency bugs in `engine/cache`/`engine/progress`/anything opening a `*sql.DB` -- Task 1 changes `SetCurrentPage`'s interaction with `s.progress` (a `*sql.DB`-backed store), so run the race-enabled suite as this plan's final check:

Run: `.\verify.ps1 -Race`
Expected: PASS, no data races reported.

- [ ] **Step 5: Commit**

```bash
git add cmd/longbox-reader/main.go
git commit -m "$(cat <<'EOF'
main: openComicInReader tolerates a broken opening/resumed page

Threads FirstPageFailed through to reader.Options instead of treating
enginestate.State.OpenComic's ErrPageLoadFailed the same as any other
open failure -- both the initial open and the landOnLastPageIfRead
corrective jump now reach the Reader (with the inline card) instead of
bouncing back to the Library with a popup.

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Summary of what changed, by file

| File | Change |
|---|---|
| `engine/comic/session.go` | `ErrPageLoadFailed` sentinel; `pageImage` wraps decode errors; `SetCurrentPage` advances position regardless of decode success |
| `engine/comic/session_test.go` | New tests for the above |
| `internal/enginestate/state.go` | `OpenComic` commits the session and returns `(nil, ErrPageLoadFailed)` instead of hard-failing on a broken opening page |
| `internal/enginestate/state_test.go` | Rewrite of `TestOpenComic_FailedPageDecode_*` |
| `internal/reader/spread.go` | `spreadResolution.leftFailed/rightFailed`; `resolveArbitrary`/`resolveFrom` continue past a load failure instead of aborting |
| `internal/reader/spread_test.go` | New failure-path tests, extended `fetchTracker` |
| `internal/reader/pagearea.go` | New `pageLoadError` widget, `pageArea.leftError/rightError` + `SetLoadErrors`, updated `pageSpreadLayout.Layout` |
| `internal/reader/pagearea_test.go` | New tests covering all three layout branches |
| `internal/reader/view.go` | `Options.FirstPageFailed`; `showSpread` signature; `spreadResult`; `turnToSpreadPlain`; `syncCurrentPageForSpread` |
| `internal/reader/view_autodetect.go` | `turnToSpreadAuto`/`resolveFromAndShow` call site updates |
| `internal/reader/view_test.go` | New tests, extended `fakeEngine.SetCurrentPage` |
| `cmd/longbox-reader/main.go` | `openComicInReader` tolerates `ErrPageLoadFailed` at both its call sites |
