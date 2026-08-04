//go:build windows

package main

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// user32's GetWindowPlacement/ShowWindow have no wrapper in
// golang.org/x/sys/windows (that package only wraps a small subset of
// user32), so they're bound directly via LazyDLL -- the standard,
// well-established pattern for calling arbitrary Win32 APIs from Go
// without cgo.
var (
	user32                 = windows.NewLazySystemDLL("user32.dll")
	procGetWindowPlacement = user32.NewProc("GetWindowPlacement")
	procShowWindow         = user32.NewProc("ShowWindow")
)

// swMaximize is SW_MAXIMIZE (the command passed to ShowWindow) and
// SW_SHOWMAXIMIZED (the state GetWindowPlacement reports back) -- both
// the same value, 3, in the real Win32 API.
const swMaximize = 3

// point/windowPlacement mirror the native POINT/WINDOWPLACEMENT struct
// layouts exactly (matching field sizes/order is required for the raw
// unsafe.Pointer passed to GetWindowPlacement to be interpreted
// correctly) -- windows.Rect already matches native RECT, reused here
// rather than redefining it.
type point struct {
	X, Y int32
}

type windowPlacement struct {
	Length           uint32
	Flags            uint32
	ShowCmd          uint32
	PtMinPosition    point
	PtMaxPosition    point
	RcNormalPosition windows.Rect
}

// findOwnWindow enumerates top-level windows looking for one owned by
// this process (matched by process ID, via GetWindowThreadProcessId) and
// currently visible -- Fyne creates exactly one such window, so this
// reliably finds it without needing to match by title (which could
// change in a future feature, e.g. showing the open comic's name).
func findOwnWindow() (nativeWindowHandle, bool) {
	pid := uint32(os.Getpid())
	var found windows.HWND

	cb := windows.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		var winPid uint32
		if _, err := windows.GetWindowThreadProcessId(hwnd, &winPid); err != nil {
			return 1 // couldn't identify this window's owner -- keep looking
		}
		if winPid == pid && windows.IsWindowVisible(hwnd) {
			found = hwnd
			return 0 // stop enumerating
		}
		return 1 // keep enumerating
	})

	// EnumWindows returns an error whenever the callback stops
	// enumeration early (returns 0) -- expected here, not a real
	// failure, so it's deliberately ignored in favor of checking found.
	_ = windows.EnumWindows(cb, nil)

	if found == 0 {
		return 0, false
	}
	return nativeWindowHandle(found), true
}

func getPlacement(handle nativeWindowHandle) (windowPlacement, bool) {
	var p windowPlacement
	p.Length = uint32(unsafe.Sizeof(p))
	ret, _, _ := procGetWindowPlacement.Call(uintptr(handle), uintptr(unsafe.Pointer(&p)))
	return p, ret != 0
}

func windowIsMaximized(handle nativeWindowHandle) bool {
	p, ok := getPlacement(handle)
	return ok && p.ShowCmd == swMaximize
}

func normalSize(handle nativeWindowHandle) (width, height int, ok bool) {
	p, ok := getPlacement(handle)
	if !ok {
		return 0, 0, false
	}
	r := p.RcNormalPosition
	return int(r.Right - r.Left), int(r.Bottom - r.Top), true
}

func maximizeWindow(handle nativeWindowHandle) {
	procShowWindow.Call(uintptr(handle), uintptr(swMaximize))
}
