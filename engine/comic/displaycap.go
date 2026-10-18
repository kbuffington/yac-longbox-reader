package comic

import "sync"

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

// DisplayCap returns the current cap (0,0 = uncapped).
func (s *Session) DisplayCap() (w, h int) { return s.displayCap.get() }

// SetDisplayCap sets the target size Prefetcher-sourced page decodes
// are downscaled to fit within -- called by internal/reader whenever
// the reader window's content size changes (debounced there). w,h <= 0
// means uncapped. A no-op if the cap didn't actually change (e.g. a
// resize that settles back to its previous size) -- otherwise clears
// the whole page cache (since every previously-cached prefetched page
// was sized for the *old* cap, and may now be too small -- or, if the
// cap shrank, unnecessarily large, though that case isn't incorrect,
// just wasteful until it's naturally evicted) and re-triggers prefetch
// from the current page so nearby pages are redecoded at the new cap
// promptly.
func (s *Session) SetDisplayCap(w, h int) {
	if !s.displayCap.set(w, h) {
		return
	}
	s.cache.Clear()
	s.prefetchForward(s.current)
}
