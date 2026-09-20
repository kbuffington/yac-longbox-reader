package library

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func TestTile_Tapped_InvokesCallback(t *testing.T) {
	tapped := false
	tl := newTile()
	tl.onTapped = func() { tapped = true }
	w := test.NewTempWindow(t, tl)
	w.Resize(fyne.NewSize(100, 100))

	test.Tap(tl)

	if !tapped {
		t.Error("Tapped callback was not invoked")
	}
}

func TestTile_TappedSecondary_InvokesCallback(t *testing.T) {
	var gotEvent *fyne.PointEvent
	tl := newTile()
	tl.onTappedSecondary = func(e *fyne.PointEvent) { gotEvent = e }
	w := test.NewTempWindow(t, tl)
	w.Resize(fyne.NewSize(100, 100))

	test.TapSecondary(tl)

	if gotEvent == nil {
		t.Error("TappedSecondary callback was not invoked")
	}
}

// TestTile_ImageHasExplicitMinSize is the regression test for a real bug:
// widget.GridWrap sizes every cell in the whole grid from the MinSize of
// the very first tile CreateItem() returns, measured once and reused for
// every cell (see tileImageWidth/tileImageHeight's doc comment). Without
// an explicit MinSize on the image, canvas.Image defaults to {1, 1},
// collapsing every cell in the grid to nearly nothing.
func TestTile_ImageHasExplicitMinSize(t *testing.T) {
	tl := newTile()
	min := tl.image.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("tile image MinSize() = %v, want an explicitly set size (got canvas.Image's un-set default of ~{1,1}) -- every grid cell will be this size", min)
	}
}

// TestTile_ImageUsesFastestScaleMode is the regression test for a real
// perf bug: canvas.Image's default ScaleMode (ImageScaleSmooth) makes
// Fyne's own internal painter re-run a CatmullRom (bicubic) resample on
// every single paint of every visible tile's cover -- confirmed via CPU
// profiling under keyboard-navigation load on a large folder, where this
// was the dominant cost by far, well above coverloader.go's own
// (one-time-per-cover) decode/scale. ImageScaleFastest defers to the GPU
// instead, avoiding that repeated CPU-side work.
func TestTile_ImageUsesFastestScaleMode(t *testing.T) {
	tl := newTile()
	if tl.image.ScaleMode != canvas.ImageScaleFastest {
		t.Errorf("image.ScaleMode = %v, want canvas.ImageScaleFastest", tl.image.ScaleMode)
	}
}

// TestTile_LabelWrapsAndTruncates confirms the label is configured to
// wrap (rather than growing the tile arbitrarily wide) and to truncate
// with an ellipsis (rather than growing the tile arbitrarily tall) --
// the two settings that, combined with the fixed-size wrapper around the
// label in newTile, cap a long title at tileLabelLines lines.
func TestTile_LabelWrapsAndTruncates(t *testing.T) {
	tl := newTile()
	if tl.label.Wrapping != fyne.TextWrapWord {
		t.Errorf("label.Wrapping = %v, want fyne.TextWrapWord", tl.label.Wrapping)
	}
	if tl.label.Truncation != fyne.TextTruncateEllipsis {
		t.Errorf("label.Truncation = %v, want fyne.TextTruncateEllipsis", tl.label.Truncation)
	}
}

// TestTile_LongTitleActuallyWrapsToTwoLines is the regression test for a
// real bug: setting Wrapping/Truncation fields correctly (as the test
// above confirms) is not sufficient on its own -- widget.Label reserves
// its own top+bottom inset (theme.InnerPadding()) inside whatever size
// it's given, so a label box sized to exactly lineHeight*tileLabelLines
// leaves only about one line of usable room once that inset is
// subtracted.
func TestTile_LongTitleActuallyWrapsToTwoLines(t *testing.T) {
	tl := newTile()
	w := test.NewTempWindow(t, tl)
	w.Resize(fyne.NewSize(400, 400))

	longTitle := "This Is A Very Long Comic Book Title That Should Definitely Wrap"
	tl.label.SetText(longTitle)
	tl.Resize(tl.MinSize())
	tl.Refresh()

	markup := test.RenderObjectToMarkup(tl)
	textNodes := strings.Count(markup, "<text ")
	if textNodes < 2 {
		t.Errorf("rendered markup has %d <text> node(s) for a title that needs wrapping, want >= 2 (one per line):\n%s", textNodes, markup)
	}
}

