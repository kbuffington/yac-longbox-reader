//go:build debugserver

package reader

// DebugBack closes the comic exactly like the back button does
// (debugserver builds only).
func (v *View) DebugBack() { v.back() }

// DebugNext/DebugPrev turn forward/back a spread like Right/Left outside
// manga mode, minus fit-mode panning (debugserver builds only). Dropped
// while a turn is in flight, same as a key press.
func (v *View) DebugNext() { v.nextPage() }
func (v *View) DebugPrev() { v.prevPage() }

// DebugSeek jumps to page (0-based) like a progress-bar seek
// (debugserver builds only).
func (v *View) DebugSeek(page int) { v.seekPage(page) }
