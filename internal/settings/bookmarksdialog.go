package settings

import (
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/config"
	"longbox-reader/internal/firstrun"
)

// BookmarksDialog is the handle ShowBookmarks returns.
type BookmarksDialog struct {
	win      fyne.Window
	onRemove func(config.Bookmark)

	dialog        *dialog.CustomDialog
	listContainer *fyne.Container
	closeBtn      *widget.Button

	libraries []config.LibraryConfig // for resolving each bookmark's display name
	bookmarks []config.Bookmark      // staged; local copy, mutated by Delete
}

// ShowBookmarks builds and displays a modal dialog (over win, itself
// shown over the Settings dialog) listing every bookmark -- one row per
// entry, labeled "<library name> > <last path segment>" (see
// bookmarkLabel), each with an X button to remove it. Removal is
// immediate: tapping a row's X removes it from this dialog's own list
// and calls onRemove right away, with no separate Save step -- there's
// nothing else here to stage (matches internal/library's toolbar
// bookmark toggle, which applies immediately too). libraries resolves
// each bookmark's LibraryDir to a display name; a bookmark whose library
// no longer exists (deleted since the bookmark was saved) falls back to
// showing its raw LibraryDir instead of a blank name.
func ShowBookmarks(win fyne.Window, libraries []config.LibraryConfig, bookmarks []config.Bookmark, onRemove func(config.Bookmark)) *BookmarksDialog {
	d := &BookmarksDialog{
		win:       win,
		onRemove:  onRemove,
		libraries: libraries,
		bookmarks: append([]config.Bookmark(nil), bookmarks...),
	}

	d.listContainer = container.NewVBox()
	d.refreshList()

	d.closeBtn = widget.NewButton("Close", func() {
		d.dialog.Hide()
	})

	// A bare container.NewVBox() passed directly as dialog content
	// rendered as an empty rectangle in manual testing -- content, title,
	// and Close button all correctly present in the widget tree (per this
	// package's own tests) but nothing actually painted. Wrapping it in a
	// Scroll with an explicit MinSize gives the dialog's layout an
	// unambiguous size to lay out against instead of depending on
	// listContainer's own (apparently not-yet-settled-at-this-point)
	// MinSize -- also better UX for a long bookmark list regardless.
	scroll := container.NewVScroll(d.listContainer)
	scroll.SetMinSize(fyne.NewSize(360, 200))

	d.dialog = dialog.NewCustomWithoutButtons("Bookmarks", scroll, win)
	d.dialog.SetButtons([]fyne.CanvasObject{d.closeBtn})
	d.dialog.Show()

	return d
}

// refreshList rebuilds listContainer's rows from d.bookmarks, or a
// single placeholder label if it's empty.
func (d *BookmarksDialog) refreshList() {
	d.listContainer.RemoveAll()
	if len(d.bookmarks) == 0 {
		d.listContainer.Add(widget.NewLabel("No bookmarks yet."))
		d.listContainer.Refresh()
		return
	}
	for _, b := range d.bookmarks {
		b := b
		row := newBookmarkRow(d.win, bookmarkLabel(d.libraries, b), bookmarkFullPath(d.libraries, b), func() { d.removeBookmark(b) })
		d.listContainer.Add(row)
	}
	d.listContainer.Refresh()
}

// removeBookmark drops b from d.bookmarks, refreshes the list, and
// reports the removal via onRemove.
func (d *BookmarksDialog) removeBookmark(b config.Bookmark) {
	for i, existing := range d.bookmarks {
		if existing == b {
			d.bookmarks = append(d.bookmarks[:i], d.bookmarks[i+1:]...)
			break
		}
	}
	d.refreshList()
	d.onRemove(b)
}

// bookmarkLabel formats b for display: "<library name> > <last path
// segment>" -- the same separator style the breadcrumb row itself uses
// between folder levels, matching internal/library's identical switcher-
// popup convention exactly (duplicated rather than exported across the
// package boundary, same precedent as toggleSwitch). name falls back to
// b.LibraryDir itself if no entry in libraries matches it.
func bookmarkLabel(libraries []config.LibraryConfig, b config.Bookmark) string {
	name := b.LibraryDir
	for _, lib := range libraries {
		if lib.Dir == b.LibraryDir {
			name = lib.Name
			break
		}
	}
	return name + " > " + lastPathSegment(b.Path)
}

// bookmarkFullPath returns b's real filesystem path, e.g.
// "F:\Comics\Marvel\Moon Knight" -- used for the row's hover tooltip
// (see bookmarkRow.MouseIn), since bookmarkLabel's "<library name> >
// <last path segment>" omits both the drive letter and any intermediate
// folders, which per user feedback aren't enough to confidently confirm
// which bookmark is about to be deleted. Resolved by joining the
// bookmarked library's DisplayPath (its real root folder, not the
// internal .yacreaderlibrary metadata directory) with b.Path (yacreader's
// own internal "/"-separated folder path, converted to this OS's
// separator) -- filepath.Join itself already Cleans the result, so no
// trailing separator. Falls back to b.Path alone if b's library can't be
// resolved (deleted since the bookmark was saved).
func bookmarkFullPath(libraries []config.LibraryConfig, b config.Bookmark) string {
	for _, lib := range libraries {
		if lib.Dir == b.LibraryDir {
			root := firstrun.DisplayPath(lib.Dir)
			rel := filepath.FromSlash(strings.TrimPrefix(b.Path, "/"))
			return filepath.Join(root, rel)
		}
	}
	return b.Path
}

