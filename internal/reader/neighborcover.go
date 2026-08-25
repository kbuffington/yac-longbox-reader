// neighborCover is progressBar's small fixed-size cover thumbnail for
// the comic prevBtn/nextBtn would skip to -- shares coverPanel's
// placeholder/broken images and decode machinery (see coverpanel.go).
// Tapping it acts like tapping the corresponding skip button, with no
// hover feedback or other visible affordance marking it as tappable.
// Always starts hidden -- see SetBarsVisible.
package reader

import (
	"image"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"
)

// neighborCoverWidth/neighborCoverHeight are these thumbnails' fixed
// on-screen size -- smaller than internal/library/tile.go's own
// tileImageWidth/tileImageHeight (160x230), which looked oversized once
// actually flanking progressBar's much shorter scrubber.
const (
	neighborCoverWidth  float32 = 80
	neighborCoverHeight float32 = 115
)

type neighborCover struct {
	widget.BaseWidget
	image *canvas.Image
	// hasNeighbor is whether path was non-empty at construction --
	// SetBarsVisible(true) only actually shows the cover when this is
	// also true, so an edge comic with no neighbor to skip to stays
	// hidden even while the bars themselves are shown.
	hasNeighbor bool
	// onTap is set directly by progressBar to the matching skip button's
	// callback.
	onTap func()
}

// newNeighborCover builds a neighborCover, decoding path in the
// background (see loadCover) if it's non-empty. Always starts hidden --
// see SetBarsVisible.
func newNeighborCover(path string, dispatch func(func())) *neighborCover {
	return newNeighborCoverWithDecode(path, decodeCoverFile, dispatch)
}

// newNeighborCoverWithDecode is newNeighborCover's real constructor,
// taking decode explicitly so tests can inject a controllable fake --
// same dependency-injection shape as coverPanel's own
// newCoverPanelWithDecode.
func newNeighborCoverWithDecode(path string, decode func(string) (image.Image, error), dispatch func(func())) *neighborCover {
	c := &neighborCover{image: canvas.NewImageFromImage(coverPanelPlaceholder), hasNeighbor: path != ""}
	c.image.FillMode = canvas.ImageFillContain
	c.image.SetMinSize(fyne.NewSize(neighborCoverWidth, neighborCoverHeight))
	c.ExtendBaseWidget(c)
	c.Hide()

	if path == "" {
		return c
	}
	go func() {
		img, err := decode(path)
		dispatch(func() {
			if err != nil {
				c.setCoverBroken()
				return
			}
			c.setCoverImage(img)
		})
	}()
	return c
}

// SetBarsVisible shows or hides the cover in lockstep with progressBar's
// own show/hide cycle (see progressBar.SetCoversVisible, called from
// View.showBars/hideBars) -- shows only if visible is true AND there's
// an actual neighbor to display; otherwise hides regardless. Always
// applied immediately (never deferred to an animation's completion, the
// way View.hideBars defers topBar/progressBar's own Hide()): deferring
// this is exactly what let the cover flash visible during the slide-out
// before this method existed, since a cover overflowing above
// progressBar's own (much shorter) bounds stays onscreen even while
// progressBar is mid-slide toward its off-screen position.
func (c *neighborCover) SetBarsVisible(visible bool) {
	if visible && c.hasNeighbor {
		c.Show()
	} else {
		c.Hide()
	}
}

// setCoverImage displays img as the cover -- see coverPanelBroken's doc
// comment (coverpanel.go) for why Resource/File are always cleared
// rather than ever used to display a state.
func (c *neighborCover) setCoverImage(img image.Image) {
	c.image.Image = img
	c.image.Resource = nil
	c.image.File = ""
	c.image.Refresh()
}

// setCoverBroken shows the broken-cover placeholder -- called only for
// a decode failure (an empty path hides the widget entirely instead,
// see newNeighborCoverWithDecode).
func (c *neighborCover) setCoverBroken() {
	c.setCoverImage(coverPanelBroken)
}

func (c *neighborCover) Tapped(_ *fyne.PointEvent) {
	if c.onTap != nil {
		c.onTap()
	}
}

func (c *neighborCover) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(c.image)
}
