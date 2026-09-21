package library

import (
	"image"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// tilePadding is the space reserved around each tile's image+label, on
// all four sides -- gives adjacent grid cells visual breathing room
// instead of touching edge to edge.
const tilePadding = 11

// selectionOutlineWidth is the stroke width of the border drawn around
// the tile currently holding the keyboard/mouse selection cursor (see
// View.selected) -- a thin outline rather than widget.GridWrap's own
// default filled-background selection style (suppressed via
// gridThemeOverride -- see view.go), which read as too heavy against a
// whole cover tile.
const selectionOutlineWidth = 1

// folderCoverInset/folderStackMidInset are the top/left insets (in px)
// of a folder tile's cover image and middle stack layer respectively,
// within the tile's fixed tileImageWidth x tileImageHeight image box --
// see folderCoverLayout. Named for which layer each applies to, not a
// relative "outer/inner depth," so the numbers don't read backwards
// from what's intuitive.
//
// folderStackAccentSize bounds back/mid to a small square footprint
// anchored at the top-left corner (0,0), rather than each spanning the
// tile's full remaining width/height. This second part matters: an
// on-screen render with back/mid sized to nearly the whole tile (their
// only inset being folderStackMidInset/0 on top-left, flush everywhere
// else) put a visible band along the *entire* top edge and the *entire*
// left edge -- reaching all the way into the top-right and bottom-left
// corners, confirmed by comparing zoomed crops of the left vs. right
// edges of a real rendered tile. Axis-aligned rectangles that are
// merely inset on 2 sides can't avoid this: the exposed sliver where
// one rectangle doesn't cover another always runs the *full* length of
// the shared edge, not just near one corner. Capping back/mid to a
// small square (rather than a near-tile-sized rectangle) is what
// actually confines the peek to just the corner region.
const (
	folderCoverInset      = 10
	folderStackMidInset   = 5
	folderStackAccentSize = 10
)

// folderStackMidFillColor/folderStackMidStrokeColor and
// folderStackBackFillColor/folderStackBackStrokeColor are fixed neutral
// colors for a folder tile's two stack layers -- deliberately not
// theme-driven and not sampled from the cover itself (design decision:
// simplicity over polish for this pass). The two layers use distinct
// shades (back darker/more muted than mid) rather than one shared
// color: sharing a single color made the two layers only distinguishable
// by a 1px stroke line, which read as a single frame rather than two
// separate "issues" stacked behind the cover. Tunable.
var (
	folderStackBackFillColor   = color.NRGBA{R: 0xc5, G: 0xc7, B: 0xc8, A: 0xff}
	folderStackBackStrokeColor = color.NRGBA{R: 0x7c, G: 0x6f, B: 0x58, A: 0xff}
	folderStackMidFillColor    = color.NRGBA{R: 0xe5, G: 0xe5, B: 0xe7, A: 0xff}
	folderStackMidStrokeColor  = color.NRGBA{R: 0x4f, G: 0x4f, B: 0x4f, A: 0xff}
	folderCoverBorderColor     = color.NRGBA{R: 0x7f, G: 0x7f, B: 0x7f, A: 0xbf}
)

// unindexedBorderColor is the accent color for a tile representing
// something found on disk that library.ydb hasn't indexed yet --
// distinctly different from folderCoverBorderColor's neutral grey so it
// reads as "provisional" at a glance. A dashed outline was considered and
// rejected: canvas.Rectangle (Fyne v2.8.0) has no stroke-style/dash-
// pattern property, only StrokeColor/StrokeWidth -- see the design doc.
var unindexedBorderColor = color.NRGBA{R: 0xd9, G: 0x8a, B: 0x1f, A: 0xff}

const (
	// coverBorderStrokeWidth is coverBorder's normal (non-unindexed)
	// stroke width, shared between newTile's initial value and
	// setUnindexed's revert-to-normal branch so they can't drift apart.
	coverBorderStrokeWidth     = 1
	unindexedBorderStrokeWidth = 2
)

const folderStackStrokeWidth = 1

// progressBarHeight is the thin read-progress strip's fixed height in px,
// drawn flush against a comic tile's bottom cover edge once it has any
// progress to show -- see tile.setProgress.
const progressBarHeight = 3

// progressBarTrackColor/progressBarFillColor are the progress strip's
// unfilled (light grey) and filled (red) colors. progressBarFillColor
// matches internal/reader's progressBarRed -- the Reader's own
// bottom-of-screen page scrubber -- so the color reads as an intentional
// echo of that same "reading progress" red rather than a coincidence.
var (
	progressBarTrackColor = color.NRGBA{R: 0xd0, G: 0xd0, B: 0xd0, A: 0xcf}
	// progressBarFillColor  = color.NRGBA{R: 0xc6, G: 0x28, B: 0x28, A: 0xff}
	// progressBarFillColor  = color.NRGBA{R: 0x7f, G: 0x1a, B: 0x1b, A: 0xff}
	progressBarFillColor = color.NRGBA{R: 0xbe, G: 0x0e, B: 0x14, A: 0xff}
)

// shadeHeightFraction is how much of the cover image's bottom, as a
// fraction of tileImageHeight, the darkening gradient (imageShade) covers.
const shadeHeightFraction = 0.13

var shadeColor = color.NRGBA{A: 0x60}

// folderCoverLayout arranges a folder tile's three stacked layers --
// back stack rectangle, middle stack rectangle, cover image, passed to
// container.New in exactly that order -- within a fixed
// tileImageWidth x tileImageHeight box. The cover is flush on the
// bottom/right edges, inset by folderCoverInset on top/left when the
// stack is visible (0 -- flush, filling the whole box like a comic
// tile's cover -- when it's not).
// MinSize is hardcoded rather than computed from children, so toggling
// the stack layers' visibility never changes the composite's own
// reported size -- widget.GridWrap fixes every grid cell's size from
// this tile's measured MinSize() once (see tileImageWidth's doc
// comment), and Fyne's stock padding layouts (used elsewhere in this
// file) grow their container's MinSize by the padding amount instead of
// insetting content within a fixed one, which would be wrong here.
type folderCoverLayout struct{}

func (folderCoverLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(tileImageWidth, tileImageHeight)
}

func (folderCoverLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	back, mid, cover, coverBorder := objects[0], objects[1], objects[2], objects[3]

	back.Move(fyne.NewPos(0, 0))
	back.Resize(fyne.NewSize(size.Width-folderStackAccentSize, size.Height-folderStackAccentSize))

	mid.Move(fyne.NewPos(folderStackMidInset, folderStackMidInset))
	mid.Resize(fyne.NewSize(size.Width-folderStackAccentSize, size.Height-folderStackAccentSize))

	if back.Visible() {
		cover.Move(fyne.NewPos(folderCoverInset, folderCoverInset))
		cover.Resize(fyne.NewSize(size.Width-folderCoverInset, size.Height-folderCoverInset))
		coverBorder.Move(fyne.NewPos(folderCoverInset, folderCoverInset))
		coverBorder.Resize(fyne.NewSize(size.Width-folderCoverInset, size.Height-folderCoverInset))
	} else {
		cover.Move(fyne.NewPos(0, 0))
		cover.Resize(size)
		coverBorder.Move(fyne.NewPos(0, 0))
		coverBorder.Resize(size)
	}
}

// tileImageWidth/tileImageHeight set every grid cell's size (roughly a
// comic-cover aspect ratio). widget.GridWrap measures its per-cell size
// exactly once, from the MinSize() of the very first item CreateItem()
// returns (see widget.GridWrap's source -- it caches that as itemMin and
// reuses it for every cell, never re-measuring per item), so this has to
// be set on the template tile itself, in newTile, not on however a
// specific tile ends up populated later in updateItem. Without an
// explicit size here, canvas.Image.MinSize() defaults to {1, 1}.
const (
	tileImageWidth  = 160
	tileImageHeight = 230
)

// tileLabelLines caps how many lines of text a tile's title shows before
// truncating with an ellipsis. Every cell in the grid shares one size
// (see tileImageWidth's doc comment), so an uncapped label would grow
// every cell in the grid to fit whatever the single longest title needs.
const tileLabelLines = 2

// mutedTheme redirects widget.LowImportance's color lookup
// (theme.ColorNameDisabled) to theme.ColorNamePlaceHolder instead.
// ColorNameDisabled is deliberately very low contrast in both of Fyne's
// built-in themes (#e3e3e3 on light, #39393a on dark) -- meant for
// inactive controls, not secondary-but-still-legible text like the
// status line. PlaceHolder's color (#888888 light / #b2b2b2 dark) is
// still visibly muted but stays readable. Also redirects the text size
// to the wrapped theme's caption size, smaller than the title.
// Delegates every other color/size/font/icon lookup unchanged, same
// pattern as gridThemeOverride in view.go.
type mutedTheme struct {
	fyne.Theme
}

func (m mutedTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	if name == theme.ColorNameDisabled {
		return m.Theme.Color(theme.ColorNamePlaceHolder, variant)
	}
	return m.Theme.Color(name, variant)
}

// also used for status text
func (m mutedTheme) Size(name fyne.ThemeSizeName) float32 {
	if name == theme.SizeNameText {
		// return m.Theme.Size(theme.SizeNameCaptionText)
		return 11.5
	}
	return m.Theme.Size(name)
}

// titleTextSize is the tile title's font size
func titleTextSize() float32 {
	// base := theme.DefaultTheme()
	// return (base.Size(theme.SizeNameText) + base.Size(theme.SizeNameCaptionText)) / 2
	return 13
}

// titleStatusLayout puts the status line right below the title's actual
// height (1 line or tileLabelLines) instead of always reserving
// tileLabelLines' worth of space. MinSize stays fixed regardless of
// title length, same reasoning as folderCoverLayout: widget.GridWrap
// sizes every grid cell from one measurement (see tileImageWidth's doc
// comment).
//
// Layout decides 1 line vs. tileLabelLines by directly comparing the
// title's own unwrapped fyne.MeasureText width against size.Width,
// rather than asking a second scratch *widget.Label to report its own
// wrapped MinSize. That's a deliberate simplification, not a loss of
// accuracy: tileLabelLines is capped at 2, so "does the whole title fit
// on one line" is the only distinction that ever matters, and
// fyne.MeasureText is the exact primitive Fyne's own RichText word-wrap
// uses internally (widget/richtext.go's lineBounds) to make that same
// call, so this reaches an identical 1-vs-more-than-1 answer without a
// second widget at all -- and, unlike an earlier version of this that
// used one, it measures at titleTextSize() exactly, matching the real
// title label's rendered size pixel-for-pixel.
//
// Layout moves/widens both label and status by InnerPadding() on each
// side, past size.Width, to cancel out widget.Label's own left+right
// InnerPadding() inset -- otherwise the *visible* text sits InnerPadding
// in from a comic tile's flush cover edges (a folder tile's inset,
// stacked cover happens to come close to InnerPadding too, so this was
// easy to miss there). This deliberately targets tileImageWidth -- a
// single, flush comic cover's own width -- not whatever a specific
// tile's cover is actually inset to (see folderCoverLayout): title and
// status should line up with a comic's cover, the same for every tile,
// whether that tile's own cover happens to be flush or (for a folder
// with a stack showing) inset.
type titleStatusLayout struct {
	oneLineHeight, maxTitleHeight, statusHeight, gap float32
}

func (l titleStatusLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(tileImageWidth, l.maxTitleHeight+l.gap+l.statusHeight)
}

func (l titleStatusLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	label, status := objects[0].(*widget.Label), objects[1]
	inset := theme.InnerPadding()

	titleHeight := l.oneLineHeight
	textWidth := fyne.MeasureText(label.Text, titleTextSize(), fyne.TextStyle{}).Width
	if textWidth > size.Width {
		titleHeight = l.maxTitleHeight
	}
	label.Move(fyne.NewPos(-inset, 0))
	label.Resize(fyne.NewSize(size.Width+inset*2, titleHeight))

	status.Move(fyne.NewPos(-inset, titleHeight+l.gap))
	status.Resize(fyne.NewSize(size.Width+inset*2, l.statusHeight))
}

// tile is one grid cell: an image (folder icon or cover), a title label,
// and a status label underneath ("Read" / "Not read" / "Page N of M"),
// responding to primary taps (open) and secondary taps (context menu).
// image/label/statusLabel are named fields set directly rather than
// reached into via a generic content container's Objects slice, since
// container layouts don't guarantee a stable Objects ordering to index
// into blindly. content is built once in newTile (not per CreateRenderer
// call) since it depends on a theme text-size measurement that only
// needs computing once per tile.
type tile struct {
	widget.BaseWidget
	image             *canvas.Image
	label             *widget.Label
	statusLabel       *widget.Label
	content           fyne.CanvasObject
	selectionOutline  *canvas.Rectangle
	selected          bool
	stackLayerBack    *canvas.Rectangle
	stackLayerMid     *canvas.Rectangle
	coverArea         *fyne.Container
	onTapped          func()
	onTappedSecondary func(*fyne.PointEvent)

	// progressTrack/progressFill are the thin read-progress strip along
	// the cover's bottom edge (see setProgress). progressVisible/
	// progressFraction mirror the last state setProgress applied, so
	// repeated calls with unchanged state (widget.GridWrap re-invokes
	// UpdateItem on every visible tile for any selection change -- see
	// updateItem's own doc comment) are cheap no-ops, same guard shape as
	// setSelected/setFolderStack.
	progressTrack    *canvas.Rectangle
	progressFill     *canvas.Rectangle
	progressVisible  bool
	progressFraction float64

	// imageShade is a subtle top-to-bottom darkening gradient over the
	// cover image's bottom shadeHeightFraction, shown/hidden together
	// with the progress bar so the bar is easier to read.
	imageShade *canvas.LinearGradient

	// coverHash is the hash of the comic this tile is currently trying
	// to show a cover for. widget.GridWrap recycles tile instances as
	// the grid scrolls (see gridwrap.go's item pool), so a cover decode
	// requested for one comic can still be in flight after the same
	// *tile got reassigned to a different comic; setCoverImage's caller
	// checks this against the hash a completed decode was requested
	// for, so that stale result is dropped instead of overwriting the
	// wrong tile's cover.
	coverHash string

	// coverBorder/unindexed back setUnindexed's distinguishing "not
	// indexed yet" treatment -- a wider, distinctly-colored border stroke
	// on a tile representing something found on disk that library.ydb
	// hasn't indexed yet.
	coverBorder *canvas.Rectangle
	unindexed   bool
}

func newTile() *tile {
	img := canvas.NewImageFromResource(theme.FolderIcon())
	img.FillMode = canvas.ImageFillOriginal
	img.SetMinSize(fyne.NewSize(tileImageWidth, tileImageHeight))
	img.ScaleMode = canvas.ImageScaleFastest

	label := widget.NewLabel("")
	label.Wrapping = fyne.TextWrapWord
	label.Truncation = fyne.TextTruncateEllipsis

	statusLabel := widget.NewLabel("")
	statusLabel.Importance = widget.LowImportance

	mutedStatus := container.NewThemeOverride(statusLabel, mutedTheme{theme.DefaultTheme()})

	base := theme.DefaultTheme()
	lineHeight := fyne.MeasureText("Ag", titleTextSize(), fyne.TextStyle{}).Height
	statusLineHeight := fyne.MeasureText("Ag", base.Size(theme.SizeNameCaptionText), fyne.TextStyle{}).Height
	// lineSpacing is safety margin, confirmed necessary the hard way: with
	// none, this hand-computed height sits exactly on the knife's edge of
	// RichText's own internal row-height check (widget/richtext.go's
	// updateRowBounds), and a Truncation-enabled label (like label below)
	// panics on bounds[-1] the instant its own measurement comes out even
	// a hair taller than this estimate -- reproduced by SetText-ing a
	// single-line title's label straight to a long, wrapping one.
	lineSpacing := base.Size(theme.SizeNameLineSpacing)
	oneLineHeight := lineHeight + lineSpacing + theme.InnerPadding()*2
	maxTitleHeight := lineHeight*tileLabelLines + lineSpacing + theme.InnerPadding()*2
	statusHeight := statusLineHeight + theme.InnerPadding()
	// Negative, not 0: widget.Label insets its text by InnerPadding() on
	// every side regardless of box size, so 0 gap still leaves
	// 2*InnerPadding() of dead space between title and status.
	titleStatusGap := -(theme.InnerPadding() * 1.8)
	labelBox := container.New(titleStatusLayout{oneLineHeight: oneLineHeight, maxTitleHeight: maxTitleHeight, statusHeight: statusHeight, gap: titleStatusGap}, label, mutedStatus)

	stackLayerBack := canvas.NewRectangle(folderStackBackFillColor)
	stackLayerBack.StrokeColor = folderStackBackStrokeColor
	stackLayerBack.StrokeWidth = folderStackStrokeWidth
	stackLayerBack.TopLeftCornerRadius = 3
	stackLayerBack.Hide()

	stackLayerMid := canvas.NewRectangle(folderStackMidFillColor)
	stackLayerMid.StrokeColor = folderStackMidStrokeColor
	stackLayerMid.StrokeWidth = folderStackStrokeWidth
	stackLayerMid.TopLeftCornerRadius = 3
	stackLayerMid.Hide()

	coverBorder := canvas.NewRectangle(color.Transparent)
	coverBorder.StrokeWidth = coverBorderStrokeWidth
	coverBorder.StrokeColor = folderCoverBorderColor
	// coverBorder.Hide()

	// progressTrack/progressFill are positioned with fixed pixel math
	// here, not through folderCoverLayout (which only knows about the 4
	// objects preceding these two): a comic tile's cover always flush-
	// fills the tileImageWidth x tileImageHeight box (folder stack always
	// hidden for comics -- see setFolderStack), and that box's size is
	// fixed once by widget.GridWrap's first measurement, so this geometry
	// never needs to be recomputed on a later resize.
	progressTrack := canvas.NewRectangle(progressBarTrackColor)
	progressTrack.Move(fyne.NewPos(0, tileImageHeight))
	progressTrack.Resize(fyne.NewSize(tileImageWidth, progressBarHeight))
	progressTrack.Hide()

	progressFill := canvas.NewRectangle(progressBarFillColor)
	progressFill.Move(fyne.NewPos(0, tileImageHeight))
	progressFill.Resize(fyne.NewSize(0, progressBarHeight))
	progressFill.Hide()

	shadeHeight := float32(tileImageHeight) * shadeHeightFraction
	imageShade := canvas.NewVerticalGradient(color.Transparent, shadeColor)
	imageShade.Move(fyne.NewPos(0, float32(tileImageHeight)-shadeHeight))
	imageShade.Resize(fyne.NewSize(tileImageWidth, shadeHeight))
	imageShade.Hide()

	coverArea := container.New(folderCoverLayout{}, stackLayerBack, stackLayerMid, img, coverBorder, imageShade, progressTrack, progressFill)

	border := container.NewBorder(nil, labelBox, nil, nil, coverArea)
	padded := container.New(layout.NewCustomPaddedLayout(tilePadding, tilePadding, tilePadding, tilePadding), border)

	selectionOutline := canvas.NewRectangle(color.Transparent)
	selectionOutline.StrokeColor = theme.Color(theme.ColorNamePrimary)
	selectionOutline.StrokeWidth = selectionOutlineWidth
	selectionOutline.Hide()

	t := &tile{
		image: img, label: label, statusLabel: statusLabel,
		content:          container.NewStack(padded, selectionOutline),
		selectionOutline: selectionOutline,
		stackLayerBack:   stackLayerBack,
		stackLayerMid:    stackLayerMid,
		coverArea:        coverArea,
		coverBorder:      coverBorder,
		progressTrack:    progressTrack,
		progressFill:     progressFill,
		imageShade:       imageShade,
	}
	t.ExtendBaseWidget(t)
	return t
}

// setSelected shows or hides the tile's selection outline -- called from
// View.updateItem, on every visible tile, on every selection-cursor
// move (widget.GridWrap's Refresh/Select/UnselectAll all re-invoke
// UpdateItem for every currently visible item, not just the ones whose
// selection changed -- see updateItem's own doc comment). A no-op when
// selected already matches the tile's current state, so the (cheap but
// nonzero) outline Refresh only actually happens for the one or two
// tiles whose highlight is genuinely changing, not all of them.
func (t *tile) setSelected(selected bool) {
	if t.selected == selected {
		return
	}
	t.selected = selected
	if selected {
		t.selectionOutline.StrokeColor = theme.Color(theme.ColorNamePrimary)
		t.selectionOutline.Show()
	} else {
		t.selectionOutline.Hide()
	}
	t.selectionOutline.Refresh()
}

// setFolderStack shows or hides the two "stack of comics" layers behind
// t's cover image, and (via folderCoverLayout, triggered by refreshing
// coverArea) repositions the cover image itself between flush-fills-
// the-box (comic tile, or a folder with no cover) and inset-to-reveal-
// the-stack (folder tile with a cover) -- see the design doc's Visual
// design section. No-op if the tile's current state already matches,
// same guard shape as setSelected.
func (t *tile) setFolderStack(show bool) {
	if !t.stackLayerBack.Hidden == show {
		return
	}
	if show {
		t.stackLayerBack.Show()
		t.stackLayerMid.Show()
		// t.image.FillMode = canvas.ImageFillStretch
	} else {
		t.stackLayerBack.Hide()
		t.stackLayerMid.Hide()
		// t.image.FillMode = canvas.ImageFillContain
	}
	t.coverArea.Refresh()
}

// setUnindexed shows or hides the tile's distinguishing "not indexed yet"
// border treatment -- a wider, distinctly-colored coverBorder stroke
// instead of the default thin neutral one. No-op if the tile's current
// state already matches, same guard shape as setSelected/setFolderStack.
func (t *tile) setUnindexed(unindexed bool) {
	if t.unindexed == unindexed {
		return
	}
	t.unindexed = unindexed
	if unindexed {
		t.coverBorder.StrokeColor = unindexedBorderColor
		t.coverBorder.StrokeWidth = unindexedBorderStrokeWidth
	} else {
		t.coverBorder.StrokeColor = folderCoverBorderColor
		t.coverBorder.StrokeWidth = coverBorderStrokeWidth
	}
	t.coverBorder.Refresh()
}

// setProgress shows or updates the thin read-progress strip along the
// tile's cover bottom edge, plus the darkening imageShade gradient right
// above it: both hidden entirely when visible is false (a folder with
// nothing complete yet, or a comic that's never been opened), otherwise
// a red fill over a light-grey track, the fill's width proportional to
// read progress.
func (t *tile) setProgress(fraction float64, visible bool) {
	if visible {
		if fraction < 0 {
			fraction = 0
		} else if fraction > 1 {
			fraction = 1
		}
	} else {
		fraction = 0
	}
	if t.progressVisible == visible && t.progressFraction == fraction {
		return
	}
	t.progressVisible = visible
	t.progressFraction = fraction

	if !visible {
		t.progressTrack.Hide()
		t.progressFill.Hide()
		t.imageShade.Hide()
	} else {
		t.progressFill.Resize(fyne.NewSize(float32(fraction)*tileImageWidth, progressBarHeight))
		t.progressTrack.Show()
		t.progressFill.Show()
		t.imageShade.Show()
	}
	t.progressTrack.Refresh()
	t.progressFill.Refresh()
	t.imageShade.Refresh()
}

func (t *tile) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(t.content)
}

