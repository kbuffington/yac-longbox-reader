//go:build windows

package main

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// user32's GetWindowPlacement/ShowWindow/GetWindowLongPtrW/
// AdjustWindowRectEx have no wrapper in golang.org/x/sys/windows (that
// package only wraps a small subset of user32), so they're bound
// directly via LazyDLL -- the standard, well-established pattern for
// calling arbitrary Win32 APIs from Go without cgo.
var (
	user32                 = windows.NewLazySystemDLL("user32.dll")
	procGetWindowPlacement = user32.NewProc("GetWindowPlacement")
	procShowWindow         = user32.NewProc("ShowWindow")
	procGetWindowLongPtrW  = user32.NewProc("GetWindowLongPtrW")
	procAdjustWindowRectEx = user32.NewProc("AdjustWindowRectEx")
)

// gwlStyle/gwlExStyle are GWL_STYLE/GWL_EXSTYLE, the indices
// GetWindowLongPtrW takes to read a window's style bits -- these are the
// inputs windowChrome needs to compute how much of rcNormalPosition
// (see normalSize) is non-client chrome rather than actual content area.
const (
	gwlStyle   = -16
	gwlExStyle = -20
)

// windowLongIndex converts a negative GWL_* index to the uintptr
// LazyProc.Call expects. Routed through a runtime int32 parameter
// (rather than a direct uintptr(uint32(gwlStyle)) constant conversion)
// specifically because Go rejects converting a negative constant
// straight to an unsigned type at compile time ("constant -16 overflows
// uint32") -- the same two's-complement bit pattern is fine to produce
// from a variable at runtime, which is all the Win32 ABI actually reads
// this as (a 32-bit int parameter).
func windowLongIndex(index int32) uintptr {
	return uintptr(uint32(index))
}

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

// normalSize returns the window's remembered non-maximized CLIENT
// (content) width/height -- the size fyne.Window.Resize expects, and
// what win.Canvas().Size() reports for an already-normal window.
// GetWindowPlacement's RcNormalPosition is in the same outer,
// chrome-included convention as GetWindowRect (confirmed against
// observed behavior: using it unadjusted here previously caused the
// window to grow by one title-bar's worth of height on every single
// close/reopen cycle, since the saved "client" size was actually already
// including chrome from the cycle before, and windowChrome's subtraction
// got added right back on top of it again) -- so windowChrome's
// style-based non-client size must be subtracted out here before
// returning.
func normalSize(handle nativeWindowHandle) (width, height int, ok bool) {
	p, ok := getPlacement(handle)
	if !ok {
		return 0, 0, false
	}
	r := p.RcNormalPosition
	extraW, extraH, ok := windowChrome(handle)
	if !ok {
		return 0, 0, false
	}
	return int(r.Right-r.Left) - extraW, int(r.Bottom-r.Top) - extraH, true
}

// windowChrome returns how much wider/taller handle's OUTER (window)
// rect is than its CLIENT (content) rect for its current style --
// title bar height plus left+right and top+bottom border thickness.
// Computed from the window's style/exstyle bits via AdjustWindowRectEx,
// not by comparing GetWindowRect/GetClientRect on the live window
// directly, since that comparison would itself be wrong while currently
// maximized (Windows extends a maximized window's invisible resize
// border past the screen edges, changing the live rect delta without
// the actual title-bar/border style having changed at all) -- passing a
// zero-sized rect through AdjustWindowRectEx for this style always
// yields the true chrome size regardless of the window's current
// min/max/restored state.
func windowChrome(handle nativeWindowHandle) (extraWidth, extraHeight int, ok bool) {
	style, _, _ := procGetWindowLongPtrW.Call(uintptr(handle), windowLongIndex(gwlStyle))
	exStyle, _, _ := procGetWindowLongPtrW.Call(uintptr(handle), windowLongIndex(gwlExStyle))

	var r windows.Rect // zero-sized client rect {0,0,0,0}
	ret, _, _ := procAdjustWindowRectEx.Call(
		uintptr(unsafe.Pointer(&r)),
		style,
		0, // bMenu -- this app has no menu bar
		exStyle,
	)
	if ret == 0 {
		return 0, 0, false
	}
	return int(r.Right - r.Left), int(r.Bottom - r.Top), true
}

func maximizeWindow(handle nativeWindowHandle) {
	procShowWindow.Call(uintptr(handle), uintptr(swMaximize))
}
