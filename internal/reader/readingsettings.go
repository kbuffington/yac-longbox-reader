package reader

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// readingSettingsDialog is the handle returned by showReadingSettings.
// Its unexported fields let tests drive the toggle/checkbox and Close
// button directly, the same way internal/settings.Dialog exposes its
// fields.
type readingSettingsDialog struct {
	dialog             *dialog.CustomDialog
	toggle             *toggleSwitch
	autoDetectCheck    *widget.Check
	detectBordersCheck *widget.Check
	closeBtn           *widget.Button
}

// showReadingSettings displays the modal Reading Settings dialog over
// win: the "Background color" white/black toggle (seeded from
// backgroundWhite), the "Auto-detect double-page spreads" checkbox
// (seeded from autoDetectSpreads), and the "Detect page borders"
// checkbox (seeded from detectBorders). Like the background toggle,
// there's no Save/Cancel staging -- every onChanged callback fires
// immediately as its control is flipped, so changes apply live (see
// View.setBackgroundWhite/setSpreadAutoDetect/setDetectBorders), and the
// dialog just has a single Close button.
//
// autoDetectCheck/detectBordersCheck are seeded by setting Checked
// directly (not via SetChecked, which fires OnChanged as a side effect
// whenever the value differs from the widget's own zero-value default --
// see readingsettings_test.go's seeding-doesn't-fire-OnChanged tests) --
// mirrors newToggleSwitch's identical reasoning for seeding Toggled via
// its own struct literal instead of SetToggled.
func showReadingSettings(win fyne.Window, backgroundWhite bool, onChanged func(white bool), autoDetectSpreads bool, onAutoDetectChanged func(auto bool), detectBorders bool, onDetectBordersChanged func(detect bool)) *readingSettingsDialog {
	d := &readingSettingsDialog{}
	d.toggle = newToggleSwitch(backgroundWhite, onChanged)

	d.autoDetectCheck = widget.NewCheck("", onAutoDetectChanged)
	d.autoDetectCheck.Checked = autoDetectSpreads

	d.detectBordersCheck = widget.NewCheck("", onDetectBordersChanged)
	d.detectBordersCheck.Checked = detectBorders

	bgRow := container.NewHBox(widget.NewLabel("Black"), d.toggle, widget.NewLabel("White"))
	content := widget.NewForm(
		widget.NewFormItem("Background color", bgRow),
		widget.NewFormItem("Auto-detect double-page spreads", d.autoDetectCheck),
		widget.NewFormItem("Detect page borders", d.detectBordersCheck),
	)

	d.dialog = dialog.NewCustomWithoutButtons("Reading Settings", content, win)
	d.closeBtn = widget.NewButton("Close", func() { d.dialog.Hide() })
	d.dialog.SetButtons([]fyne.CanvasObject{d.closeBtn})
	d.dialog.Show()

	return d
}
