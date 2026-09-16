# Prefetch Display-Size Cap — Design

## Goal

`engine/comic`'s decoded-page cache currently stores every page at full native resolution
(`image.Decode`'s output as-is, unchanged) — a representative ~6-megapixel scanned page decodes to
~24-54MB depending on color model. Fyne only ever renders that pixel data downscaled to fit the window
(`internal/reader`'s `canvas.Image.ScaleMode = ImageScaleFastest`, a GPU-side resize — see
`newReaderPageImage`'s doc comment), so most of that resolution is never visible on screen. This design
caps decode resolution for pages fetched by `engine/cache.Prefetcher` (pages ahead of where the user
actually is) to the reader window's current size, reducing memory held by pages that may never even be
reached, while leaving the current/on-demand decode path untouched.

## Behavior

- Only `engine/cache.Prefetcher`'s own decode path is affected. `Session.pageImage`'s on-demand,
  synchronous decode-on-cache-miss path (used for `CurrentPageImage`/`SetCurrentPage`/`PeekPage` cache
  misses — e.g. a random seek via the progress bar, landing on a page prefetch hasn't reached yet) is
  completely unchanged: always full native resolution, exactly as today.
- A page whose prefetch-sourced decode was capped, and which later becomes the actual current page
  (the common case when reading forward), is displayed as-is — no re-decode at full resolution when it
  becomes current. It was already capped to what the window can show, so there's no visible difference;
  see Non-goals.
- **This changes a documented invariant.** `decodeArchivePage`'s doc comment (`engine/comic/session.go`)
  currently states prefetch and on-demand decode "both end up with identically-decoded pixels." After
  this change that's no longer strictly true: the same page can be a downscaled prefetch-sourced cache
  hit in one case and a full-resolution on-demand decode in another, depending on how it was reached.
  That comment needs updating as part of this work, not left stale.
- The cap tracks the reader window's own content size (not the display/monitor's native resolution) —
  confirmed during design: simpler, and it's what's actually being rendered into, regardless of whether
  the window is maximized, on a high-DPI display, etc.
- The cap constrains *both* width and height (contain-fit math, not a height-only cap) — a wide/
  landscape scan, or an already-merged two-page-spread image, can be width-bound rather than
  height-bound when fit into the window, especially in two-page mode where each page only gets roughly
  half the window's width. Deliberately **not** width-halved for two-page mode specifically (see
  Non-goals) — the cap always uses the full window width regardless of the current page-display mode,
  so toggling between single- and two-page mode never needs to invalidate the cache on its own.
- Whenever the window's content size actually changes, the entire page cache is cleared and prefetch is
  re-triggered from the current page, so nearby pages get re-decoded at the new cap promptly rather than
  waiting for the next navigation to trigger it indirectly. Debounced (see Rendering below) so a window
  drag-resize doesn't thrash the cache on every intermediate frame.
- Never upscales: a page whose native resolution already fits within the cap is left alone, decoded and
  cached exactly as today.

## engine/cache changes

`LRU` (`engine/cache/lru.go`) gains a `Clear()` method — removes every entry and resets the internal
`list.List`/`items` map, under the existing mutex. No other change to `LRU` or `Prefetcher`; `Prefetcher`
already treats "not in cache" and "in cache" identically regardless of *why* an entry is missing, so
clearing it is sufficient to make prefetch redo affected pages — no new API needed there.

## engine/comic changes

- New unexported, concurrency-safe type holding the current cap, e.g.:

  ```go
  // displayCap is the shared, mutable target size Prefetcher-sourced page
  // decodes are downscaled to fit within -- 0,0 means uncapped (decode at
  // full native resolution, today's behavior). Shared by pointer between
  // Session and its pageDecoder so a later SetDisplayCap call is visible
  // to in-flight and future Prefetcher.Ahead calls without re-constructing
  // either.
  type displayCap struct {
      mu   sync.Mutex
      w, h int
  }

  func (d *displayCap) get() (w, h int) {
      d.mu.Lock()
      defer d.mu.Unlock()
      return d.w, d.h
  }

  // set reports whether w,h actually differ from the previous value --
  // Session.SetDisplayCap uses this to skip clearing the cache on a
  // no-op call (e.g. a resize that settles back to the same size).
  func (d *displayCap) set(w, h int) (changed bool) {
      d.mu.Lock()
      defer d.mu.Unlock()
      changed = d.w != w || d.h != h
      d.w, d.h = w, h
      return changed
  }
  ```

- `Session` gains a `displayCap *displayCap` field, constructed (zero value: uncapped) in `Open`
  alongside `s.cache`/`s.prefetch` (`session.go` around line 96-97), and passed into `pageDecoder` (see
  below).
- `pageDecoder` (`session.go:224`, currently `struct{ arc archive.Archive }`) gains a `cap *displayCap`
  field: `type pageDecoder struct { arc archive.Archive; cap *displayCap }`, constructed as
  `pageDecoder{arc: arc, cap: dc}` where `Open` constructs `dc` before `cache.NewPrefetcher(...)`.
  `pageDecoder.DecodePage` (session.go:227) becomes:

  ```go
  func (d pageDecoder) DecodePage(i int) (image.Image, error) {
      img, err := decodeArchivePage(d.arc, i)
      if err != nil {
          return nil, err
      }
      if w, h := d.cap.get(); w > 0 && h > 0 {
          img = downscaleToFit(img, w, h)
      }
      return img, nil
  }
  ```

  `decodeArchivePage` itself (session.go:212, used directly by `Session.pageImage`'s on-demand path) is
  **not** touched — this is exactly the mechanism that keeps the on-demand path uncapped while only the
  Prefetcher's own decode path (which always goes through `pageDecoder.DecodePage`, never
  `decodeArchivePage` directly) gets the cap applied.
- New file `engine/comic/downscale.go`:

  ```go
  // downscaleToFit returns img unchanged if it already fits within
  // maxW x maxH in both dimensions, or a copy scaled down -- aspect ratio
  // preserved, never upscaled -- to fit within that box otherwise. Mirrors
  // internal/library/coverloader.go's scaleToFit (same contain-fit math,
  // same ApproxBiLinear choice -- that package's own doc comment notes it
  // switched from the higher-quality CatmullRom specifically for decode
  // speed, and this path has the same background-worker-decoding-many-
  // images shape Prefetcher already has). Deliberately does not also
  // convert to YCbCr the way coverloader.go's scaleToFit does afterward
  // -- that trick assumes JPEG-sourced (already-4:2:0-native) input, but
  // comic pages can be lossless-PNG-sourced too, where forcing 4:2:0
  // chroma subsampling would be a real (if small) new quality cost rather
  // than "free" -- left as a possible follow-up, not applied here; see
  // the design doc's Non-goals.
  func downscaleToFit(img image.Image, maxW, maxH int) image.Image {
      b := img.Bounds()
      w, h := b.Dx(), b.Dy()
      if w <= maxW && h <= maxH {
          return img
      }

      scale := math.Min(float64(maxW)/float64(w), float64(maxH)/float64(h))
      newW := int(math.Round(float64(w) * scale))
      newH := int(math.Round(float64(h) * scale))
      if newW < 1 {
          newW = 1
      }
      if newH < 1 {
          newH = 1
      }

      dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
      draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
      return dst
  }
  ```

- New exported `Session` method:

  ```go
  // SetDisplayCap sets the target size Prefetcher-sourced page decodes
  // are downscaled to fit within -- called by internal/reader whenever
  // the reader window's content size changes (debounced there; see the
  // design doc's Rendering section). w,h <= 0 means uncapped. A no-op if
  // the cap didn't actually change (e.g. a resize that settles back to
  // its previous size) -- otherwise clears the whole page cache (since
  // every previously-cached prefetched page was sized for the *old* cap,
  // and may now be too small -- or, if the cap shrank, unnecessarily
  // large, though that case isn't incorrect, just wasteful until it's
  // naturally evicted) and re-triggers prefetch from the current page so
  // nearby pages are redecoded at the new cap promptly.
  func (s *Session) SetDisplayCap(w, h int) {
      if !s.displayCap.set(w, h) {
          return
      }
      s.cache.Clear()
      s.prefetchForward(s.current)
  }
  ```

- `decodeArchivePage`'s doc comment (session.go:206-211) gets updated to note the new asymmetry (see
  Behavior above) instead of unconditionally promising identical pixels between a hit and a miss.

