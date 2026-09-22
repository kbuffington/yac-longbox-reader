package reader

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/dialogshell"
)

// MangaScope is where a manga-mode change applies.
type MangaScope int

const (
	MangaScopeComic MangaScope = iota
	MangaScopeFolder
)

// mangaModeDialog asks where to apply a manga-mode toggle.
type mangaModeDialog struct {
	dialog                         *dialogshell.Shell
	description                    *widget.Label
	comicBtn, folderBtn, cancelBtn *widget.Button
	onClose                        func()
}

// showMangaModeDialog shows the Enable/Disable prompt for the current
// state. onChoose gets the picked scope (not called on Cancel); onClose
// runs on every dismissal, before onChoose.
func showMangaModeDialog(win fyne.Window, enabled bool, onChoose func(MangaScope), onClose func()) *mangaModeDialog {
	title := "Enable Manga Mode"
	direction := "right-to-left"
	if enabled {
		title = "Disable Manga Mode"
		direction = "left-to-right"
	}
	d := &mangaModeDialog{onClose: onClose}
	d.description = widget.NewLabel("Which comics do you want to present for " + direction + " reading?")
	d.dialog = dialogshell.New(title, d.description, win)
	choose := func(s MangaScope) func() {
		return func() {
			d.hide()
			onChoose(s)
		}
	}
	d.comicBtn = widget.NewButton("Just this comic", choose(MangaScopeComic))
	d.folderBtn = widget.NewButton("The entire folder", choose(MangaScopeFolder))
	d.cancelBtn = widget.NewButton("Cancel", d.hide)
	d.dialog.SetButtons([]fyne.CanvasObject{d.comicBtn, d.folderBtn, d.cancelBtn})
	d.dialog.Show()
	return d
}

func (d *mangaModeDialog) hide() {
	d.dialog.Hide()
	d.onClose()
}
