// Package reader's coverPanel is the "now reading" card shown centered
// over the page whenever topBar/progressBar are shown (see
// View.showBars/hideBars): the comic's cover thumbnail, with its title
// in a dark chip directly below it. Purely informational -- it carries
// no tap handling of its own, so a tap on it falls through to
// pageArea's existing tap-to-dismiss behavior via the dismissOverlay it
// renders on top of (see view.go's pageAreaTapped).
package reader

import (
	"image"
	"image/color"
	_ "image/jpeg" // YACReaderLibrary's pre-generated cover thumbnails are JPEGs
	_ "image/png"  // this package's test fixtures are PNGs
	"os"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const (
	// coverPanelMaxWidth caps the cover's bounding box width regardless
	// of window size.
	coverPanelMaxWidth float32 = 480
	// coverPanelWidthFraction is the maximum space allotted for the cover
	coverPanelWidthFraction  float32 = 0.6
	coverPanelHeightFraction float32 = 1.0 / 3.0
	// titleChipMaxWidthFraction is the title chip's own cap, independent
	// of the cover's width -- most titles are wider than the cover, and
	// that's fine (see the design doc's "Layout & sizing" section).
	titleChipMaxWidthFraction float32 = 0.9
	// coverPanelGap is the fixed space between the cover and the title
	// chip beneath it.
	coverPanelGap float32 = 16
	// coverPanelProbeSize is a generously large width/height used to
	// measure widget.Label's natural (unwrapped) size before deciding
	// whether it needs to be width-constrained -- see coverPanelLayout.
	coverPanelProbeSize float32 = 4000
)

// coverPanelPlaceholder is a solid grey image shown in the cover slot
// until the real cover has decoded -- same idea as
// internal/library/tile.go's coverPlaceholder, duplicated here rather
// than exported across the package boundary (internal/reader stays
// decoupled from internal/library, same reasoning as this package
// duplicating stripKnownExtension instead of importing it).
var coverPanelPlaceholder = newSolidImage(color.Gray{Y: 0xd8}, 16, 23)

// coverPanelBroken is shown in the cover slot when coverPath is empty or
// the decode fails. Deliberately a plain solid image rather than
// theme.BrokenImageIcon() set via canvas.Image's Resource field: once
// Resource (or File) is non-empty, Fyne's own rendering re-decodes it
// into the Image field on every paint pass (confirmed directly -- a
// vector icon set via Resource gets rasterized into Image the first
// time the widget is actually laid out, clobbering whatever Image held
// before), which breaks both containFitSize's "nil Image" sentinel and
// this codebase's own established "set Image directly, Resource/File
// stay empty" convention (see setCoverImage below, and
// internal/library/tile.go's setCoverImage doc comment for the same
// convention there). Keeping every cover state -- placeholder, broken,
// loaded -- as a plain Image value avoids that entirely.
var coverPanelBroken = newSolidImage(color.NRGBA{R: 0x99, G: 0x40, B: 0x40, A: 0xff}, 16, 23)

func newSolidImage(c color.Color, w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

type coverPanel struct {
	widget.BaseWidget
	cover   *canvas.Image
	titleBg *canvas.Rectangle
	title   *widget.Label
	content fyne.CanvasObject
}

// newCoverPanel builds a coverPanel showing title, decoding coverPath in
// the background (see loadCover). win is used only to read the true
// window height for coverPanelLayout's height calculation (see its doc
// comment) -- coverPanel never resizes or otherwise touches win itself.
// Starts visible -- newView's own trailing hideBars() call is what
// actually hides it, same as topBar/progressBar.
func newCoverPanel(title, coverPath string, win fyne.Window, dispatch func(func())) *coverPanel {
	return newCoverPanelWithDecode(title, coverPath, win, decodeCoverFile, dispatch)
}

// newCoverPanelWithDecode is newCoverPanel's real constructor, taking
// decode explicitly so tests can inject a controllable fake instead of
// touching real files -- same dependency-injection shape as
// internal/library's coverLoader.decode field.
func newCoverPanelWithDecode(title, coverPath string, win fyne.Window, decode func(path string) (image.Image, error), dispatch func(func())) *coverPanel {
	p := &coverPanel{
		cover:   canvas.NewImageFromImage(coverPanelPlaceholder),
		titleBg: canvas.NewRectangle(color.Black),
		title:   widget.NewLabel(title),
	}
	p.cover.FillMode = canvas.ImageFillContain
	// p.title.Wrapping is set dynamically by coverPanelLayout.Layout on
	// every layout pass (see its doc comment), not fixed here.

	raw := container.New(coverPanelLayout{win: win}, p.cover, p.titleBg, p.title)
	// overlayBarColors (progressbar.go) forces white text so the title
	// reads clearly against titleBg's black background -- canvas.Image
	// and canvas.Rectangle don't consult theme colors at all, so this
	// only ever affects p.title.
	p.content = container.NewThemeOverride(raw, overlayBarColors{theme.DefaultTheme()})
	p.ExtendBaseWidget(p)

	p.loadCover(coverPath, decode, dispatch)
	return p
}

// loadCover shows the broken-image state immediately for an empty path
// (no point starting a decode goroutine that can only fail), otherwise
// decodes off the UI goroutine and dispatches the result back -- same
// reasoning as internal/library's coverLoader, but without its worker
// pool/cache/dedup machinery: a Reader session loads exactly one cover,
// once, for as long as it's open.
func (p *coverPanel) loadCover(path string, decode func(string) (image.Image, error), dispatch func(func())) {
	if path == "" {
		p.setCoverBroken()
		return
	}
	go func() {
		img, err := decode(path)
		dispatch(func() {
			if err != nil {
				p.setCoverBroken()
				return
			}
			p.setCoverImage(img)
		})
	}()
}

// setCoverImage displays img as the cover -- see coverPanelBroken's doc
// comment for why Resource/File are always cleared rather than ever
// used to display a state.
func (p *coverPanel) setCoverImage(img image.Image) {
	p.cover.Image = img
	p.cover.Resource = nil
	p.cover.File = ""
	p.cover.Refresh()
	p.Refresh()
}

// setCoverBroken shows the broken-cover placeholder -- called for an
// empty coverPath or a decode failure.
func (p *coverPanel) setCoverBroken() {
	p.setCoverImage(coverPanelBroken)
}

func (p *coverPanel) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(p.content)
}

// decodeCoverFile opens and decodes an image file from disk -- the
// Reader's equivalent of internal/library/coverloader.go's decodeCover,
// minus that function's downscaling (a Reader session decodes its one
// cover exactly once, so the memory tradeoff that exists for a
// 200-entry grid cache doesn't apply here).
func decodeCoverFile(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	return img, nil
}

// coverPanelLayout centers a vertical "card" (cover image, then a fixed
// gap, then the title chip) within whatever width it's given -- see
// view.go's barsLayer wiring for what that width actually is (Border's
// center slot gets the full window width unreduced, since barsLayer's
// Border has no left/right children). Height is deliberately NOT taken
// from that same given size, though: Border's center slot height is
// window height minus topBar/progressBar's current heights, and
// coverPanelHeightFraction is meant to track the window's true height
// (so the cover's cap stays the same whether or not the bars happen to
// be showing, even though in practice the panel is never visible
// without them) -- win.Canvas().Size().Height is used for that instead.
type coverPanelLayout struct {
	win fyne.Window
}

// MinSize returns zero regardless of the card's natural content size,
// same reasoning as pagearea.go's pageSpreadLayout.MinSize: while the
// panel is shown, a non-zero MinSize here would impose an unwanted floor
// on barsLayer's own minimum size (a hidden child's MinSize isn't
// consulted at all, so this only matters while visible).
func (coverPanelLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(0, 0)
}

func (l coverPanelLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	cover := objects[0].(*canvas.Image)
	chipBg := objects[1].(*canvas.Rectangle)
	title := objects[2].(*widget.Label)

	// A degenerate (0-sized) Layout pass happens at construction time --
	// container.NewThemeOverride's own constructor calls Refresh() on its
	// wrapped content before this widget has ever been given real
	// dimensions. Nothing meaningful can be laid out yet, so skip it.
	if size.Width <= 0 || size.Height <= 0 {
		return
	}

	boxW := size.Width * coverPanelWidthFraction
	if boxW > coverPanelMaxWidth {
		boxW = coverPanelMaxWidth
	}
	boxH := l.win.Canvas().Size().Height * coverPanelHeightFraction
	coverSize := containFitSize(cover.Image, boxW, boxH)

	chipCapWidth := size.Width * titleChipMaxWidthFraction

	// Measure title's natural (unwrapped) width with Wrapping temporarily
	// off. This isn't optional bookkeeping: Fyne's RichText (which Label
	// renders through) only reports a real content-based MinSize().Width
	// when Wrapping is off -- with wrapping on, wrapped text can always
	// be squeezed into an arbitrarily narrow column one word at a time,
	// so MinSize().Width degenerates to just 2*theme.InnerPadding()
	// regardless of content (confirmed directly against Fyne's own
	// source, widget/richtext.go's textRenderer.calculateMin: the
	// content-width accumulation is inside an `if wrap == TextWrapOff`
	// guard). MinSize().Height has no such guard and stays meaningful
	// even with wrapping on, which is what the wrapped branch below
	// relies on. widget.Label's own RichText renderer insets its text by
	// theme.InnerPadding() on every side regardless of the box size it's
	// given (see internal/library/tile.go's titleStatusGap comment for
	// the same quirk), so both MinSize() results already include that
	// inset -- titleBg is sized to match exactly, with no additional
	// padding layered on top.
	title.Wrapping = fyne.TextWrapOff
	title.Resize(fyne.NewSize(coverPanelProbeSize, coverPanelProbeSize))
	natural := title.MinSize()

	var labelSize fyne.Size
	if natural.Width <= chipCapWidth {
		title.Resize(natural)
		labelSize = natural
	} else {
		title.Wrapping = fyne.TextWrapWord
		title.Resize(fyne.NewSize(chipCapWidth, coverPanelProbeSize))
		labelSize = fyne.NewSize(chipCapWidth, title.MinSize().Height)
		title.Resize(labelSize)
	}

	totalHeight := coverSize.Height + coverPanelGap + labelSize.Height
	top := (size.Height - totalHeight) / 2
	if top < 0 {
		top = 0
	}

	cover.Move(fyne.NewPos((size.Width-coverSize.Width)/2, top))
	cover.Resize(coverSize)

	chipPos := fyne.NewPos((size.Width-labelSize.Width)/2, top+coverSize.Height+coverPanelGap)
	chipBg.Move(chipPos)
	chipBg.Resize(labelSize)
	title.Move(chipPos)
}

// containFitSize returns the size an image with img's aspect ratio would
// render at, contain-fit within a maxW x maxH box (aspect preserved,
// never cropped) -- same math as pagearea.go's layoutFlushAgainstSeam,
// but centered rather than pushed to one edge, and taking the box
// dimensions directly rather than reading a canvas.Image's own current
// size. A nil img fills the box exactly, since there's no real aspect
// ratio to preserve -- coverPanel itself never actually passes nil here
// (see coverPanelBroken's doc comment), but this stays a defined,
// directly-testable behavior for a nil image in general.
func containFitSize(img image.Image, maxW, maxH float32) fyne.Size {
	if img == nil || maxW <= 0 || maxH <= 0 {
		return fyne.NewSize(maxW, maxH)
	}
	b := img.Bounds()
	imgW, imgH := float32(b.Dx()), float32(b.Dy())
	if imgW <= 0 || imgH <= 0 {
		return fyne.NewSize(maxW, maxH)
	}
	if scaledWidth := imgW * (maxH / imgH); scaledWidth <= maxW {
		return fyne.NewSize(scaledWidth, maxH)
	}
	return fyne.NewSize(maxW, imgH*(maxW/imgW))
}
