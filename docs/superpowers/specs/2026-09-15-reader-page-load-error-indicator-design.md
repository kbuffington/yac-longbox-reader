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

Nothing here touches `engine/cache`: the `Prefetcher` already swallows a background decode error and lets
it "surface again on-demand at read time" (`prefetch.go:80`) — a failed decode is still never cached as
failed, so revisiting the page retries the decode. That's existing, unchanged behavior; not in scope here.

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
subset instead); `internal/enginestate/state.go` already imports it for the same reason.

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

All four call sites (`turnToSpreadPlain`, `turnToSpreadAuto`, `resolveFromAndShow`, and the initial
single-page-mode call in `New`) pass their now-available flags through (the initial call passes
`false, false` — `opts.FirstPage` was already fetched successfully by `enginestate.State.OpenComic` before
a `View` is even constructed, per that call's existing comment).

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

`pageArea` gains two instances (`leftError, rightError *pageLoadError`) and a setter:

```go
func (p *pageArea) SetLoadErrors(left, right bool) {
	setVisible(p.leftError, left)
	setVisible(p.rightError, right)
}
```

`pageSpreadLayout.Layout` grows two more objects in its list and centers each error card over its own
slot's box — the same box math the existing `moreIcon` branch already computes (`half := size.Width / 2`
for the right slot; the full area when `right` isn't visible, i.e. single-page mode or a two-page mode's
dangling last page). `leftError` and `moreIcon` never apply to the same slot (`moreIcon` only ever marks
the *right* neighbor being deferred), and `rightError`/`moreIcon` are mutually exclusive in practice —
`showMore` only fires when `isWidePage` successfully evaluated a decoded image, which requires the decode to
have already succeeded — so there's no case where both need to render in the same slot simultaneously, but
the layout code doesn't need to special-case that; centering an error card and centering `moreIcon` use the
same box, just gated on different visibility flags.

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
  still completes (no early abort) with `showMore` never set from a failed slot.
- `pagearea.go`: `SetLoadErrors` show/hide behavior, and a layout-position assertion that each card centers
  over its own slot's box in both single- and two-page layouts.
- `view.go`/`view_autodetect.go`: a failing `SetCurrentPage`/`PeekPage` (via a fake `Engine` returning
  `comic.ErrPageLoadFailed`) results in `showSpread` being called with the right failed flags and no
  `dialog.ShowError`, while a non-sentinel error still triggers the popup exactly as today.