// lastPathSegment returns the final segment of a yacreader.Folder.Path
// (e.g. "/A/B" -> "B").
func lastPathSegment(path string) string {
	trimmed := strings.TrimRight(path, "/")
	if trimmed == "" {
		return "/"
	}
	if idx := strings.LastIndex(trimmed, "/"); idx >= 0 {
		return trimmed[idx+1:]
	}
	return trimmed
}

// sizedTextTheme redirects widget.Label's text-size lookup
// (theme.SizeNameText) to a fixed textSize -- bookmark names (library
// name + full folder path) can run wide, per user feedback during manual
// testing. Same redirect-one-lookup-through-the-embedded-Theme shape as
// mutedTheme (internal/library/tile.go), just for Size instead of Color,
// and parameterized rather than a fixed target: the row's own label uses
// a size between SizeNameText and SizeNameCaptionText (full caption size
// read as too small at the row's normal width, per manual testing), while
// its hover tooltip (see bookmarkRow.MouseIn) uses SizeNameCaptionText
// directly. Delegates every other lookup unchanged.
type sizedTextTheme struct {
	fyne.Theme
	textSize float32
}

func (t sizedTextTheme) Size(name fyne.ThemeSizeName) float32 {
	if name == theme.SizeNameText {
		return t.textSize
	}
	return t.Theme.Size(name)
}

// rowTextSize is the row label's font size -- midway between the theme's
// ordinary text size and its (too-small-for-this-row) caption size.
func rowTextSize() float32 {
	base := theme.DefaultTheme()
	return (base.Size(theme.SizeNameText) + base.Size(theme.SizeNameCaptionText)) / 2
}

// bookmarkRow is one row in the Edit Bookmarks dialog: a label
// (smaller text, truncated with an ellipsis if it doesn't fit -- a
// hover tooltip shows the bookmark's real full filesystem path instead,
// since neither the display label nor the truncated-further version of
// it is enough to confidently confirm which bookmark is about to be
// deleted) and a trash-icon button.
//
// A real widget.BaseWidget (via ExtendBaseWidget + CreateRenderer), not
// just a struct embedding *fyne.Container -- the latter was tried first
// and rendered as entirely blank space despite correct MinSize/Objects
// counts (confirmed via manual GUI testing): Fyne's render walker
// recurses into an object's children by type-switching for the exact
// concrete type *fyne.Container or checking fyne.Widget (which calls
// CreateRenderer()) -- a distinct struct that merely embeds
// *fyne.Container satisfies neither, so nothing inside it ever gets
// visited. widget.NewSimpleRenderer wraps a single child object as a
// full Widget's renderer with no further boilerplate, same pattern
// already established by internal/reader's topBar/progressBar. Unlike
// libraryRow (internal/settings/libraryrow.go), this dialog isn't shown
// under a black-background ThemeOverride, so a plain widget.Button
// works fine here too -- no need for libraryRow's literal-icon-color
// treatment.
type bookmarkRow struct {
	widget.BaseWidget
	label     *widget.Label
	removeBtn *widget.Button
	content   fyne.CanvasObject

	win         fyne.Window
	tooltipText string
	tooltip     *widget.PopUp
}

// newBookmarkRow builds a row showing label, with tooltipText (the
// bookmark's real full filesystem path -- see bookmarkFullPath) shown on
// hover.
func newBookmarkRow(win fyne.Window, label, tooltipText string, onRemove func()) *bookmarkRow {
	l := widget.NewLabel(label)
	l.Truncation = fyne.TextTruncateEllipsis
	sizedLabel := container.NewThemeOverride(l, sizedTextTheme{theme.DefaultTheme(), rowTextSize()})

	btn := widget.NewButtonWithIcon("", theme.DeleteIcon(), onRemove)

	r := &bookmarkRow{
		label:       l,
		removeBtn:   btn,
		content:     container.NewBorder(nil, nil, nil, btn, sizedLabel),
		win:         win,
		tooltipText: tooltipText,
	}
	r.ExtendBaseWidget(r)
	return r
}

func (r *bookmarkRow) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(r.content)
}

// MouseIn shows a tooltip with this row's real full filesystem path
// (tooltipText), in theme.SizeNameCaptionText -- smaller than the row's
// own already-shrunk text, appropriate for a secondary/transient popup
// rather than primary content -- positioned just below the cursor.
func (r *bookmarkRow) MouseIn(e *desktop.MouseEvent) {
	label := widget.NewLabel(r.tooltipText)
	content := container.NewThemeOverride(label, sizedTextTheme{theme.DefaultTheme(), theme.CaptionTextSize()})
	r.tooltip = widget.NewPopUp(content, r.win.Canvas())
	r.tooltip.ShowAtPosition(e.AbsolutePosition.Add(fyne.NewPos(0, 20)))
}

func (r *bookmarkRow) MouseMoved(_ *desktop.MouseEvent) {}

// MouseOut hides and forgets the tooltip shown by MouseIn.
func (r *bookmarkRow) MouseOut() {
	if r.tooltip == nil {
		return
	}
	r.tooltip.Hide()
	r.tooltip = nil
}
