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
// calling arbitrary Win32 APIs from Go without cgo. dwmapi's
// DwmSetWindowAttribute (used by setTitleBarDarkMode) is the same story,
// from a separate DLL.
var (
	user32                    = windows.NewLazySystemDLL("user32.dll")
	procGetWindowPlacement    = user32.NewProc("GetWindowPlacement")
	procSetWindowPlacement    = user32.NewProc("SetWindowPlacement")
	procShowWindow            = user32.NewProc("ShowWindow")
	procGetWindowLongPtrW     = user32.NewProc("GetWindowLongPtrW")
	procAdjustWindowRectEx    = user32.NewProc("AdjustWindowRectEx")
	procSetWindowPos          = user32.NewProc("SetWindowPos")
	procSendMessageW          = user32.NewProc("SendMessageW")
	dwmapi                    = windows.NewLazySystemDLL("dwmapi.dll")
	procDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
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

// swShowNormal is SW_SHOWNORMAL -- the WINDOWPLACEMENT ShowCmd value for
// an ordinary, non-maximized/non-minimized window, used by
// setNormalPlacement below.
const swShowNormal = 1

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

// setNormalPlacement sets handle's remembered normal (non-maximized)
// CLIENT size to width x height, and its show state to maximized or
// restored-to-that-size, in one atomic native call -- see
// toggleFullScreen's exit-fullscreen branch (main.go) for why this
// exists instead of the more obvious fyne.Window.Resize +
// (conditionally) maximizeWindow.
func setNormalPlacement(handle nativeWindowHandle, width, height int, maximized bool) {
	p, ok := getPlacement(handle)
	if !ok {
		return
	}
	extraW, extraH, ok := windowChrome(handle)
	if !ok {
		return
	}
	p.RcNormalPosition.Right = p.RcNormalPosition.Left + int32(width+extraW)
	p.RcNormalPosition.Bottom = p.RcNormalPosition.Top + int32(height+extraH)
	if maximized {
		p.ShowCmd = swMaximize
	} else {
		p.ShowCmd = swShowNormal
	}
	procSetWindowPlacement.Call(uintptr(handle), uintptr(unsafe.Pointer(&p)))
}

// dwmwaUseImmersiveDarkMode is DWMWA_USE_IMMERSIVE_DARK_MODE, the
// DwmSetWindowAttribute attribute that toggles a window's title bar
// between the OS's own dark/light caption look -- value 20, correct for
// Windows 10 build 18985+ (20H1 and later) and Windows 11. Older 1809-
// 1909 builds used the undocumented value 19 instead, not supported here
// -- DwmSetWindowAttribute on those older builds just returns a failure
// HRESULT for value 20, which becomes a no-op.
const dwmwaUseImmersiveDarkMode = 20

// swpFrameChangeFlags are the SWP_* flags passed to SetWindowPos in
// setTitleBarDarkMode below, chosen to make that call a pure "redraw the
// frame now" trigger and nothing else: SWP_NOMOVE|SWP_NOSIZE|
// SWP_NOZORDER|SWP_NOACTIVATE suppress every side effect SetWindowPos
// would normally have (moving, resizing, restacking, stealing focus),
// leaving only SWP_FRAMECHANGED's actual effect -- force Windows to
// recalculate and repaint the non-client area (the title bar).
const swpFrameChangeFlags = 0x0002 | 0x0001 | 0x0004 | 0x0010 | 0x0020 // NOMOVE|NOSIZE|NOZORDER|NOACTIVATE|FRAMECHANGED

// wmNCActivate is WM_NCACTIVATE -- see setTitleBarDarkMode for why
// faking this message is what's needed here.
const wmNCActivate = 0x0086

// setTitleBarDarkMode sets handle's title bar to dark or light chrome --
// see main.go's applyTitleBarDarkMode for the caller and the Reading
// Settings background-color preference it's tied to. Best-effort: the
// BOOL DwmSetWindowAttribute expects is passed as a stack-local int32
// (0/1), matching the fixed 4-byte size passed in the call below
// regardless of platform pointer width.
//
// DwmSetWindowAttribute alone updates the window's internal dark-mode
// state but doesn't repaint the title bar to match. This doesn't force
// a repaint automatically, but faking a WM_NCACTIVATE as if the app
// got focus, repaints immediately. SetWindowPos is kept
// alongside it since it's still the documented way to force a
// non-client geometry recalculation and costs nothing extra.
func setTitleBarDarkMode(handle nativeWindowHandle, dark bool) {
	var value int32
	if dark {
		value = 1
	}
	procDwmSetWindowAttribute.Call(uintptr(handle), uintptr(dwmwaUseImmersiveDarkMode), uintptr(unsafe.Pointer(&value)), unsafe.Sizeof(value))
	procSetWindowPos.Call(uintptr(handle), 0, 0, 0, 0, 0, uintptr(swpFrameChangeFlags))
	procSendMessageW.Call(uintptr(handle), wmNCActivate, 0, 0)
	procSendMessageW.Call(uintptr(handle), wmNCActivate, 1, 0)
}

// hwndNotopmost is HWND_NOTOPMOST (-2), the special SetWindowPos
// hWndInsertAfter value that removes a window's WS_EX_TOPMOST style --
// unlike gwlStyle/gwlExStyle above (read as a 32-bit int regardless of
// register width), hWndInsertAfter is a real pointer-sized value, so it
// needs the actual sign-extended bit pattern. ^uintptr(1) produces that
// (all-ones except the low bit) correctly at any pointer width.
const hwndNotopmost = ^uintptr(1)

// swpClearTopmostFlags: NOMOVE|NOSIZE|NOACTIVATE -- change only the
// window's topmost z-order placement, nothing else about its position,
// size, or focus.
const swpClearTopmostFlags = 0x0002 | 0x0001 | 0x0010

// clearAlwaysOnTop removes handle's WS_EX_TOPMOST style, if set. Exists
// because Fyne's SetFullScreen(true) (via its glfw driver) leaves a
// fullscreened window both topmost AND never auto-minimized on focus
// loss -- go-gl/glfw's Win32 backend sets WS_EX_TOPMOST on any window
// with window->monitor set (win32_window.c's getWindowExStyle), and
// normally un-sets it again via GLFW's own auto-iconify-on-blur handling,
// but Fyne unconditionally disables that
// (glfw.WindowHint(glfw.AutoIconify, glfw.False), window_desktop.go, no
// per-window override). Left alone, that combination means Alt+Tab moves
// focus away from a fullscreened window here but it stays visually
// pinned in front of whatever was switched to -- confirmed live (a
// GetWindowLongPtrW read showed WS_EX_TOPMOST set immediately after
// SetFullScreen(true), and this app never calls RequestAlwaysOnTop
// itself). A one-time clear right after SetFullScreen(true) is enough:
// GLFW only (re)applies HWND_TOPMOST on entering fullscreen or on
// un-iconifying a fullscreen window, and since auto-iconify is off,
// neither happens again on its own -- see toggleFullScreen's call site.
func clearAlwaysOnTop(handle nativeWindowHandle) {
	procSetWindowPos.Call(uintptr(handle), hwndNotopmost, 0, 0, 0, 0, uintptr(swpClearTopmostFlags))
}

var (
	procIsIconic            = user32.NewProc("IsIconic")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procFlashWindowEx       = user32.NewProc("FlashWindowEx")
)

const (
	swRestore       = 9  // SW_RESTORE
	flashwAll       = 3  // FLASHW_ALL
	flashwTimerNoFG = 12 // FLASHW_TIMERNOFG
)

// flashWInfo mirrors native FLASHWINFO.
type flashWInfo struct {
	CbSize    uint32
	Hwnd      uintptr
	DwFlags   uint32
	UCount    uint32
	DwTimeout uint32
}

// bringToFront restores the window if minimized and activates it,
// flashing its taskbar button if Windows' foreground lock refuses.
func bringToFront(handle nativeWindowHandle) {
	if iconic, _, _ := procIsIconic.Call(uintptr(handle)); iconic != 0 {
		procShowWindow.Call(uintptr(handle), swRestore)
	}
	if ok, _, _ := procSetForegroundWindow.Call(uintptr(handle)); ok != 0 {
		return
	}
	info := flashWInfo{Hwnd: uintptr(handle), DwFlags: flashwAll | flashwTimerNoFG}
	info.CbSize = uint32(unsafe.Sizeof(info))
	procFlashWindowEx.Call(uintptr(unsafe.Pointer(&info)))
}
