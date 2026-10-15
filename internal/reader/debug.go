//go:build debugserver

package reader

// DebugBack closes the comic exactly like the back button does
// (debugserver builds only).
func (v *View) DebugBack() { v.back() }