// coverPlaceholder is a solid grey image shown in place of a tile's
// real cover while that cover is still decoding on a background worker
// (see coverloader.go). It's sized to the same aspect ratio as
// tileImageWidth:tileImageHeight -- img.FillMode is ImageFillContain,
// which preserves source aspect ratio, so a mismatched placeholder
// aspect would letterbox instead of filling the tile's whole cover box.
var coverPlaceholder = newSolidImage(color.Gray{Y: 0xd8}, 16, 23)

func newSolidImage(c color.Color, w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

// setCoverImage displays img as this tile's cover. Setting File/Resource
// to empty is what makes this cheap to call from an already-decoded
// image.Image: canvas.Image.Refresh() only re-reads and re-decodes from
// disk when File or Resource is set (see canvas/image.go) -- with both
// empty and Image already populated, it just recomputes aspect from the
// image's existing bounds.
func (t *tile) setCoverImage(img image.Image) {
	t.image.Image = img
	t.image.Resource = nil
	t.image.File = ""
	t.image.Refresh()
	t.Refresh()
}

// setCoverPlaceholder shows the grey placeholder while the real cover
// decodes in the background.
func (t *tile) setCoverPlaceholder() {
	t.setCoverImage(coverPlaceholder)
}

// setCoverBroken shows Fyne's broken-image icon, for a cover file that's
// missing or failed to decode.
func (t *tile) setCoverBroken() {
	t.image.Resource = theme.BrokenImageIcon()
	t.image.Image = nil
	t.image.File = ""
	t.image.Refresh()
	t.Refresh()
}

func (t *tile) Tapped(*fyne.PointEvent) {
	if t.onTapped != nil {
		t.onTapped()
	}
}

func (t *tile) TappedSecondary(e *fyne.PointEvent) {
	if t.onTappedSecondary != nil {
		t.onTappedSecondary(e)
	}
}
