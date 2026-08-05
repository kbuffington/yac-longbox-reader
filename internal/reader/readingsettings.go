package reader

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// readingSettingsDialog is the handle returned by showReadingSettings.
// Its unexported fields let tests drive the toggle and Close button
// directly, the same way internal/settings.Dialog exposes its fields.
type readingSettingsDialog struct {
	dialog   *dialog.CustomDialog
	toggle   *toggleSwitch
	closeBtn *widget.Button
}

// showReadingSettings displays the modal Reading Settings dialog over
// win: for now, just the "Background color" white/black toggle, seeded
// from backgroundWhite. Unlike internal/settings' Library Settings
// dialog, there's no Save/Cancel staging -- onChanged fires immediately
// as the toggle is flipped, so the reader's background changes live
// (see View.setBackgroundWhite), and the dialog just has a single Close
// button.
func showReadingSettings(win fyne.Window, backgroundWhite bool, onChanged func(white bool)) *readingSettingsDialog {
	d := &readingSettingsDialog{}
	d.toggle = newToggleSwitch(backgroundWhite, onChanged)

	row := container.NewHBox(widget.NewLabel("Black"), d.toggle, widget.NewLabel("White"))
	content := widget.NewForm(widget.NewFormItem("Background color", row))

	d.dialog = dialog.NewCustomWithoutButtons("Reading Settings", content, win)
	d.closeBtn = widget.NewButton("Close", func() { d.dialog.Hide() })
	d.dialog.SetButtons([]fyne.CanvasObject{d.closeBtn})
	d.dialog.Show()

	return d
}