// tileTitleHeight returns a fresh tile's title label height after
// layout. Fresh tile each call: Resize no-ops when the target size
// already matches the current one, and tl.MinSize() is deliberately
// fixed regardless of title length (see titleStatusLayout).
func tileTitleHeight(t *testing.T, title string) float32 {
	t.Helper()
	tl := newTile()
	tl.label.SetText(title)
	w := test.NewTempWindow(t, tl)
	w.Resize(fyne.NewSize(400, 400))
	tl.Resize(tl.MinSize())
	return tl.label.Size().Height
}

// TestTile_TitleHeight_ShrinksForShortTitle is the regression test for a
// real complaint: the title box always reserved 2 lines' height even
// when the title only needed 1, leaving a gap above the status line.
func TestTile_TitleHeight_ShrinksForShortTitle(t *testing.T) {
	shortHeight := tileTitleHeight(t, "Hi")
	longHeight := tileTitleHeight(t, "This Is A Very Long Comic Book Title That Should Definitely Wrap")

	if shortHeight >= longHeight {
		t.Errorf("short-title label height = %v, want less than long-title (2-line) height %v", shortHeight, longHeight)
	}
}

// TestTile_MinSize_UnaffectedByTitleLength confirms grid cells stay
// uniform (widget.GridWrap sizes every cell from one measurement) even
// though the title/status split within that budget now varies.
func TestTile_MinSize_UnaffectedByTitleLength(t *testing.T) {
	short := newTile()
	short.label.SetText("Hi")

	long := newTile()
	long.label.SetText("This Is A Very Long Comic Book Title That Should Definitely Wrap")

	if short.MinSize() != long.MinSize() {
		t.Errorf("MinSize() differs by title length: short=%v long=%v, want equal", short.MinSize(), long.MinSize())
	}
}

// TestMutedTheme_Color_RedirectsDisabledToPlaceHolder is the regression
// test for a real complaint: theme.ColorNameDisabled (what
// widget.LowImportance uses) is deliberately very low contrast in both
// Fyne's built-in themes -- #e3e3e3 on light, #39393a on dark -- meant
// for inactive controls, not secondary-but-legible text. PlaceHolder's
// color (#888888 light / #b2b2b2 dark) is muted but still readable.
func TestMutedTheme_Color_RedirectsDisabledToPlaceHolder(t *testing.T) {
	base := theme.DefaultTheme()
	mt := mutedTheme{base}

	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		got := mt.Color(theme.ColorNameDisabled, variant)
		want := base.Color(theme.ColorNamePlaceHolder, variant)
		if got != want {
			t.Errorf("variant %v: Color(ColorNameDisabled) = %v, want %v (PlaceHolder's color)", variant, got, want)
		}
	}
}

// TestMutedTheme_Color_PassesThroughOtherNames confirms the override is
// scoped to exactly ColorNameDisabled -- every other color/size/font/icon
// lookup on the status label must still resolve normally.
func TestMutedTheme_Color_PassesThroughOtherNames(t *testing.T) {
	base := theme.DefaultTheme()
	mt := mutedTheme{base}

	got := mt.Color(theme.ColorNameForeground, theme.VariantLight)
	want := base.Color(theme.ColorNameForeground, theme.VariantLight)
	if got != want {
		t.Errorf("Color(ColorNameForeground) = %v, want unchanged %v", got, want)
	}
}

// TestMutedTheme_Size_RedirectsTextToStatusSize confirms the status
// label renders smaller than the title, same redirect-one-lookup shape
// as Color above, just for Size.
func TestMutedTheme_Size_RedirectsTextToStatusSize(t *testing.T) {
	base := theme.DefaultTheme()
	mt := mutedTheme{base}

	const want = 11.5 // matches mutedTheme.Size's own hardcoded value
	if got := mt.Size(theme.SizeNameText); got != want {
		t.Errorf("Size(SizeNameText) = %v, want %v", got, want)
	}
}

