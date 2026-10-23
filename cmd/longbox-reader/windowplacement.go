package main

import "time"

// nativeWindowHandle is an opaque OS-level window handle. Meaningful
// only on platforms with a real implementation of the functions below
// (currently just Windows -- see windowplacement_windows.go; every other
// platform gets windowplacement_other.go's no-op stubs). Declared here,
// outside either build-tagged file, so main.go can reference the type
// without itself needing any build tags.
//
// Each platform file implements:
//
//	findOwnWindow() (nativeWindowHandle, bool)
//		Returns this process's own top-level, visible window. ok is
//		false if it can't be found -- e.g. called before the window has
//		actually been created at the OS level (main()'s startup retries
//		a few times to absorb that race), or on a platform with no
//		implementation.
//
//	windowIsMaximized(nativeWindowHandle) bool
//		Reports whether the window is currently OS-maximized.
//
//	normalSize(nativeWindowHandle) (width, height int, ok bool)
//		Returns the window's remembered non-maximized width/height --
//		the size the title bar's Restore button would return to, valid
//		whether or not the window is currently maximized. ok is false
//		if it couldn't be read.
//
//	maximizeWindow(nativeWindowHandle)
//		Tells the OS to maximize the window.
//
//	setNormalPlacement(handle nativeWindowHandle, width, height int, maximized bool)
//		Atomically sets the window's remembered normal (non-maximized)
//		size to width x height (client area) and its show state to
//		maximized or restored -- see its own doc comment
//		(windowplacement_windows.go) for why this exists instead of
//		Resize + maximizeWindow. Best-effort -- a no-op on platforms
//		without support.
//
//	setTitleBarDarkMode(nativeWindowHandle, dark bool)
//		Toggles the window's title bar between the OS's own dark/light
//		caption look. Best-effort -- a no-op on platforms/OS versions
//		without support.
//
//	clearAlwaysOnTop(nativeWindowHandle)
//		Removes the OS-level "always on top" flag GLFW's fullscreen
//		implementation sets, if present. Best-effort -- a no-op on
//		platforms without support.
//
//	bringToFront(nativeWindowHandle)
//		Restores the window if minimized and activates it (flashing its
//		taskbar button if the OS refuses). Best-effort.
type nativeWindowHandle uintptr

// waitForOwnWindow polls briefly, synchronously on the calling goroutine,
// for this process's native window handle to exist -- there's a small
// race between win.Show() returning and the underlying OS window
// actually being created. Deliberately not spawned as its own goroutine:
// every caller needs to follow up with a native call against a window
// GLFW owns on this same OS thread, and calling that cross-thread risks
// the OS deferring its effect. Shared by every startup-time
// native-window action that needs the handle before it can act
// (currently restoreMaximized and applyTitleBarDarkMode, both in
// main.go). Best-effort: if the handle never turns up (e.g. no native
// implementation on this platform), callers just skip their action.
func waitForOwnWindow() (nativeWindowHandle, bool) {
	for i := 0; i < 20; i++ {
		if handle, ok := findOwnWindow(); ok {
			return handle, true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return 0, false
}
