# Inline Page-Load-Error Indicator — Design

## Goal

A page that fails to decode (corrupt image data, an unsupported format such as an animated GIF, a
truncated archive entry) currently surfaces as a `dialog.ShowError` popup (`internal/reader/view.go:1037`,
`view_autodetect.go:47,135`) and the page area is left showing whatever was on screen before the failed
navigation — the popup has to be dismissed, and the failed page never actually renders anything in its
place.

This replaces that popup, for page-load failures specifically, with an inline indicator drawn directly in
the page area — an error icon plus a "Page can not be loaded" label, occupying that page's own slot —
following the same "shown within the book, not as a dialog" precedent as `pageArea`'s existing "more
content on the next page" icon (`moreIcon`/`ShowMoreIndicator`, `pagearea.go`). Reading can continue: Next/
Prev step past the broken page like any other, and a two-page spread where only one side is broken still
shows the good side normally.

Non-load errors from the same calls (progress-store persistence, the auto-mark-read checkpoint push) are
unrelated to this page's content and keep today's popup behavior unchanged.

## engine/comic (session.go)

A new sentinel:

```go
// ErrPageLoadFailed wraps a page decode/archive-read failure. Callers use
// errors.Is against it to tell "this page's pixels couldn't be produced"
// apart from SetCurrentPage/PeekPage's other failure modes (progress
// persistence, checkpoint push), which a UI needs to handle differently.
var ErrPageLoadFailed = errors.New("page failed to load")
```

`pageImage` wraps its decode error with it:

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

`SetCurrentPage` currently returns immediately (`data, err := s.pageImage(i); if err != nil { return nil,
err }`) before touching `s.progress`/`s.current` at all — a decode failure today leaves the session's
position exactly where it was. That changes: position tracking now proceeds regardless of whether the page
decoded, so Next/Prev can step past a broken page instead of recomputing the same target forever. Only a
genuine persist/checkpoint failure (a `progress.db` I/O problem, unrelated to this page's pixels) still
aborts early, exactly as today:

```go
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

A page that fails to decode still gets marked read on reaching the true last page (the position was
reached; whether the pixels rendered is orthogonal) — same reasoning as border-detection being a pure
display-time concern, applied to a different failure mode.

The doc comment's existing invariant ("s.current never advances ahead of what's durably persisted... only
updated after the page has decoded successfully AND the current-page write has been committed") is updated
to drop the decode-success clause, keeping only the durable-write half.

`PeekPage` needs no structural change — it has no side effects beyond `pageImage`, so its only realistic
error was already going to be `ErrPageLoadFailed`.

`CurrentPageImage` (`return s.pageImage(s.current)`) also needs no structural change for the same reason —
every error it can return is already `ErrPageLoadFailed`-wrapped. It's called by `enginestate.State.OpenComic`
(see below), which is where the opening/resumed page's failure mode actually needs new handling.

Nothing here touches `engine/cache`: the `Prefetcher` already swallows a background decode error and lets
it "surface again on-demand at read time" (`prefetch.go:80`) — a failed decode is still never cached as
failed, so revisiting the page retries the decode. That's existing, unchanged behavior; not in scope here.

## internal/enginestate/state.go (OpenComic)

The single most likely trigger for this whole feature — a broken page sitting at exactly the position a
comic opens or resumes to — currently never reaches any of the above. `OpenComic` (`state.go:182-212`)
calls `sess.CurrentPageImage()` right after `comic.Open` succeeds and treats *any* error from it as fatal:
it closes the freshly-opened session and returns the error, without ever committing `sess` to `s.session`.
The comic never actually opens; the caller (`cmd/longbox-reader/main.go`, below) shows this via the exact
popup this design is replacing. Since `CurrentPageImage`'s only possible error is now always
`ErrPageLoadFailed` (see above), that guard needs to distinguish "the archive itself is fine, just this one
page's pixels aren't" from a genuinely fatal open:

```go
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

`img` is `nil` and `err` is the wrapped sentinel when the opening page fails to decode; the session is still
committed either way, so the Reader still opens (with an inline error on that page) and `CloseComic` works
normally afterward. This preserves the exact invariant the surrounding comment already documents — "only
commit `sess` to `s.session` once ... comic.Open succeeding only means the archive opened and listed at
least one page, not that page 0 is valid image data" — the failure mode that comment warns about (a
never-closed session permanently tripping the "already open" guard) is specifically avoided by *always*
committing `sess` once `comic.Open` itself succeeds, decode outcome aside. The doc comment is updated to
describe this rather than the old "only commit once decoded" framing.

`state.go` gains a new import of `"errors"` (not currently imported there) for the `errors.Is` call.

## spread.go

`spreadResolution` gains two fields:

```go
type spreadResolution struct {
	left, right                   int
	leftImg, rightImg             image.Image
	hasRight, showMore            bool
	leftFailed, rightFailed       bool
}
```

`resolveArbitrary`/`resolveFrom` currently abort the whole resolution on any error from `fetchLeft`/
`peekRight` (`return spreadResolution{}, err`). Both now check `errors.Is(err, comic.ErrPageLoadFailed)`
first: on a load failure, record the corresponding `*Failed = true`, treat the image as `nil`, and continue
resolving exactly as if a `nil` image had been returned — which every call site already handles safely,
since `isWidePage(nil)` is `false` by design ("a page that hasn't decoded yet is never treated as wide").
A load-failed page therefore never triggers `showMore`; it just takes its normal slot in the spread with no
image. Any other error still aborts the resolution and propagates up unchanged (today's popup path).

This adds a new import of `longbox-reader/engine/comic`, purely for the sentinel — `internal/reader`
otherwise has no dependency on that package (it depends on `internal/enginestate`'s `Engine` interface
subset instead); `internal/enginestate/state.go` already imports it for the same reason. `spread.go`
currently imports only `"image"`, so it also needs a new `"errors"` import for the `errors.Is` calls above.

`resolveArbitrary`'s `target != left` branch (lines 108-124) is the one place this mapping isn't a fixed
1:1 "which callback failed" — `targetImg` (from `fetchLeft(target)`) lands in either `leftImg` or `rightImg`
of the final result depending on `peekRight(left)`'s own wide-check outcome, a different call. Worked out
explicitly:

```go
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
```

Note the second `isWidePage(targetImg)` return (target treated as a lone wide page after `left`'s peek also
turned out not wide) still reports `leftFailed: targetFailed` — `target` is what's actually being displayed
as the resolution's `left` in that case, so `targetFailed` describes it correctly there too, same as the
first return.

## view.go / view_autodetect.go

`spreadResult` (the plain-path worker-to-callback carrier) gains matching fields:

```go
type spreadResult struct {
	left, right            image.Image
	hasRight                bool
	leftFailed, rightFailed bool
}
```

`turnToSpreadPlain` applies the same `errors.Is` split to its own two direct calls (`SetCurrentPage(left)`,
`PeekPage(right)`), instead of returning the error immediately:

```go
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
```

`syncCurrentPageForSpread`'s own corrective `SetCurrentPage(desired)` call (needed when the display's
"current" page differs from `left`, e.g. the right member of a spread that lands on the true last page)
tolerates the same sentinel — position tracking already advanced inside that call regardless of decode
success, so a load failure there isn't a reason to abort the navigation:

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

`view.go` currently imports neither `"errors"` nor `"longbox-reader/engine/comic"`; both are new imports
needed for the `errors.Is` calls shown above.

`turnToSpreadAuto`/`resolveFromAndShow` (`view_autodetect.go`) already get the failed-slot flags for free
once `spreadResolution` carries them (`res.leftFailed`/`res.rightFailed`) — their own `dialog.ShowError`
call sites are unaffected, since `resolveArbitrary`/`resolveFrom` only return an error at all for the
non-load-failure case now.

`showSpread` takes the two flags and drives the new `pageArea` setter instead of leaving stale content on
screen:

```go
func (v *View) showSpread(left, right image.Image, hasRight, showMore, leftFailed, rightFailed bool) {
	...
	v.pageArea.SetLoadErrors(leftFailed, rightFailed)
	...
}
```

`turnToSpreadPlain`, `turnToSpreadAuto`, and `resolveFromAndShow` pass their now-available flags straight
through. The fourth call site — `New`'s own initial single-page-mode render (`v.showSpread(opts.FirstPage,
nil, false, false)`, since two-page modes instead route the initial render through `v.turnToSpread`, which
gets its flags the normal way) — needs a new `Options` field, because `opts.FirstPage` is no longer
guaranteed to have decoded successfully (see the `OpenComic` section above):

```go
// FirstPage is the comic's current page, already fetched by the caller
// via enginestate.State.OpenComic — nil when FirstPageFailed is true.
FirstPage image.Image
// FirstPageFailed is true when the opening/resumed page itself failed to
// decode (enginestate.State.OpenComic still succeeds in that case — see
// its own doc comment) -- New's initial single-page-mode render passes
// this through to showSpread instead of assuming success.
FirstPageFailed bool
```

`New`'s initial call becomes `v.showSpread(opts.FirstPage, nil, false, false, opts.FirstPageFailed, false)`.

## cmd/longbox-reader/main.go (openComicInReader)

Two spots here need the same `errors.Is(err, comic.ErrPageLoadFailed)` treatment, both currently folded
into `openComicInReader`'s single `if err != nil { a.backToLibrary(); dialog.ShowError(err, a.win); return
}` (lines 478-481) — today, either one discards a comic that (per the `OpenComic` section above) may
already be fully open and sitting in `a.state`, forcing it closed via `backToLibrary` for a failure this
design otherwise treats as recoverable:

1. `a.state.OpenComic(c)`'s own result, per the section above.
2. The `landOnLastPageIfRead` branch's corrective jump, `a.state.SetCurrentPage(a.state.PageCount() - 1)`
   (line 472) — structurally the same "jump to a specific page after opening" case
   `syncCurrentPageForSpread` already tolerates elsewhere in this design, so it needs the same tolerance
   here for the same reason.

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
			...
			FirstPage:       firstPage,
			FirstPageFailed: errors.Is(err, comic.ErrPageLoadFailed),
			...
		})
		...
	})
})
```