func TestMutedTheme_Size_PassesThroughOtherNames(t *testing.T) {
	base := theme.DefaultTheme()
	mt := mutedTheme{base}

	got := mt.Size(theme.SizeNamePadding)
	want := base.Size(theme.SizeNamePadding)
	if got != want {
		t.Errorf("Size(SizeNamePadding) = %v, want unchanged %v", got, want)
	}
}

// TestTitleTextSize_BetweenCaptionAndTextSize mirrors
// internal/settings/bookmarksdialog.go's rowTextSize -- an intermediate
// size, smaller than the theme's normal text size but more legible than
// full caption size (which the status line below the title uses).
func TestTitleTextSize_BetweenCaptionAndTextSize(t *testing.T) {
	base := theme.DefaultTheme()
	text := base.Size(theme.SizeNameText)
	caption := base.Size(theme.SizeNameCaptionText)

	got := titleTextSize()
	if got <= caption || got >= text {
		t.Errorf("titleTextSize() = %v, want strictly between caption (%v) and text (%v)", got, caption, text)
	}
}

// TestTile_StatusLabelIsLowImportance confirms the status line ("Read" /
// "Not read" / "Page N of M") uses widget.Label's built-in LowImportance
// styling -- Fyne renders that as theme.ColorNameDisabled, a dimmer,
// theme-aware color, rather than a hand-picked one that wouldn't adapt
// to light/dark theme changes. mutedTheme (see above) then redirects
// that specific lookup to a more legible color.
func TestTile_StatusLabelIsLowImportance(t *testing.T) {
	tl := newTile()
	if tl.statusLabel.Importance != widget.LowImportance {
		t.Errorf("statusLabel.Importance = %v, want widget.LowImportance", tl.statusLabel.Importance)
	}
}

// TestTile_StatusLabelDoesNotWrap locks in that the status line never
// wraps (it's always short: "Read", "Not read", or "Page N of M"), so
// its box can be sized to exactly one line, unlike the title's.
func TestTile_StatusLabelDoesNotWrap(t *testing.T) {
	tl := newTile()
	if tl.statusLabel.Wrapping != fyne.TextWrapOff {
		t.Errorf("statusLabel.Wrapping = %v, want fyne.TextWrapOff", tl.statusLabel.Wrapping)
	}
}

func TestTile_SetCoverPlaceholder_ShowsPlaceholderWithNoFileOrResource(t *testing.T) {
	tl := newTile()
	tl.setCoverPlaceholder()

	if tl.image.Image != coverPlaceholder {
		t.Error("setCoverPlaceholder() did not set image.Image to the shared placeholder")
	}
	if tl.image.File != "" || tl.image.Resource != nil {
		t.Errorf("setCoverPlaceholder() left File=%q Resource=%v, want both cleared", tl.image.File, tl.image.Resource)
	}
}

func TestTile_SetCoverImage_SetsImageAndClearsFileAndResource(t *testing.T) {
	tl := newTile()
	tl.image.File = "some/path.jpg"
	img := fakeCoverImage(42)

	tl.setCoverImage(img)

	if tl.image.Image != img {
		t.Error("setCoverImage() did not set image.Image to the given image")
	}
	if tl.image.File != "" || tl.image.Resource != nil {
		t.Errorf("setCoverImage() left File=%q Resource=%v, want both cleared", tl.image.File, tl.image.Resource)
	}
}

func TestTile_SetCoverBroken_ShowsBrokenImageIconWithNoFileOrImage(t *testing.T) {
	tl := newTile()
	tl.image.Image = fakeCoverImage(1)

	tl.setCoverBroken()

	// image.Image is deliberately not asserted here: canvas.Image.Refresh()
	// itself repopulates Image as a rendered cache of an SVG Resource (see
	// canvas/image.go's renderSVG branch) -- that's Fyne's own bookkeeping,
	// not something setCoverBroken controls or needs to prevent.
	if tl.image.Resource != theme.BrokenImageIcon() {
		t.Error("setCoverBroken() did not set image.Resource to theme.BrokenImageIcon()")
	}
	if tl.image.File != "" {
		t.Errorf("setCoverBroken() left File=%q, want cleared", tl.image.File)
	}
}

