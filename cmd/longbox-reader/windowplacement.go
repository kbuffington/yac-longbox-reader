package main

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
type nativeWindowHandle uintptr