The callback's `result.(image.Image)` becomes a comma-ok assertion (`firstPage, _ := result.(image.Image)`)
rather than the current single-value form: when `img` is a nil `image.Image` returned alongside
`ErrPageLoadFailed`, converting it into the worker closure's declared `(any, error)` return type yields a
true nil `any` (interface-to-interface conversion of a nil value carries no dynamic type), and a single-value
type assertion on a nil `any` panics rather than failing gracefully. This is a real, previously-unreachable
edge case — today every success path returns a genuinely decoded image, never `nil`.

`main.go` gains new imports of `"errors"` and `"longbox-reader/engine/comic"` (neither currently imported
there).

## pagearea.go

A new small widget, built the same way `continueIndicator` is (translucent rounded card, `ThemeOverride`
forcing white content so it reads against either page background color — `pageArea`'s letterbox color is
user-configurable black/white via Reading Settings, and this card needs to look the same regardless):

```go
const (
	pageLoadErrorIconSize     float32 = 48
	pageLoadErrorPadding      float32 = 16
	pageLoadErrorGap          float32 = 10
	pageLoadErrorCornerRadius float32 = 8
)

var pageLoadErrorLabel = "Page can not be loaded"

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
```

`pageArea` gains two instances (`leftError, rightError *pageLoadError`), constructed in `newPageArea`
alongside its other fields (`leftError: newPageLoadError(), rightError: newPageLoadError()`) and appended to
`CreateRenderer`'s layout container (`container.New(pageSpreadLayout{}, p.left, p.right, p.seamLine,
p.moreIcon, p.leftError, p.rightError)`, with `pageSpreadLayout.Layout`'s object-list unpacking updated to
match), plus a setter:

```go
func (p *pageArea) SetLoadErrors(left, right bool) {
	setVisible(p.leftError, left)
	setVisible(p.rightError, right)
}