## internal/reader changes

- `pageArea` (`internal/reader/pagearea.go`) gains an `onSizeChanged func(size fyne.Size)` field (same
  shape as its existing `onZoneTapped`/`onScrolled`/`onMouseActivity` callback fields) and a
  `SetOnSizeChanged` setter, matching `SetOnScrolled`'s existing pattern. `pageArea` overrides
  `Resize(size fyne.Size)` (today it just inherits `widget.BaseWidget.Resize`) to detect an actual size
  change before calling it:

  ```go
  func (p *pageArea) Resize(size fyne.Size) {
      changed := size != p.Size()
      p.BaseWidget.Resize(size)
      if changed && p.onSizeChanged != nil {
          p.onSizeChanged(size)
      }
  }
  ```

  `pageArea` is the natural place for this: it's already the sole layer determining the window's content
  size (see its own doc comment in `newView`, "pageArea is the sole layer that determines the window's
  content size"), so Fyne already calls `Resize` on it for every window resize.
- `View` gains a `resizeDebounceTimer *time.Timer` field (same shape as the existing
  `barsHideTimer`/`cursorHideTimer` fields) and wires `v.pageArea.SetOnSizeChanged(v.onPageAreaResized)`
  in `newView`, alongside the other `pageArea` callback wiring (`SetOnScrolled`, `SetOnMouseActivity`).
  `closeComicThen` (`view.go:1296` onward) must also `Stop()` `resizeDebounceTimer`, exactly like it
  already does for `barsHideTimer`/`cursorHideTimer` -- without this, resizing the window and then
  immediately backing out of the comic within the debounce window leaves the timer pending; it fires
  after `CloseComic` has already cleared `enginestate.State`'s session (`state.go:240`), and
  `SetDisplayCap`'s pass-through has no nil-guard (by this codebase's own established convention --
  `Session` methods assume an open comic is the caller's responsibility, same as `NextPage`/`PeekPage`/
  etc.), so the stale callback panics on a nil session. This is a real, easily-reachable bug if missed,
  not a hypothetical -- guard it the same way the other two timers already are.