func TestTile_SetSelected_TogglesOutlineVisibility(t *testing.T) {
	tl := newTile()
	if !tl.selectionOutline.Hidden {
		t.Fatal("selectionOutline should start hidden")
	}

	tl.setSelected(true)
	if tl.selectionOutline.Hidden {
		t.Error("setSelected(true) did not show the outline")
	}

	tl.setSelected(false)
	if !tl.selectionOutline.Hidden {
		t.Error("setSelected(false) did not hide the outline")
	}
}

func TestTile_SetFolderStack_TogglesLayerVisibility(t *testing.T) {
	tl := newTile()
	if !tl.stackLayerBack.Hidden || !tl.stackLayerMid.Hidden {
		t.Fatal("stack layers should start hidden")
	}

	tl.setFolderStack(true)
	if tl.stackLayerBack.Hidden || tl.stackLayerMid.Hidden {
		t.Error("setFolderStack(true) did not show both stack layers")
	}

	tl.setFolderStack(false)
	if !tl.stackLayerBack.Hidden || !tl.stackLayerMid.Hidden {
		t.Error("setFolderStack(false) did not hide both stack layers")
	}
}

// TestTile_SetFolderStack_InsetsCoverImage confirms folderCoverLayout
// actually repositions/resizes the cover image when the stack layers
// toggle, not just the two rectangles: per the design doc, a folder
// tile's cover is inset by folderCoverInset on its top/left edges to
// reveal the stack behind it, while a comic tile's cover fills the
// whole box flush.
func TestTile_SetFolderStack_InsetsCoverImage(t *testing.T) {
	tl := newTile()
	tl.coverArea.Resize(fyne.NewSize(tileImageWidth, tileImageHeight))

	wantFlushSize := fyne.NewSize(tileImageWidth, tileImageHeight)
	if tl.image.Position() != (fyne.Position{}) || tl.image.Size() != wantFlushSize {
		t.Fatalf("cover image should start flush at (0,0) filling the whole box, got pos=%v size=%v", tl.image.Position(), tl.image.Size())
	}

	tl.setFolderStack(true)

	wantPos := fyne.NewPos(folderCoverInset, folderCoverInset)
	wantSize := fyne.NewSize(tileImageWidth-folderCoverInset, tileImageHeight-folderCoverInset)
	if tl.image.Position() != wantPos || tl.image.Size() != wantSize {
		t.Errorf("cover image pos=%v size=%v, want pos=%v size=%v (inset by folderCoverInset)", tl.image.Position(), tl.image.Size(), wantPos, wantSize)
	}

	tl.setFolderStack(false)
	if tl.image.Position() != (fyne.Position{}) || tl.image.Size() != wantFlushSize {
		t.Errorf("cover image pos=%v size=%v after setFolderStack(false), want flush at (0,0) filling the whole box again", tl.image.Position(), tl.image.Size())
	}
}

// TestFolderCoverLayout_BackAndMidGeometry tests folders back and mid drawing
// position and geometry.
func TestFolderCoverLayout_BackAndMidGeometry(t *testing.T) {
	tl := newTile()
	tl.coverArea.Resize(fyne.NewSize(tileImageWidth, tileImageHeight))

	wantSize := fyne.NewSize(tileImageWidth-folderStackAccentSize, tileImageHeight-folderStackAccentSize)
	if tl.stackLayerBack.Position() != (fyne.Position{}) || tl.stackLayerBack.Size() != wantSize {
		t.Errorf("stackLayerBack pos=%v size=%v, want pos=(0,0) size=%v", tl.stackLayerBack.Position(), tl.stackLayerBack.Size(), wantSize)
	}

	wantMidPos := fyne.NewPos(folderStackMidInset, folderStackMidInset)
	if tl.stackLayerMid.Position() != wantMidPos || tl.stackLayerMid.Size() != wantSize {
		t.Errorf("stackLayerMid pos=%v size=%v, want pos=%v size=%v", tl.stackLayerMid.Position(), tl.stackLayerMid.Size(), wantMidPos, wantSize)
	}
}