// setVisible is a small new helper (no equivalent exists yet in this
// package) -- ShowMoreIndicator's existing if Show() else Hide() body,
// generalized so SetLoadErrors doesn't repeat it twice.
func setVisible(obj fyne.CanvasObject, visible bool) {
	if visible {
		obj.Show()
	} else {
		obj.Hide()
	}
}
```

`pageSpreadLayout.Layout` grows two more objects in its list and centers each error card over its own
slot's box. Its three existing branches each define a slot's box differently, so each needs its own
placement:

- **`moreIcon.Visible()` branch:** left's box is the same `[0, half] x [0, size.Height]` rectangle
  `layoutFlushAgainstSeam` already fits `left` into — `leftError`, if visible, centers over that whole box
  (not the tighter contain-fit size `layoutFlushAgainstSeam` returns for the image itself). `rightError`
  never applies here: reaching this branch already required `isWidePage` to have successfully evaluated a
  *decoded* image (either `left` itself, or `right` during the wide-check peek) — `isWidePage(nil)` is
  `false`, so a failed decode can never be *why* this branch was taken for the slot that triggered it.
  `leftFailed` can still be `true` here, though: `left` can fail to decode and the spread can *still* end up
  in this branch, if `right` then turns out wide on its own (see `spread.go`'s `resolveArbitrary`/
  `resolveFrom` — a failed `left` doesn't stop the rest of the resolution). So `leftError` and `moreIcon`
  are two different slots that can legitimately both be visible at once; the layout code just needs to
  position each independently, no mutual-exclusion logic needed.
- **`!right.Visible()` branch (single-page mode, or a two-page mode's dangling last page):** `leftError`
  centers over the full `size` — there is no right slot in this branch at all, so `rightError` never
  applies.
- **Balanced two-page branch (`layoutBalancedSpread`, both `left` and `right` genuinely visible side by
  side):** this is the case the Goal section's headline scenario actually renders through, and it's the one
  branch where a slot's box *isn't* a fixed half-width — `layoutBalancedSpread` gives each page its own
  natural aspect-derived width (falling back to `totalWidth/2` only for a `nil` image, via
  `naturalWidthAtHeight`), scales both down together and offsets by `outerPadding` when they don't jointly
  fit. Rather than re-deriving that math, read each slot's box back from `left`/`right`'s own
  `Position()`/`Size()` *after* calling `layoutBalancedSpread` — it already moves and resizes both as a side
  effect, correctly reflecting each slot's actual box whether that slot's image is real or `nil` (failed).
  `leftError`/`rightError` each center over their corresponding image's just-computed box.

`View`'s own `showSpread` already sets the failed slot's `canvas.Image.Image` to `nil` before calling
`pageArea.Refresh()` (matching the existing `v.pageImageRight.Image = nil` pattern for a hidden right slot),
so the card renders over a blank letterbox-colored area, not stale art.

## Non-goals

- No retry button/affordance — navigating away and back re-attempts the decode automatically (failures
  aren't cached; see the `engine/cache` note above), so a transient failure self-heals on its own without
  new UI.
- No change to *why* a page failed to decode — this is purely a display-layer change for however
  `decodeArchivePage` already fails (unsupported format, corrupt data, etc.), not a fix for any particular
  format's decodability (e.g. this does not make GIF pages themselves loadable).
- No logging of the underlying decode error — `internal/reader` has no existing logging precedent to hook
  into, and the popup being replaced didn't log either (it just displayed the raw error text once, which
  this indicator's fixed label intentionally does not reproduce).
- `engine/cache`'s negative-caching behavior (or lack thereof) is unchanged.

## Testing

- `engine/comic`: `SetCurrentPage` on an undecodable page — asserts `errors.Is(err, ErrPageLoadFailed)`,
  `s.current` advances to the target page, the position is persisted to the progress store, and reaching
  the last page still auto-marks read even though the image is unavailable. A comparable case landing on a
  page that then transitions read→unread.
- `spread.go`: table-driven cases for `resolveArbitrary`/`resolveFrom` where `fetchLeft` fails,
  `peekRight` fails, and both fail — asserting `leftFailed`/`rightFailed` land correctly and the resolution
  still completes (no early abort) with `showMore` never set from a failed slot. `resolveArbitrary`'s
  `target != left` branch needs its own explicit cases too (both a `fetchLeft(target)` failure and a
  `peekRight(left)` failure) — unlike every other branch, which image field a failure maps to
  (`leftImg`/`rightImg`) there depends on `peekRight(left)`'s wide-check result, not fixed 1:1 on which
  callback failed, so it's the one spot the general "thread a bool alongside each image variable" approach
  is least obvious from the code shape alone.
- `pagearea.go`: `SetLoadErrors` show/hide behavior, and a layout-position assertion that each card centers
  over its own slot's box in both single- and two-page layouts.
- `view.go`/`view_autodetect.go`: a failing `SetCurrentPage`/`PeekPage` (via a fake `Engine` returning
  `comic.ErrPageLoadFailed`) results in `showSpread` being called with the right failed flags and no
  `dialog.ShowError`, while a non-sentinel error still triggers the popup exactly as today.
- `enginestate`: `OpenComic` against a comic whose first/resumed page is undecodable — asserts the returned
  image is `nil` and the returned error satisfies `errors.Is(err, comic.ErrPageLoadFailed)`; the session is
  still committed, so a *second* `OpenComic` call for a different comic, made without closing the first,
  must now report "already open" (not succeed); `CloseComic` then works normally and a subsequent
  `OpenComic` for the other comic succeeds.
  This rewrites `TestOpenComic_FailedPageDecode_DoesNotLeaveSessionStuck`
  (`state_test.go:~640-726`) rather than a small in-place edit: its line 715-717 assertion (`err == nil`
  after the bad open) still passes unchanged under the new behavior — the returned error is still non-nil,
  just now `ErrPageLoadFailed`-wrapped instead of some other error — but its second half, lines 719-725,
  opens a *different* comic right after the bad one with no intervening `CloseComic()` and asserts that
  succeeds (`"the failed open must not leave the session stuck"`). That assertion is now wrong: the session
  *is* committed after a load-failed open (that's the point — see the `OpenComic` section above), so that
  second call must now fail with the "already open" error instead. The test's name and premise invert: it
  goes from proving a failed decode does not commit a session to proving that it does, and that the normal
  `CloseComic` → open-the-next-one sequence is what actually recovers, not skipping `CloseComic` entirely.
- `cmd/longbox-reader`: `openComicInReader` with a broken opening page reaches the Reader view (no
  `backToLibrary`/popup) with `FirstPageFailed: true`; with `landOnLastPageIfRead` additionally set and the
  last page itself broken, same outcome via the second call site. A genuinely fatal `OpenComic` error (bad
  archive) still triggers `backToLibrary` + popup, unchanged.