- New `View` method:

  ```go
  // resizeDebounceDelay is how long a window resize must settle before
  // onPageAreaResized actually pushes the new size down to the Engine --
  // a drag-resize fires many Resize calls in quick succession, and
  // clearing+re-prefetching the whole page cache on every single one
  // would be wasteful and could visibly stall the UI. A var, not a
  // const, so tests can shrink it instead of actually waiting.
  var resizeDebounceDelay = 300 * time.Millisecond

  func (v *View) onPageAreaResized(size fyne.Size) {
      if v.resizeDebounceTimer != nil {
          v.resizeDebounceTimer.Stop()
      }
      v.resizeDebounceTimer = time.AfterFunc(resizeDebounceDelay, func() {
          v.dispatch(func() {
              v.state.SetDisplayCap(int(size.Width), int(size.Height))
          })
      })
  }
  ```

  `time.AfterFunc`'s own callback already runs on its own goroutine (not the UI goroutine), so it's
  wrapped in `v.dispatch` (`fyne.Do` in production) before touching `v.state` -- matching this file's
  existing rule that `Engine`/Fyne-object access happens on the UI goroutine.
- `newView` also calls `v.onPageAreaResized(win.Canvas().Size())` once, right after constructing
  `pageArea` -- through the same debounced path as any other resize, not a separate immediate-apply
  case. This does **not** make the very first batch of prefetched pages benefit from the cap: per the
  `Engine` interface's own doc comment ("Opening the comic... happens before a View is constructed"),
  `enginestate.State.OpenComic` has already called `Session.Open`, which has already run its own initial
  `prefetchForward` -- uncapped, since `displayCap` starts at its zero/uncapped value -- before `View`
  or `pageArea` exist at all. What this bootstrap call actually does is guarantee the cap gets set for
  the first time ~`resizeDebounceDelay` after every comic opens (not only after a real user-initiated
  resize), which clears that already-uncapped initial prefetch and redoes it at the correct cap. This is
  a real, fixed, one-time cost paid on every comic open, not just on genuine resizes -- see Performance.
- `Engine` interface (`view.go:85-96`) gains `SetDisplayCap(w, h int)`; `enginestate.State` gains the
  matching pass-through (`return s.session.SetDisplayCap(w, h)`, alongside its other pass-throughs); the
  `fakeEngine` test double in `view_test.go` gains a field recording the last call's `w, h` for tests to
  assert against.

## Performance

- Capping happens in the Prefetcher's background workers, off the UI goroutine, same as the decode work
  it's already doing -- no new UI-thread cost.
