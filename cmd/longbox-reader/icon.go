package main

import (
	_ "embed"

	"fyne.io/fyne/v2"
)

// appIconPNG is the 256px rendering of the app icon (a longbox's end
// panel -- see cmd/gen-icon for the source of truth and how to
// regenerate every size after a design change). 256px is plenty for
// Fyne's own runtime use (window title bar, taskbar entry while
// running) -- Windows scales it down as needed. The .exe's own file
// icon (Explorer, Start Menu, taskbar before the app is even running)
// is a separate mechanism: resource.syso, generated from
// cmd/longbox-reader/icon/icon.ico and linked in automatically by the
// Go toolchain since it lives in this same directory.
//
//go:embed icon/icon-256.png
var appIconPNG []byte

var appIcon = fyne.NewStaticResource("icon.png", appIconPNG)
