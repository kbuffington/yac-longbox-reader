//go:build !windows

package main

// No native window-maximize implementation on this platform -- see
// nativeWindowHandle's doc comment (windowplacement.go) for what each
// function means. WindowMaximized in config just stays false forever on
// these platforms, which is a harmless no-op on startup: main.go only
// ever acts on it being true.

func findOwnWindow() (nativeWindowHandle, bool) { return 0, false }

func windowIsMaximized(nativeWindowHandle) bool { return false }

func normalSize(nativeWindowHandle) (width, height int, ok bool) { return 0, 0, false }

func maximizeWindow(nativeWindowHandle) {}

func setNormalPlacement(nativeWindowHandle, int, int, bool) {}

func setTitleBarDarkMode(nativeWindowHandle, bool) {}

func clearAlwaysOnTop(nativeWindowHandle) {}

func bringToFront(nativeWindowHandle) {}