- `ApproxBiLinear` over `CatmullRom` follows `internal/library/coverloader.go`'s own precedent exactly:
  that file's comment states it switched away from CatmullRom specifically to speed up caching, for a
  much smaller/less frequent workload (small cover thumbnails) than this one (potentially every page in
  a comic, at up to `lookahead` pages ahead of the reader at all times).
- Clearing the whole cache happens at most once per resize gesture (not once per frame dragged, thanks
  to the debounce) for actual mid-session resizes, which an active reader mostly doesn't do -- but it
  also happens once, unavoidably, on every comic open (see the bootstrap-call note above): the engine's
  own initial prefetch runs uncapped before `View` exists, so the first `SetDisplayCap` call always finds
  a real change to apply and clears it. That's a fixed, small, one-time cost per comic (not per page, not
  per resize) -- accepted as simpler than threading the window size into `Session.Open` itself just to
  avoid one redundant prefetch pass; revisit only if profiling shows it's actually worth avoiding.

## Testing

- `engine/cache`: `LRU.Clear()` -- populate a few entries, clear, confirm `Get` misses all of them and a
  subsequent `Put` succeeds normally (capacity/LRU-ordering behavior unaffected by having been cleared).
- `engine/comic`: `downscaleToFit` -- table-driven covering the same cases `internal/library/
  coverloader.go`'s `scaleToFit` exercises (as separate named tests there, in `coverloader_test.go`):
  already-fits (returned unchanged, same underlying pixels -- not a copy), width-bound, height-bound,
  both dimensions exceeded together, and a degenerate 1x1-result edge case. A `Session`-level test
  confirming `SetDisplayCap` actually caps subsequently-prefetched pages (poll the cache with a
  deadline loop, matching `engine/cache/prefetch_test.go`'s `TestPrefetcher_Ahead_PopulatesCache`)
  while a directly-fetched (on-demand miss) page stays full resolution -- directly exercising the new
  asymmetry. A test confirming a no-op `SetDisplayCap` call (same w,h as current) does not clear the
  cache (assert a previously-cached page is still present immediately after, with no timing race to
  account for).
- `internal/reader`: `pageArea.Resize` firing `onSizeChanged` only on an actual size change, not on a
  same-size `Resize` call (e.g. layout re-running without the window itself resizing). A `View`-level
  test with `resizeDebounceDelay` shrunk (matching `progressBarHideDelay`/`scrollPageTurnCooldown`'s
  existing test-shrinking pattern) confirming rapid repeated resizes collapse into a single
  `SetDisplayCap` call on `fakeEngine`, with the final size, once the debounce settles.

## Non-goals

- No width-halving for two-page mode -- the cap always uses the full window width regardless of display
  mode, so toggling between single- and two-page mode never needs to also invalidate the cache. Accepted
  as a deliberate over-provisioning in two-page mode (each page could be decoded up to ~2x wider than
  strictly needed side-by-side) in exchange for one fewer cache-invalidation trigger to reason about.
- No re-decode-at-full-resolution when a capped, prefetch-sourced page becomes the current page --
  confirmed during design: the capped copy is already sized for what the window can show, so there's
  nothing to gain visually, only a wasted decode.
- No YCbCr 4:2:0 conversion after downscaling (unlike `internal/library/coverloader.go`'s
  `scaleToFit`+`rgbaToYCbCr` pair) -- see `downscaleToFit`'s doc comment above for why; a reasonable
  follow-up if profiling ever shows the extra ~2.6x memory saving (YCbCr 4:2:0's ~1.5 bytes/pixel vs
  RGBA's 4 bytes/pixel) is worth the small additional quality cost for non-JPEG-sourced pages.
- No smarter shrink-only-grows-need-clearing logic for `SetDisplayCap` -- any actual size change clears
  the whole cache, even a window shrink (whose existing, now-larger-than-needed cached pages would still
  display correctly, just holding more memory than strictly necessary until naturally evicted). Simpler;
  revisit only if profiling shows the unconditional clear itself is a real cost.
- No interaction with a future zoom feature -- out of scope for this design, but the window-size-based
  cap this design adds is exactly the kind of thing a later zoom feature would need to account for (e.g.
  by not applying to whichever page is actively zoomed, or by capping to zoomed rather than window size)
  -- worth reading this doc first when that work starts.
