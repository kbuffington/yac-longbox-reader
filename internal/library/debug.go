//go:build debugserver

package library

// DebugScrollToBottom scrolls the grid to its end (debugserver builds only).
func (v *View) DebugScrollToBottom() { v.grid.ScrollToBottom() }
