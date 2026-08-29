package reader

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// loadingSpinnerMinWidth is the infinite progress bar's minimum
// on-screen width -- widened to match the cover card's own on-screen
// cover width (see loadingLayout) whenever that's wider, but never
// shrinks below this floor.
const loadingSpinnerMinWidth float32 = 200

// loadingSpinnerGap is the vertical gap between the title chip's bottom
// edge and the spinner below it.
const loadingSpinnerGap float32 = 30

// loadingSpinnerHeight is the spinner's fixed height -- shorter than
// ProgressBarInfinite's own MinSize().Height (sized to fit a "100%"
// label the infinite variant never shows), which read as oversized here.
const loadingSpinnerHeight float32 = 12

// LoadingView is a brief interstitial screen shown immediately on
// opening a comic, while its archive is opened and its first page
// decoded in the background (engine/comic.Session.Open -- can take
// several seconds for a very large issue), so a tap on a grid tile
// visibly registers right away instead of leaving the Library grid
// looking unresponsive for that whole wait. Replaced by the real
// reader.View once that finishes -- see main.go's openComicInReader.
// Shows the same cover/title card (coverPanel) the reader's own "now
// reading" overlay does, plus a spinner below it.
type LoadingView struct {
	container *fyne.Container
	bg        *canvas.Rectangle
	card      *coverPanel
	spinner   *widget.ProgressBarInfinite
}

// NewLoading builds a LoadingView filling the window with the same
// background color the reader itself will use (see backgroundColor) and
// the same cover/title card as the reader's "now reading" overlay
// (title/coverPath/win/dispatch are passed straight through to
// newCoverPanel), so switching to it doesn't visually jar against
// whatever comes next.
func NewLoading(title, coverPath string, win fyne.Window, backgroundBlack bool, dispatch func(func())) *LoadingView {
	bg := canvas.NewRectangle(backgroundColor(!backgroundBlack))
	card := newCoverPanel(title, coverPath, win, dispatch)
	spinner := widget.NewProgressBarInfinite()

	return &LoadingView{
		container: container.New(loadingLayout{}, bg, card, spinner),
		bg:        bg,
		card:      card,
		spinner:   spinner,
	}
}

// CanvasObject returns the view's root canvas object, ready to set as a
// window's content.
func (l *LoadingView) CanvasObject() fyne.CanvasObject {
	return l.container
}

// Stop stops the spinner's animation. Must be called before discarding
// a LoadingView -- ProgressBarInfinite's animation otherwise keeps
// running forever, even once no longer part of any visible canvas (see
// its own doc comment: "loops ... until Stop() is called").
func (l *LoadingView) Stop() {
	l.spinner.Stop()
}

// loadingLayout fills the container with bg, gives card (the cover/
// title card) that same full size -- coverPanel's own MinSize is always
// zero (see coverPanelLayout's doc comment), so it must be given the
// full size explicitly, same as reader.View itself does -- then
// positions spinner loadingSpinnerGap below the title chip's real
// bottom edge, centered horizontally and widened to at least the card's
// own on-screen cover width.
//
// Resizing card above synchronously runs its own internal
// coverPanelLayout.Layout (Resize always runs its widget/container's
// layout synchronously in Fyne, confirmed directly against
// widget.BaseWidget.Resize/fyne.Container.Resize), so card.cover and
// card.titleBg already hold their real, final position/size by the time
// this reads them back -- not stale values from a previous frame.
type loadingLayout struct{}

func (loadingLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(0, 0)
}

func (loadingLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if size.Width <= 0 || size.Height <= 0 {
		return
	}
	bg, card, spinner := objects[0], objects[1].(*coverPanel), objects[2].(*widget.ProgressBarInfinite)

	bg.Move(fyne.NewPos(0, 0))
	bg.Resize(size)

	card.Move(fyne.NewPos(0, 0))
	card.Resize(size)

	spinnerWidth := loadingSpinnerMinWidth
	if w := card.cover.Size().Width; w > spinnerWidth {
		spinnerWidth = w
	}
	spinnerSize := fyne.NewSize(spinnerWidth, loadingSpinnerHeight)
	spinnerY := card.titleBg.Position().Y + card.titleBg.Size().Height + loadingSpinnerGap

	spinner.Resize(spinnerSize)
	spinner.Move(fyne.NewPos((size.Width-spinnerWidth)/2, spinnerY))
}