// TestTile_SetProgress_StartsHidden confirms a freshly built tile shows no
// progress strip at all -- the common case (folders, and comics that have
// never been opened) shouldn't need an explicit hide call before the first
// real render.
func TestTile_SetProgress_StartsHidden(t *testing.T) {
	tl := newTile()
	if !tl.progressTrack.Hidden || !tl.progressFill.Hidden {
		t.Fatal("progress bar should start hidden")
	}
}

// TestTile_SetProgress_ShowsProportionalFill confirms setProgress sizes the
// red fill to the given fraction of tileImageWidth and positions both the
// fill and its grey track flush against the cover's bottom edge.
func TestTile_SetProgress_ShowsProportionalFill(t *testing.T) {
	tl := newTile()
	tl.setProgress(0.25, true)

	if tl.progressTrack.Hidden || tl.progressFill.Hidden {
		t.Fatal("setProgress(0.25, true) should show both track and fill")
	}

	wantFillWidth := float32(0.25) * tileImageWidth
	if tl.progressFill.Size().Width != wantFillWidth {
		t.Errorf("progressFill width = %v, want %v (25%% of tileImageWidth)", tl.progressFill.Size().Width, wantFillWidth)
	}
	if tl.progressFill.Size().Height != progressBarHeight {
		t.Errorf("progressFill height = %v, want %v", tl.progressFill.Size().Height, float32(progressBarHeight))
	}

	wantY := float32(tileImageHeight)
	if tl.progressFill.Position().Y != wantY {
		t.Errorf("progressFill Y = %v, want %v (flush below the cover image, not overlapping it)", tl.progressFill.Position().Y, wantY)
	}
	if tl.progressTrack.Position().Y != wantY {
		t.Errorf("progressTrack Y = %v, want %v (flush below the cover image, not overlapping it)", tl.progressTrack.Position().Y, wantY)
	}
	if tl.progressTrack.Size().Width != float32(tileImageWidth) {
		t.Errorf("progressTrack width = %v, want %v (full tile width)", tl.progressTrack.Size().Width, float32(tileImageWidth))
	}
}

// TestTile_SetProgress_FullFraction_FillsEntireWidth confirms a fully-read
// comic's fill covers the entire track width, so no grey shows.
func TestTile_SetProgress_FullFraction_FillsEntireWidth(t *testing.T) {
	tl := newTile()
	tl.setProgress(1, true)

	if tl.progressFill.Size().Width != float32(tileImageWidth) {
		t.Errorf("progressFill width = %v, want %v (full width when fully read)", tl.progressFill.Size().Width, float32(tileImageWidth))
	}
}

// TestTile_SetProgress_ClampsOutOfRangeFraction guards against a caller
// bug (or a defensively-unclamped upstream value) producing a fill wider
// than the tile or a negative-width rectangle.
func TestTile_SetProgress_ClampsOutOfRangeFraction(t *testing.T) {
	tl := newTile()

	tl.setProgress(1.5, true)
	if tl.progressFill.Size().Width != float32(tileImageWidth) {
		t.Errorf("fraction 1.5: progressFill width = %v, want clamped to %v", tl.progressFill.Size().Width, float32(tileImageWidth))
	}

	tl.setProgress(-0.5, true)
	if tl.progressFill.Size().Width != 0 {
		t.Errorf("fraction -0.5: progressFill width = %v, want clamped to 0", tl.progressFill.Size().Width)
	}
}

// TestTile_SetProgress_HiddenWhenNotVisible confirms setProgress(_, false)
// re-hides a strip that a prior call had shown -- the recycled-tile case
// (see TestView_UpdateItem_RecycledFromComicToFolder_HidesProgressBar in
// view_test.go).
func TestTile_SetProgress_HiddenWhenNotVisible(t *testing.T) {
	tl := newTile()
	tl.setProgress(0.5, true)

	tl.setProgress(0, false)

	if !tl.progressTrack.Hidden || !tl.progressFill.Hidden {
		t.Error("setProgress(_, false) should hide both track and fill")
	}
}

