package reader

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/dialogshell"
)

// readingSettingsDialog is the handle returned by showReadingSettings.
// Its unexported fields let tests drive the toggle/checkbox and Close
// button directly, the same way internal/settings.Dialog exposes its
// fields.
type readingSettingsDialog struct {
	dialog                   *dialogshell.Shell
	toggle                   *toggleSwitch
	autoDetectCheck          *widget.Check
	detectBordersCheck       *widget.Check
	sensitivityToggle        *toggleSwitch
	showProgressRingCheck    *widget.Check
	showPageNumberCheck      *widget.Check
	continueToNextIssueCheck *widget.Check
	closeBtn                 *widget.Button
}

// showReadingSettings displays the modal Reading Settings dialog over
// win: the "Background color" black/white toggle (seeded from
// backgroundBlack), the "Auto-detect double-page spreads" checkbox
// (seeded from autoDetectSpreads), the "Detect page borders" checkbox
// (seeded from detectBorders), and the "Border sensitivity"
// Standard/Sensitive toggle (seeded from borderSensitive). Like the
// background toggle, there's no Save/Cancel staging -- every onChanged
// callback fires immediately as its control is flipped, so changes
// apply live (see
// View.setBackgroundBlack/setSpreadAutoDetect/setDetectBorders/setBorderSensitivity),
// and the dialog just has a single Close button.
//
// sensitivityToggle is always visible but disabled whenever border
// detection is off, since it has no effect on its own: seeded disabled
// at construction when detectBorders starts false, and kept in sync
// live as detectBordersCheck is flipped within the same dialog session.
//
// showProgressRing seeds the "Show circular progress bar" checkbox --
// see internal/reader/progressring.go for the ring itself.
// onShowProgressRingChanged reports a change immediately, same
// apply-immediately pattern as the rest of this dialog.
//
// showPageNumber seeds the "Always show page number" checkbox -- the
// current page number centered inside that same ring (see
// progressring.go's pageText/SetShowPageNumber). onShowPageNumberChanged
// reports a change immediately, same apply-immediately pattern as the
// rest of this dialog.
//
// continueToNextIssue seeds the "Auto-continue between issues" checkbox
// (governs both directions -- see view.go's canContinueToNextIssue/
// canContinueToPreviousIssue).
//
// autoDetectCheck/detectBordersCheck/showProgressRingCheck/
// showPageNumberCheck/continueToNextIssueCheck are seeded by setting
// Checked directly (not via SetChecked, which fires OnChanged as a side
// effect whenever the value differs from the widget's own zero-value
// default -- see readingsettings_test.go's seeding-doesn't-fire-OnChanged
// tests) -- mirrors newToggleSwitch's identical reasoning for seeding
// Toggled via its own struct literal instead of SetToggled.
func showReadingSettings(win fyne.Window, backgroundBlack bool, onChanged func(black bool), autoDetectSpreads bool, onAutoDetectChanged func(auto bool), detectBorders bool, onDetectBordersChanged func(detect bool), borderSensitive bool, onBorderSensitivityChanged func(sensitive bool), showProgressRing bool, onShowProgressRingChanged func(show bool), showPageNumber bool, onShowPageNumberChanged func(show bool), continueToNextIssue bool, onContinueToNextIssueChanged func(continueToNext bool)) *readingSettingsDialog {
	d := &readingSettingsDialog{}
	// Toggled represents black directly -- no negation needed, matching
	// the Library Settings dialog's "Background color" toggle (see
	// internal/settings.Show): "on" means black in both.
	d.toggle = newToggleSwitch(backgroundBlack, onChanged)

	d.autoDetectCheck = widget.NewCheck("", onAutoDetectChanged)
	d.autoDetectCheck.Checked = autoDetectSpreads

	d.sensitivityToggle = newToggleSwitch(borderSensitive, onBorderSensitivityChanged)
	if !detectBorders {
		d.sensitivityToggle.Disable()
	}

	d.detectBordersCheck = widget.NewCheck("", func(detect bool) {
		if detect {
			d.sensitivityToggle.Enable()
		} else {
			d.sensitivityToggle.Disable()
		}
		onDetectBordersChanged(detect)
	})
	d.detectBordersCheck.Checked = detectBorders

	d.showProgressRingCheck = widget.NewCheck("", onShowProgressRingChanged)
	d.showProgressRingCheck.Checked = showProgressRing

	d.showPageNumberCheck = widget.NewCheck("", onShowPageNumberChanged)
	d.showPageNumberCheck.Checked = showPageNumber

	d.continueToNextIssueCheck = widget.NewCheck("", onContinueToNextIssueChanged)
	d.continueToNextIssueCheck.Checked = continueToNextIssue

	// White then Black, not Black then White: toggleSwitchRenderer.Layout
	// slides the indicator right when Toggled is true, and Toggled here
	// represents black -- the right-hand label must be whichever state
	// Toggled true actually means, or the indicator visually points at
	// the wrong word.
	bgRow := container.NewHBox(widget.NewLabel("White"), d.toggle, widget.NewLabel("Black"))
	sensitivityRow := container.NewHBox(widget.NewLabel("Standard"), d.sensitivityToggle, widget.NewLabel("Sensitive"))
	content := widget.NewForm(
		widget.NewFormItem("Background color", bgRow),
		widget.NewFormItem("Auto-detect double-page spreads", d.autoDetectCheck),
		widget.NewFormItem("Detect page borders", d.detectBordersCheck),
		widget.NewFormItem("Border sensitivity", sensitivityRow),
		widget.NewFormItem("Show circular progress bar", d.showProgressRingCheck),
		widget.NewFormItem("Always show page number", d.showPageNumberCheck),
		widget.NewFormItem("Auto-continue between issues", d.continueToNextIssueCheck),
	)

	d.dialog = dialogshell.New("Reading Settings", content, win)
	d.closeBtn = widget.NewButton("Close", func() { d.dialog.Hide() })
	d.dialog.SetButtons([]fyne.CanvasObject{d.closeBtn})
	d.dialog.Show()

	return d
}
