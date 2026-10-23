//go:build windows

package singleinstance

import (
	"errors"

	"golang.org/x/sys/windows"
)

func acquireMutex(name string) (release func(), owner bool, err error) {
	h, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(name))
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(h)
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return func() { windows.CloseHandle(h) }, true, nil
}

var procAllowSetForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

const asfwAny = 0xFFFFFFFF // ASFW_ANY

// allowForeground lets the owner take focus -- Windows' foreground lock
// otherwise only flashes its taskbar button.
func allowForeground() { procAllowSetForegroundWindow.Call(uintptr(asfwAny)) }
