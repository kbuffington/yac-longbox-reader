//go:build windows

package main

var procShowCursor = user32.NewProc("ShowCursor")

// setSystemCursorVisible shows or hides the OS mouse cursor.
func setSystemCursorVisible(visible bool) {
	show := 0
	if visible {
		show = 1
	}
	procShowCursor.Call(uintptr(show))
}