// TestTile_SetProgress_ShadeStartsHidden confirms a freshly built tile
// shows no darkening shade over its cover -- same starting state as the
// progress bar itself.
func TestTile_SetProgress_ShadeStartsHidden(t *testing.T) {
	tl := newTile()
	if !tl.imageShade.Hidden {
		t.Fatal("image shade should start hidden")
	}
}

// TestTile_SetProgress_ShowsShade_WhenVisible confirms setProgress(_, true)
// shows a gradient spanning the bottom shadeHeightFraction of the cover
// image, full tile width, positioned flush against the image's bottom
// edge so it sits directly above the progress bar.
func TestTile_SetProgress_ShowsShade_WhenVisible(t *testing.T) {
	tl := newTile()
	tl.setProgress(0.5, true)

	if tl.imageShade.Hidden {
		t.Fatal("setProgress(_, true) should show the image shade")
	}

	wantHeight := float32(tileImageHeight) * shadeHeightFraction
	if tl.imageShade.Size().Height != wantHeight {
		t.Errorf("imageShade height = %v, want %v (%.0f%% of tileImageHeight)", tl.imageShade.Size().Height, wantHeight, shadeHeightFraction*100)
	}
	if tl.imageShade.Size().Width != float32(tileImageWidth) {
		t.Errorf("imageShade width = %v, want %v (full tile width)", tl.imageShade.Size().Width, float32(tileImageWidth))
	}

	wantY := float32(tileImageHeight) - wantHeight
	if tl.imageShade.Position().Y != wantY {
		t.Errorf("imageShade Y = %v, want %v (flush against the image's bottom edge)", tl.imageShade.Position().Y, wantY)
	}
}

// TestTile_SetProgress_HidesShade_WhenNotVisible confirms setProgress(_,
// false) re-hides a shade a prior call had shown -- the recycled-tile
// case, same as the progress bar itself.
func TestTile_SetProgress_HidesShade_WhenNotVisible(t *testing.T) {
	tl := newTile()
	tl.setProgress(0.5, true)

	tl.setProgress(0, false)

	if !tl.imageShade.Hidden {
		t.Error("setProgress(_, false) should hide the image shade")
	}
}

// TestCoverPlaceholder_MatchesTileCoverAspectRatio is the regression
// test for a real mistake caught during review: img.FillMode is
// ImageFillContain (preserves source aspect ratio), so a placeholder
// whose aspect ratio didn't match tileImageWidth:tileImageHeight would
// render letterboxed -- a grey rectangle with visible gaps, not a solid
// fill of the tile's whole cover box like the user asked for.
func TestTile_SetUnindexed_TogglesBorderStrokeStyle(t *testing.T) {
	tl := newTile()
	if tl.coverBorder.StrokeColor != folderCoverBorderColor {
		t.Fatalf("initial StrokeColor = %v, want folderCoverBorderColor", tl.coverBorder.StrokeColor)
	}
	tl.setUnindexed(true)
	if tl.coverBorder.StrokeColor != unindexedBorderColor || tl.coverBorder.StrokeWidth != unindexedBorderStrokeWidth {
		t.Errorf("after setUnindexed(true): StrokeColor=%v StrokeWidth=%v, want unindexed values", tl.coverBorder.StrokeColor, tl.coverBorder.StrokeWidth)
	}
	tl.setUnindexed(false)
	if tl.coverBorder.StrokeColor != folderCoverBorderColor {
		t.Errorf("after setUnindexed(false): StrokeColor = %v, want folderCoverBorderColor", tl.coverBorder.StrokeColor)
	}
}

func TestCoverPlaceholder_MatchesTileCoverAspectRatio(t *testing.T) {
	b := coverPlaceholder.Bounds()
	want := float64(tileImageWidth) / float64(tileImageHeight)
	got := float64(b.Dx()) / float64(b.Dy())
	const tolerance = 0.01
	if diff := want - got; diff > tolerance || diff < -tolerance {
		t.Errorf("coverPlaceholder aspect ratio = %.4f, want %.4f (tileImageWidth/tileImageHeight)", got, want)
	}
}
