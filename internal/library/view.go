package library

import (
	"fmt"
	"image"
	"image/color"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/engine/localscan"
	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/apptheme"
	"longbox-reader/internal/dropdown"
	"longbox-reader/internal/engineworker"
	"longbox-reader/internal/reveal"
	"longbox-reader/internal/seriesname"
)

// Engine is the subset of *enginestate.State the Library view needs.
// Declared here rather than importing enginestate directly, so this
// package doesn't need to know how its caller opens/holds Engine handles
// -- only that these four calls exist. Satisfied by *enginestate.State.
type Engine interface {
	FolderTree() ([]yacreader.Folder, error)
	ComicsInFolder(folderID int64) ([]yacreader.Comic, error)
	FolderComicCounts() (map[int64]yacreader.ComicCounts, error)
	CoverPath(hash string) string
	SetRead(c yacreader.Comic, read bool) error
	ClearProgress(c yacreader.Comic) error
	SetFolderRead(folderID int64, read bool) error
	// FolderResumeChild: see resumeSelectionIndex.
	FolderResumeChild(folderPath string) (isFolder bool, key string, ok bool, err error)
	// ScanFolder/OpenUnindexedComic/UnindexedComicPath: see
	// docs/superpowers/specs/2026-09-20-unindexed-comics-tracking-design.md.
	ScanFolder(folderPath string, knownDirs, knownFiles map[string]bool) (localscan.Result, error)
	OpenUnindexedComic(folderPath, fileName, hash string) (image.Image, error)
	UnindexedComicPath(folderPath, fileName string) string
	// SetUnindexedRead/ClearUnindexedProgress: local-only read/unread for
	// an unindexed comic (pushed to library.ydb once it's indexed).
	SetUnindexedRead(hash string, numPages int) error
	ClearUnindexedProgress(hash string) error
	// ComicArchivePath: see backdrop.go's showBackdrop.
	ComicArchivePath(hash string) (path string, ok bool, err error)
	// MangaFolders: folder paths whose manga default is on (toolbar indicator).
	MangaFolders() (map[string]bool, error)
}

// UnindexedComic identifies a comic archive found on disk that library.ydb
// hasn't indexed yet. Hash/NumPages are always populated (see
// enginestate.State.ScanFolder); HasProgress/CurrentPage/Read reflect any
// local progress from reading it while still unindexed.
type UnindexedComic struct {
	Name       string // file name, e.g. "Saga 05.cbz"
	FolderPath string // library-relative path of the folder it's directly inside
	Hash       string
	NumPages   int

	HasProgress bool
	CurrentPage int
	Read        bool
}

type gridItem struct {
	folder         *Node
	comic          *yacreader.Comic
	unindexedComic *UnindexedComic
	displayLabel   string // comics only (both kinds); folders use folder.Name directly
}

// selectedItemKey identifies a gridItem across a rebuild of cachedItems
// -- a folder's Path, or a comic's Hash -- so selection can be restored by
// identity rather than raw index (which unreadFirst can invalidate: see
// refreshGrid and refreshComicsAndGrid below). Comparable via ==, since
// every field is a plain scalar.
type selectedItemKey struct {
	isFolder   bool
	folderPath string
	hash       string
}

func keyOf(item gridItem) selectedItemKey {
	switch {
	case item.folder != nil:
		return selectedItemKey{isFolder: true, folderPath: item.folder.Path}
	case item.unindexedComic != nil:
		// Reuses the hash field for a synthetic identity string -- a real
		// comic hash and "<folder path>/<file name>" can never collide in
		// practice (hex digest vs. a string starting with "/"). Built via
		// childFolderPath for the same root-normalization reason it's used
		// for a synthetic folder's own Path (avoids a doubled "//" at root).
		return selectedItemKey{hash: childFolderPath(item.unindexedComic.FolderPath, item.unindexedComic.Name)}
	default:
		return selectedItemKey{hash: item.comic.Hash}
	}
}

const gridPadding = 15

// breadcrumbPadding is the left/right inset applied to the breadcrumb
// and toolbar row
const breadcrumbPadding = 10

// breadcrumbStripColor is the full-width strip behind the breadcrumb row
// and toolbar:
// translucent black in black mode, translucent white otherwise (black
// made the dark breadcrumb text hard to read on a white background).
func breadcrumbStripColor(black bool) color.Color {
	if black {
		return color.NRGBA{A: 0x80}
	}
	return color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x80}
}

// comicEntry unifies a real yacreader.Comic and a synthetic
// UnindexedComic for buildItems' single sort pass -- exactly one of
// real/unindexed is set.
type comicEntry struct {
	real      *yacreader.Comic
	unindexed *UnindexedComic
}

func (e comicEntry) sortKey() string {
	if e.real != nil {
		return comicSortKey(*e.real)
	}
	return e.unindexed.Name
}

// read reports the entry's read status for unreadFirst ordering. An
// unindexed comic reflects its own locally-tracked Read (false with no
// local progress yet).
func (e comicEntry) read() bool {
	if e.real != nil {
		return e.real.Read
	}
	return e.unindexed.Read
}

// buildItems returns the current folder's (path's last entry) child
// folders followed by its comics, both natural-sorted (archive.NaturalLess,
// same comparator archive uses for in-book page order) by name/title
// (falling back to file name if title is empty), or, if unreadFirst is
// set, unread comics first and natural-sorted within each group.
// hideDuplicateSeriesNames and hideFileExtensions only affect each
// comic item's displayLabel -- they never change sort order.
// hideFileExtensions is applied after hideDuplicateSeriesNames.
//
// scan's synthetic dirs/files (see engine/localscan.Scan) are merged in
// natural-sorted alongside the real ones, not segregated into a separate
// section -- see docs/superpowers/specs/2026-09-20-unindexed-comics-design.md.
func buildItems(path []*Node, comics []yacreader.Comic, scan localscan.Result, unreadFirst bool, hideDuplicateSeriesNames bool, hideFileExtensions bool) []gridItem {
	return buildSortedItems(path, comics, scan, sortAZ, unreadFirst, hideDuplicateSeriesNames, hideFileExtensions)
}

// buildSortedItems is buildItems in order (see sortOrder.less) instead of A-Z.
func buildSortedItems(path []*Node, comics []yacreader.Comic, scan localscan.Result, order sortOrder, unreadFirst bool, hideDuplicateSeriesNames bool, hideFileExtensions bool) []gridItem {
	if len(path) == 0 {
		return nil
	}
	current := path[len(path)-1]

	children := append([]*Node(nil), current.Children...)
	for _, name := range scan.Dirs {
		children = append(children, &Node{Unindexed: true, Folder: yacreader.Folder{Name: name, Path: childFolderPath(current.Path, name)}})
	}
	sort.Slice(children, func(i, j int) bool {
		return order.less(children[i].Name, children[j].Name, nodeAdded(children[i]), nodeAdded(children[j]))
	})

	sortedComics := append([]yacreader.Comic(nil), comics...)
	entries := make([]comicEntry, 0, len(sortedComics)+len(scan.Files))
	for i := range sortedComics {
		entries = append(entries, comicEntry{real: &sortedComics[i]})
	}
	for _, f := range scan.Files {
		entries = append(entries, comicEntry{unindexed: &UnindexedComic{
			Name: f.Name, FolderPath: current.Path,
			Hash: f.Hash, NumPages: f.NumPages,
			HasProgress: f.HasProgress, CurrentPage: f.CurrentPage, Read: f.Read,
		}})
	}
	sort.Slice(entries, func(i, j int) bool {
		if unreadFirst && entries[i].read() != entries[j].read() {
			return !entries[i].read()
		}
		return order.less(entries[i].sortKey(), entries[j].sortKey(), entries[i].added(), entries[j].added())
	})

	names := make([]string, len(entries))
	titles := make([]string, len(entries))
	for i, e := range entries {
		if e.real != nil {
			names[i], titles[i] = comicLabelParts(*e.real)
		} else {
			names[i] = e.unindexed.Name
		}
	}
	labels := names
	if hideDuplicateSeriesNames {
		labels = seriesname.StripCommonPrefixes(names)
	}
	if hideFileExtensions {
		stripped := make([]string, len(labels))
		for i, l := range labels {
			stripped[i] = stripKnownExtension(l)
		}
		labels = stripped
	}
	for i, t := range titles {
		if t != "" {
			labels[i] += " - " + t
		}
	}

	items := make([]gridItem, 0, len(children)+len(entries))
	for _, c := range children {
		items = append(items, gridItem{folder: c})
	}
	for i, e := range entries {
		item := gridItem{displayLabel: labels[i]}
		if e.real != nil {
			item.comic = e.real
		} else {
			item.unindexedComic = e.unindexed
		}
		items = append(items, item)
	}
	return items
}

// nextUnreadComicIndex finds, in items (natural display order, not
// unreadFirst-reordered), the index to select for the "Select next
// unread in folder" setting: the comic right after the last Read one,
// or the first comic if none are read. Folders don't count. Returns -1
// if items has no comics at all.
//
// If the comic right after the last read one doesn't exist -- the last
// read comic is also the last comic in the folder -- this falls back to
// the first unread comic anywhere in the list, rather than re-landing on
// that already-read last comic: an issue manually marked unread earlier
// in the list, with later issues still Read from an earlier read-through
// (so positionally "last read" is one of those later ones, not the
// manually-unread one), must still be reachable. Only when nothing in
// the folder is unread at all does this land on the last comic.
func nextUnreadComicIndex(items []gridItem) int {
	firstComic, lastRead := -1, -1
	for i, item := range items {
		if item.comic == nil {
			continue
		}
		if firstComic < 0 {
			firstComic = i
		}
		if item.comic.Read {
			lastRead = i
		}
	}
	if firstComic < 0 {
		return -1
	}
	if lastRead < 0 {
		return firstComic
	}
	return nextUnreadComicIndexAfter(items, lastRead)
}

// nextUnreadComicIndexAfter returns the next real comic after anchor
// (skipping over any unindexed comics in between -- they're never
// themselves a valid "next unread" target, but must not be mistaken for
// the end of the list either) if unread, else the first unread comic
// anywhere, else anchor itself. -1 if no comics at all. Shared by
// nextUnreadComicIndex (anchor = last Read, via scan) and
// resumeSelectionIndex (anchor = a resume-pointer comic).
func nextUnreadComicIndexAfter(items []gridItem, anchor int) int {
	hasComic := false
	for _, item := range items {
		if item.comic != nil {
			hasComic = true
			break
		}
	}
	if !hasComic {
		return -1
	}
	next := anchor + 1
	for next < len(items) && items[next].unindexedComic != nil {
		next++
	}
	if next < len(items) && items[next].comic != nil {
		return next
	}
	for i, item := range items {
		if item.comic != nil && !item.comic.Read {
			return i
		}
	}
	return anchor
}

// resumeSelectionIndex computes "Select next unread in folder"'s target,
// given the folder's persisted resume pointer (resumeOK/resumeIsFolder/
// resumeKey -- see State.FolderResumeChild). items must be natural order
// (unreadFirst=false). progressByFolder is keyed by folder ID (renamed
// from the package's folderProgress type to avoid shadowing it). -1 if
// nothing unread anywhere in the folder's subtree.
//
// Priority: (1) a comic pointer -> that comic itself if still unread
// (closing a comic bumps the pointer regardless of whether it was
// finished), else the next unread after it; (2) a folder pointer -> that
// subfolder, if still unread; (3) fallback -> first unread direct comic;
// (4) no direct comics at all -> first subfolder still unread. See
// docs/superpowers/specs/2026-08-30-folder-aware-next-unread-design.md.
func resumeSelectionIndex(items []gridItem, progressByFolder map[int64]folderProgress, resumeOK, resumeIsFolder bool, resumeKey string) int {
	if resumeOK {
		if resumeIsFolder {
			for i, item := range items {
				if item.folder != nil && item.folder.Path == resumeKey {
					if p := progressByFolder[item.folder.ID]; p.complete < p.total {
						return i
					}
					break
				}
			}
		} else {
			for i, item := range items {
				if item.comic != nil && item.comic.Hash == resumeKey {
					if !item.comic.Read {
						return i
					}
					return nextUnreadComicIndexAfter(items, i)
				}
			}
		}
	}

	if idx := nextUnreadComicIndex(items); idx >= 0 {
		return idx
	}
	for i, item := range items {
		if item.folder != nil {
			if p := progressByFolder[item.folder.ID]; p.complete < p.total {
				return i
			}
		}
	}
	return -1
}

// comicSortKey orders by file name (issue order), not story title; Title
// only as a fallback for a nameless comic.
func comicSortKey(c yacreader.Comic) string {
	if c.FileName != "" {
		return c.FileName
	}
	return c.Title
}

// comicLabelParts splits c's tile label into the part series-prefix
// stripping applies to (IssueName) and the story title appended after it.
func comicLabelParts(c yacreader.Comic) (name, title string) {
	if name = c.IssueName(); name == "" {
		return c.Title, ""
	}
	return name, c.Title
}

// stripKnownExtension removes a trailing ".cbz"/".cbr"/".cb7"/".cbt"/".pdf" (case-insensitive)
// from name, if present -- the archive extensions this app's Engine
// recognizes (see engine/archive). A no-op for names with any other or
// no extension, e.g. Title-sourced names, which rarely carry one at all.
func stripKnownExtension(name string) string {
	for _, ext := range []string{".cbz", ".cbr", ".cb7", ".cbt", ".pdf"} {
		if len(name) > len(ext) && strings.EqualFold(name[len(name)-len(ext):], ext) {
			return name[:len(name)-len(ext)]
		}
	}
	return name
}

// statusText is a comic tile's status line: "Read" once marked read
// (regardless of page position), "Not read" if it's never been opened,
// or "Page N of M" for a comic opened but not (yet) marked read.
// HasBeenOpened -- not CurrentPage == 0 -- distinguishes "never opened"
// from "opened, currently on page 1": both have CurrentPage 0, but only
// the former should say "Not read".
func statusText(c yacreader.Comic) string {
	switch {
	case c.Read:
		return "Read"
	case !c.HasBeenOpened:
		return "Not read"
	default:
		return fmt.Sprintf("Page %d of %d", c.CurrentPage+1, c.NumPages)
	}
}

// unindexedStatusText is the fixed status label for a comic/folder found
// on disk that library.ydb hasn't indexed yet -- there's no comic_info
// row to report a real Read/Page-N-of-M status from.
const unindexedStatusText = "Not indexed"

// folderCountText is a folder tile's second status line: its total
// (recursive) comic count, plus how many of those are read if any are --
// e.g. "327 comics (142 read)" -- omitted entirely when nothing in the
// folder has been read yet.
func folderCountText(total, read int) string {
	count := fmt.Sprintf("%d comics", total)
	if total == 1 {
		count = "1 comic"
	}
	if read == 0 {
		return count
	}
	return fmt.Sprintf("%s (%d read)", count, read)
}

// progressFraction returns how much of c has been read (0..1) and whether
// it has any progress worth showing a bar for at all -- mirrors
// statusText's "Not read" vs "Page N of M" vs "Read" distinction:
// HasBeenOpened, not CurrentPage == 0, is what separates "never opened"
// (not visible) from "opened, on page 1" (a thin sliver). A Read comic
// always reports (1, true) regardless of CurrentPage/NumPages. NumPages<=0
// shouldn't happen for a real comic, but is guarded against to avoid
// dividing by zero.
func progressFraction(c yacreader.Comic) (fraction float64, visible bool) {
	if c.Read {
		return 1, true
	}
	if !c.HasBeenOpened {
		return 0, false
	}
	if c.NumPages <= 0 {
		return 0, true
	}
	return float64(c.CurrentPage+1) / float64(c.NumPages), true
}

// View is the library-browsing screen.
type View struct {
	worker *engineworker.Worker
	state  Engine
	win    fyne.Window

	// dispatch marshals a closure that touches Fyne widgets onto the
	// correct goroutine. Set to fyne.Do by New -- fyne.Do is documented
	// as safe to call from any goroutine, which is exactly why it's used
	// here rather than requiring every worker callback to hop back
	// through some other channel itself. Tests override this field
	// directly (this file's tests live in package library) to route
	// through a channel instead, since Fyne's headless test driver -
	// unlike the real desktop driver - does not marshal fyne.Do calls
	// made from a background goroutine, and calling it that way in a
	// test races against the test's own goroutine.
	dispatch func(func())

	// covers decodes comic cover thumbnails off the UI goroutine (see
	// coverloader.go) -- populated from updateItem via setTileCover.
	covers *coverLoader

	onOpenComic          func(yacreader.Comic)
	onOpenUnindexedComic func(folderPath, fileName, hash string)

	initialFolderPath  string
	pendingNav         *pendingNav
	onFolderChanged    func(string)
	onToggleFullScreen func()

	root                     *Node
	path                     []*Node
	comics                   []yacreader.Comic
	scan                     localscan.Result // current folder's engine/localscan.Scan result -- see refreshComicsAndGrid
	unreadFirst              bool
	sortOrder                sortOrder // session-only, like filter
	filter                   libraryFilter
	hideDuplicateSeriesNames bool
	hideFileExtensions       bool
	selectNextUnread         bool
	libraryName              string
	// allItems is every item in the current folder, in display order;
	// cachedItems is the subset the filter keeps -- what the grid shows.
	allItems    []gridItem
	cachedItems []gridItem

	// folderCache holds the last successfully fetched comicsAndCounts per
	// folder path this session -- see enterFolder (instant cache-hit
	// display) and refreshComicsAndGrid (always refetches after). Entries
	// drop the library-wide folders/counts (see cacheFolderResult);
	// folderCacheOrder is least- to most-recently stored, for eviction.
	folderCache      map[string]comicsAndCounts
	folderCacheOrder []string

	// folderProgress holds every folder's recursive read-completion (see
	// computeFolderProgress), keyed by folder ID -- recomputed alongside
	// v.comics in refreshComicsAndGrid so folder tiles' progress bars
	// stay in sync with whatever just triggered a refresh (navigation,
	// mark read/unread, a checkpoint push landing in library.ydb).
	folderProgress map[int64]folderProgress
	// mangaFolders: paths of folders marked manga, for mangaIndicator.
	mangaFolders map[string]bool

	// selected is the keyboard/mouse selection cursor: an index into
	// cachedItems, or -1 if nothing is selected. folderChildMemory maps a
	// parent folder's Path to the Path of the child folder last descended
	// into from it, so ascending (Backspace or a breadcrumb click) can
	// restore that folder's highlight -- see selectIndex/clearSelection/
	// activateItem below and refreshGrid/refreshComicsAndGrid further
	// down. Both are session-only state, never persisted.
	selected          int
	folderChildMemory map[string]string

	// lastColumnCount is the grid's column count as of the last window
	// resize -- see onWindowResized.
	lastColumnCount int

	breadcrumbRow *fyne.Container
	// breadcrumbStrip is the translucent bar behind breadcrumbRow and the toolbar.
	breadcrumbStrip *canvas.Rectangle
	// crumbBtns/crumbSeps are refreshBreadcrumb's grow-only pool: slot i is
	// always path level i. See refreshBreadcrumb for why they're reused.
	crumbBtns      []*widget.Button
	crumbSeps      []*widget.Label
	grid           *widget.GridWrap
	gridContainer  *fyne.Container
	container      *fyne.Container
	settingsBtn    *librarySettingsButton
	storageBtn     *libraryStorageButton
	bookmarkBtn    *bookmarkButton
	mangaIndicator *mangaIndicator
	filterDropdown *dropdown.Dropdown
	sortDropdown   *dropdown.Dropdown

	// libraries/activeLibraryDir/onSwitchLibrary back the breadcrumb
	// row's library-switcher popup (see openLibrarySwitcher) -- unrelated
	// to path/root, which only ever describe the active library's own
	// folder tree. bookmarks/onToggleBookmark/onOpenBookmark back that
	// same popup's bookmarks section and bookmarkBtn's toolbar toggle --
	// see refreshBookmarkButton/toggleBookmark.
	libraries        []LibraryEntry
	activeLibraryDir string
	onSwitchLibrary  func(dir string)
	bookmarks        []BookmarkEntry
	onToggleBookmark func(path string)
	onOpenBookmark   func(BookmarkEntry)

	// blackBackground is the Settings dialog's "Background color"
	// Black/White toggle (see internal/settings.Show); bgRect, outerTheme
	// (breadcrumb/toolbar) and appTheme (the grid -- deliberately outside
	// any ThemeOverride, see package apptheme) are the pieces that realize it --
	// see baseTheme and SetBlackBackground.
	blackBackground bool
	bgRect          *canvas.Rectangle
	outerTheme      *container.ThemeOverride
	appTheme        *apptheme.Theme

	// loadingIndicator pulses centered over the grid while the current
	// folder has nothing cached to show yet.
	loadingIndicator *loadingDots

	// Folder backdrop -- see backdrop.go. backdrops is nil when disabled.
	// backdropWanted is the hash last requested (or "" for none);
	// backdropFailed remembers hashes that failed this session. UI
	// goroutine only.
	backdrops      backdropLoader
	backdropImage  *canvas.Image
	backdropTint   *canvas.Rectangle
	backdropWanted string
	backdropFailed map[string]bool
	backdropFade   *fyne.Animation // the fade-in currently running, if any -- see setBackdrop

	// revealInFolder is reveal.InFolder; swapped out in tests.
	revealInFolder func(path string) error
}

// libraryDarkBackgroundColor/libraryDarkForegroundColor/
// libraryDarkDisabledColor are libraryDarkTheme's fixed colors: a solid
// black background, a near-white for ordinary text/icons
// (ColorNameForeground), and a legible light grey for
// widget.LowImportance elements (ColorNameDisabled -- e.g.
// refreshBreadcrumb's buttons), which would otherwise inherit whatever
// very-low-contrast ColorNameDisabled shade the ambient light/dark theme
// defines (the tile status line avoids it the same way -- see
// statusLineColor -- deliberately not fixed here too, see baseTheme's doc
// comment).
//
// libraryDarkButtonColor/libraryDarkHoverColor cover widget.Button's own
// hover feedback: a LowImportance button (refreshBreadcrumb's buttons)
// has no fill at all until hovered, at which point Fyne blends
// ColorNameButton (the base, left transparent here too, same as its
// un-hovered state) with ColorNameHover (ColorNameButton's translucent
// "highlight" overlay). We override this for darkmode
var (
	libraryDarkBackgroundColor = color.Black
	libraryDarkForegroundColor = apptheme.LibraryDarkForeground
	libraryDarkDisabledColor   = color.NRGBA{R: 0xc0, G: 0xc0, B: 0xc0, A: 0xff}
	libraryDarkButtonColor     = color.Transparent
	libraryDarkHoverColor      = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x28}
)

// libraryDarkTheme is the Library view's "Background color" black-mode
// override -- see baseTheme. Delegates every other lookup unchanged.
type libraryDarkTheme struct {
	fyne.Theme
}

func (d libraryDarkTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameBackground:
		return libraryDarkBackgroundColor
	case theme.ColorNameForeground:
		return libraryDarkForegroundColor
	case theme.ColorNameDisabled:
		return libraryDarkDisabledColor
	case theme.ColorNameButton:
		return libraryDarkButtonColor
	case theme.ColorNameHover:
		return libraryDarkHoverColor
	}
	return d.Theme.Color(name, variant)
}

// Options groups New's construction-time configuration: the initial value
// of every Library view setting, plus the callbacks the caller is wired
// up to receive changes through. Kept as one struct, rather than New
// growing another positional parameter every time a new setting is
// added -- win/worker/state stay their own positional parameters since
// they're required collaborators, not configuration.
type Options struct {
	// OnSettings is called when the settings gear is tapped (the caller
	// wires this to the Settings dialog, internal/settings.Show).
	OnSettings func()
	// OnOpenComic is called when a comic tile is tapped.
	OnOpenComic func(yacreader.Comic)
	// OnOpenUnindexedComic is called when an unindexed comic tile is
	// tapped -- see docs/superpowers/specs/2026-09-20-unindexed-comics-tracking-design.md.
	OnOpenUnindexedComic func(folderPath, fileName, hash string)
	// InitialFolderPath, if it matches a folder in the loaded tree, is
	// opened instead of the root.
	InitialFolderPath string
	// OnFolderChanged is called with the current folder's Path after
	// that initial resolution and on every subsequent navigation, so the
	// caller can persist it.
	OnFolderChanged func(string)
	// HideDuplicateSeriesNames/HideFileExtensions are those settings'
	// initial values (from config); see SetHideDuplicateSeriesNames and
	// SetHideFileExtensions to change them after construction.
	HideDuplicateSeriesNames bool
	HideFileExtensions       bool
	// SelectNextUnreadInFolder is the "Select next unread in folder"
	// setting's initial value; see SetSelectNextUnreadInFolder.
	SelectNextUnreadInFolder bool
	// BlackBackground is the "Background color" setting's initial value;
	// see SetBlackBackground to change it after construction.
	BlackBackground bool
	// LibraryName is the active library's configured friendly name,
	// shown as the root breadcrumb's label; see SetLibraryName to change
	// it after construction (e.g. a rename via the Settings dialog).
	LibraryName string
	// Libraries/ActiveLibraryDir feed the breadcrumb row's leading
	// storage-icon popup (see openLibrarySwitcher): every configured
	// library, and which one's Dir is currently active (for the Checked
	// menu item). OnSwitchLibrary is called with a selected entry's Dir
	// -- the caller (cmd/longbox-reader) owns actually reopening the
	// engine against it, same as OnSettings owns showing the Settings
	// dialog.
	Libraries        []LibraryEntry
	ActiveLibraryDir string
	OnSwitchLibrary  func(dir string)
	// Bookmarks feeds the switcher popup's bookmarks section (see
	// buildLibrarySwitcherMenu) and bookmarkBtn's initial toolbar state
	// -- every configured bookmark, across every library. OnToggleBookmark
	// is called with the current folder's Path when the toolbar bookmark
	// icon is tapped (see toggleBookmark) -- the caller decides add vs.
	// remove by checking its own bookmarks list, and reports the result
	// back via SetBookmarks. OnOpenBookmark is called with a selected
	// popup bookmark item; the caller owns switching library (if needed)
	// and navigating to its Path, same division of responsibility as
	// OnSwitchLibrary/OnSettings.
	Bookmarks        []BookmarkEntry
	OnToggleBookmark func(path string)
	OnOpenBookmark   func(BookmarkEntry)
	// BackdropCacheDir is where folder backdrop images are cached (see
	// engine/backdrop); empty disables backdrops.
	BackdropCacheDir string
	// OnToggleFullScreen is the shared F-key handler (see typedKey).
	OnToggleFullScreen func()
}

// New builds a Library view and immediately starts loading the folder
// tree (see refreshTree) -- the grid is empty until that async load
// completes. See Options' own field comments for what each configures.
func New(win fyne.Window, worker *engineworker.Worker, state Engine, opts Options) *View {
	return newView(win, worker, state, opts, fyne.Do)
}

// newView is New's real constructor, taking dispatch explicitly so tests
// can install their channel-based dispatch (see view_test.go) *before*
// refreshTree ever runs -- not after New returns. Setting v.dispatch only
// after New(...) kicked off refreshTree's worker.Submit would race: the
// worker goroutine can read v.dispatch to invoke a callback before the
// caller's next line overwrites it (confirmed directly: go test -race
// flagged exactly this when the field was mutated post-construction
// instead). dispatch stays its own parameter rather than an Options
// field -- it's a test seam, not user-facing configuration.
func newView(win fyne.Window, worker *engineworker.Worker, state Engine, opts Options, dispatch func(func())) *View {
	v := &View{worker: worker, state: state, win: win, dispatch: dispatch, covers: newCoverLoader(coverCacheCapacity, coverWorkers), onOpenComic: opts.OnOpenComic, onOpenUnindexedComic: opts.OnOpenUnindexedComic, initialFolderPath: opts.InitialFolderPath, onFolderChanged: opts.OnFolderChanged, hideDuplicateSeriesNames: opts.HideDuplicateSeriesNames, hideFileExtensions: opts.HideFileExtensions, selectNextUnread: opts.SelectNextUnreadInFolder, blackBackground: opts.BlackBackground, libraryName: opts.LibraryName, libraries: opts.Libraries, activeLibraryDir: opts.ActiveLibraryDir, onSwitchLibrary: opts.OnSwitchLibrary, bookmarks: opts.Bookmarks, onToggleBookmark: opts.OnToggleBookmark, onOpenBookmark: opts.OnOpenBookmark, onToggleFullScreen: opts.OnToggleFullScreen, selected: -1, folderChildMemory: make(map[string]string), folderCache: make(map[string]comicsAndCounts)}

	unreadCheck := widget.NewCheck("Unread first", func(checked bool) {
		v.unreadFirst = checked
		v.refreshGrid()
	})
	v.filterDropdown = dropdown.New(filterOptions, int(filterEverything), v.filterPalette(), true, func(i int) {
		v.filter = libraryFilter(i)
		v.refreshGrid()
	})
	v.filterDropdown.SetOptionIcons(filterIcons())
	v.sortDropdown = dropdown.New(sortOptions, int(sortAZ), v.filterPalette(), true, func(i int) {
		v.sortOrder = sortOrder(i)
		v.refreshGrid()
	})
	v.sortDropdown.SetOptionIcons(sortIcons())
	v.settingsBtn = newLibrarySettingsButton(v.blackBackground, opts.OnSettings)
	v.bookmarkBtn = newBookmarkButton(v.blackBackground, v.toggleBookmark)
	v.mangaIndicator = newMangaIndicator(v.blackBackground)
	v.mangaIndicator.SetPalette(v.filterPalette())
	toolbar := container.NewHBox(v.sortDropdown, v.filterDropdown, unreadCheck, layout.NewSpacer(), v.mangaIndicator, v.bookmarkBtn, v.settingsBtn)

	v.storageBtn = newLibraryStorageButton(v.blackBackground, v.openLibrarySwitcher)
	v.breadcrumbRow = container.NewHBox()
	v.grid = widget.NewGridWrap(v.itemCount, v.createItem, v.updateItem)
	v.appTheme = apptheme.Install()
	v.appTheme.SetLibraryBlack(v.blackBackground)
	v.loadingIndicator = newLoadingDots()
	v.loadingIndicator.Hide()
	gridStack := container.NewStack(v.grid, container.NewCenter(v.loadingIndicator))
	v.gridContainer = container.New(layout.NewCustomPaddedLayout(0, 0, gridPadding, gridPadding), gridStack)

	// The breadcrumb row and toolbar sit on a full-width translucent strip; the
	// padding goes inside it so the strip itself reaches both edges.
	padded := func(o fyne.CanvasObject) fyne.CanvasObject {
		return container.New(layout.NewCustomPaddedLayout(0, 0, breadcrumbPadding, breadcrumbPadding), o)
	}
	v.breadcrumbStrip = canvas.NewRectangle(breadcrumbStripColor(v.blackBackground))
	topRow := container.NewStack(v.breadcrumbStrip, container.NewVBox(padded(v.breadcrumbRow), padded(toolbar)))

	// Only the top row sits under outerTheme -- the grid must stay outside
	// every ThemeOverride (see package apptheme).
	v.outerTheme = container.NewThemeOverride(topRow, v.baseTheme())
	innerContent := container.NewBorder(newRefreshBarrier(v.outerTheme), nil, nil, nil, v.gridContainer)
	v.bgRect = canvas.NewRectangle(v.backgroundFillColor())
	v.backdrops = newBackdropLoader(opts.BackdropCacheDir)
	v.backdropFailed = make(map[string]bool)
	v.revealInFolder = reveal.InFolder
	v.backdropImage = newBackdropImage()
	v.backdropTint = canvas.NewRectangle(v.backdropTintColor())
	v.backdropTint.Hide()
	v.container = container.New(windowResizeObserverLayout{onResize: v.onWindowResized}, v.bgRect, v.backdropImage, v.backdropTint, innerContent, v.mangaIndicator.Layer())

	win.Canvas().SetOnTypedKey(v.typedKey)

	v.refreshTree()
	return v
}

// baseTheme returns the theme every color lookup within this View should
// ultimately resolve against: libraryDarkTheme (wrapping the plain
// default theme) when blackBackground is set, otherwise the plain default
// theme itself. Used by outerTheme (breadcrumb/toolbar) and the dropdown
// palettes; the grid instead follows apptheme's Library black flag.
func (v *View) baseTheme() fyne.Theme {
	if v.blackBackground {
		return libraryDarkTheme{theme.DefaultTheme()}
	}
	return libraryLightTheme{theme.DefaultTheme()}
}

// libraryLightInputBorderColor replaces Fyne's light input border (#e3e3e3)
// in white mode: the "Unread first" checkbox's box was nearly invisible on
// the translucent white breadcrumb strip. Same value the app theme uses
// for dialogs (apptheme.LightInputBorder).
var libraryLightInputBorderColor = apptheme.LightInputBorder

// libraryLightTheme is outerTheme's white-mode theme: the default theme
// with a darker input border. Delegates every other lookup unchanged.
type libraryLightTheme struct {
	fyne.Theme
}

func (l libraryLightTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	if name == theme.ColorNameInputBorder {
		return libraryLightInputBorderColor
	}
	return l.Theme.Color(name, variant)
}

// backgroundFillColor returns bgRect's fill for the current
// blackBackground state: solid black when on, transparent (letting the
// window's own ordinary background show through unchanged) when off.
func (v *View) backgroundFillColor() color.Color {
	if v.blackBackground {
		return libraryDarkBackgroundColor
	}
	return color.Transparent
}

// SetBlackBackground updates the Library view's "Background color"
// setting: true paints bgRect solid black and rewires both ThemeOverrides
// (the grid's own, and the outer one wrapping the whole view) to
// libraryDarkTheme, so tile titles and toolbar/breadcrumb text/buttons
// switch to near-white; false restores the ordinary theme background. A
// no-op if black already matches the current state, same guard shape as
// SetHideDuplicateSeriesNames/SetHideFileExtensions.
func (v *View) SetBlackBackground(black bool) {
	if v.blackBackground == black {
		return
	}
	v.blackBackground = black

	v.bgRect.FillColor = v.backgroundFillColor()
	v.bgRect.Refresh()

	v.backdropTint.FillColor = v.backdropTintColor()
	v.backdropTint.Refresh()

	v.breadcrumbStrip.FillColor = breadcrumbStripColor(black)
	v.breadcrumbStrip.Refresh()

	v.appTheme.SetLibraryBlack(black)
	v.grid.Refresh()

	v.outerTheme.Theme = v.baseTheme()
	v.outerTheme.Refresh()

	v.settingsBtn.SetDark(black)
	v.storageBtn.SetDark(black)
	v.bookmarkBtn.SetDark(black)
	v.mangaIndicator.SetDark(black)
	v.filterDropdown.SetPalette(v.filterPalette())
	v.sortDropdown.SetPalette(v.filterPalette())
	v.mangaIndicator.SetPalette(v.filterPalette())
}

// filterPalette colors the filter dropdown from baseTheme: literal colors
// (dropdown never reads the theme itself), transparent button over the
// toolbar.
func (v *View) filterPalette() dropdown.Palette {
	th := v.baseTheme()
	variant := fyne.CurrentApp().Settings().ThemeVariant()
	return dropdown.Palette{
		FG:      th.Color(theme.ColorNameForeground, variant),
		BG:      color.Transparent,
		PopupBG: th.Color(theme.ColorNameBackground, variant), // libraryDarkTheme doesn't override OverlayBackground
	}
}

// typedKey handles F (toggle fullscreen), Backspace (go up one folder
// level, a no-op at the library root), Left/Right/Up/Down/PageUp/
// PageDown/Home/End (move the selection cursor), and Enter/Return
// (activate the selected item) -- the Library view's key bindings.
// Reinstalled by Refresh (see its doc comment) since reader.View.back()
// explicitly clears the window's key handler when leaving the Reader,
// and nothing else would restore it once the window content is swapped
// back to this view.
func (v *View) typedKey(e *fyne.KeyEvent) {
	switch e.Name {
	case fyne.KeyF:
		v.onToggleFullScreen()
	case fyne.KeyBackspace:
		if len(v.path) > 1 {
			v.openBreadcrumb(len(v.path) - 2)
		}
	case fyne.KeyLeft:
		v.moveSelection(-1)
	case fyne.KeyRight:
		v.moveSelection(1)
	case fyne.KeyUp:
		v.moveSelection(-v.grid.ColumnCount())
	case fyne.KeyDown:
		v.moveSelection(v.grid.ColumnCount())
	case fyne.KeyPageUp:
		v.moveSelection(-v.pageRowDelta())
	case fyne.KeyPageDown:
		v.moveSelection(v.pageRowDelta())
	case fyne.KeyHome:
		v.selectIndex(0)
	case fyne.KeyEnd:
		v.selectIndex(len(v.cachedItems) - 1)
	case fyne.KeyReturn, fyne.KeyEnter:
		v.activateItem(v.selected)
	}
}

// pageRowDelta returns how many grid indices one "page" (roughly the
// currently visible row count) represents, for Page Up/Down. Mirrors
// widget.GridWrap's own per-row height measurement -- a template tile's
// MinSize(), the same value GridWrap itself measures once and caches as
// itemMin (see its own CreateRenderer) -- plus the same padding it adds
// between rows, so a page's worth of rows lines up with what's actually
// visible on screen rather than an arbitrary fixed count.
func (v *View) pageRowDelta() int {
	rowHeight := v.createItem().MinSize().Height + theme.Padding()
	visibleRows := int(v.grid.Size().Height / rowHeight)
	if visibleRows < 1 {
		visibleRows = 1
	}
	return visibleRows * v.grid.ColumnCount()
}

// moveSelection shifts the selection cursor by delta -- a flat index
// step, so it naturally continues into the next/previous row at a row
// boundary, matching widget.GridWrap's own reference Left/Right/Up/Down
// behavior. If nothing is selected yet (v.selected == -1), the first
// press selects index 0 regardless of delta's sign, establishing a
// starting point rather than moving relative to nothing.
func (v *View) moveSelection(delta int) {
	if v.selected < 0 {
		v.selectIndex(0)
		return
	}
	v.selectIndex(v.selected + delta)
}

// CanvasObject returns the view's root canvas object, ready to set as a
// window's content.
func (v *View) CanvasObject() fyne.CanvasObject {
	return v.container
}

// Refresh re-fetches the current folder's comics from the Engine and
// redraws the grid, and reinstalls the window's key handler (see
// typedKey). The caller (main.go, when swapping window content back from
// the Reader) is responsible for calling this -- View has no way to know
// it's being shown again after being hidden. Without the comics re-fetch,
// reopening a comic after reading some pages would pass this View's
// stale pre-read CurrentPage/Read (cached at the last folder navigation,
// baked into each tile's tap-handler closure) into comic.Open, which
// would adopt that stale value as if it were library.ydb's fresh state
// -- the checkpoint that just correctly wrote the real position also
// clears the local progress store's pending flag, so nothing stops the
// stale value from overwriting it right back. Without the key-handler
// reinstall, F (and any future Library key binding) would stay dead
// after a Reader visit: reader.View.back() explicitly clears the
// window's handler on the way out, and nothing else restores it.
//
// enteringFolder=true so "select next unread" re-runs here too, since
// CloseComic already bumped this folder's resume pointer.
func (v *View) Refresh() {
	v.win.Canvas().SetOnTypedKey(v.typedKey)
	v.refreshComicsAndGrid(true, noDone)
}

// RefreshThen is Refresh plus a completion callback, called once
// v.cachedItems actually reflects the re-fetched data -- for a caller
// that needs to read fresh comic data (e.g. NeighboringComic) right
// after a refresh, rather than just redrawing the grid. Used by
// cmd/longbox-reader's onSkipComic: closing the outgoing comic
// checkpoints its real position to library.ydb, but this View's cached
// copy of it doesn't know that until this re-fetch lands, so looking up
// its neighbor (to open next) before then would risk the exact stale-
// overwrite Refresh's own doc comment describes -- here that neighbor
// could just as easily be the very comic being navigated back to.
func (v *View) RefreshThen(then func()) {
	v.win.Canvas().SetOnTypedKey(v.typedKey)
	v.refreshComicsAndGrid(false, func(err error, _ bool) {
		if err == nil {
			then()
		}
	})
}

// SetHideDuplicateSeriesNames updates the flag and redraws the currently
// loaded folder's labels. Cheap: v.comics is already loaded, so this only
// recomputes buildItems and refreshes the grid -- no re-fetch from the
// Engine, unlike refreshComicsAndGrid.
func (v *View) SetHideDuplicateSeriesNames(hide bool) {
	v.hideDuplicateSeriesNames = hide
	v.refreshGrid()
}

// SetHideFileExtensions updates the flag and redraws the currently loaded
// folder's labels. Same cheap, no-refetch shape as
// SetHideDuplicateSeriesNames.
func (v *View) SetHideFileExtensions(hide bool) {
	v.hideFileExtensions = hide
	v.refreshGrid()
}

// SetSelectNextUnreadInFolder updates the flag. Takes effect on the next
// folder entered, not the currently displayed one.
func (v *View) SetSelectNextUnreadInFolder(enabled bool) {
	v.selectNextUnread = enabled
}

// SetLibraryName updates the root breadcrumb's label -- called after a
// rename via the Settings dialog. A no-op if name already matches the
// current value.
func (v *View) SetLibraryName(name string) {
	if v.libraryName == name {
		return
	}
	v.libraryName = name
	v.refreshBreadcrumb()
}

// SetLibraries updates the breadcrumb row's library-switcher list, e.g.
// after a Settings save that added/renamed/deleted libraries without
// changing which one is active (cmd/longbox-reader's openSettings routes
// that case here rather than through openLibrary/a full View rebuild).
// No re-render needed.
func (v *View) SetLibraries(libraries []LibraryEntry) {
	v.libraries = libraries
}

func (v *View) itemCount() int { return len(v.cachedItems) }

func (v *View) createItem() fyne.CanvasObject {
	return newTile()
}

// updateItem populates t for the item at id. Every field write here is
// guarded by a comparison against the value already displayed, not
// applied unconditionally: widget.GridWrap re-invokes this for *every*
// currently visible tile on *any* Refresh/Select/UnselectAll call (see
// the widget's own gridWrapLayout.updateGrid, called with newOnly=false
// from Refresh -- it re-runs setupGridItem, and so UpdateItem, across
// every visible item, not just the ones that actually changed), and
// this View calls Select/UnselectAll on every single keyboard-navigation
// keypress just to move the selection highlight.
func (v *View) updateItem(id widget.GridWrapItemID, obj fyne.CanvasObject) {
	t := obj.(*tile)
	item := v.cachedItems[id]

	switch {
	case item.folder != nil:
		folder := item.folder
		if folder.FirstChildHash != "" {
			if t.coverHash != folder.FirstChildHash {
				v.setTileCover(t, folder.FirstChildHash)
			}
			t.setFolderStack(true)
		} else {
			// was showing a comic cover, so switch to the folder icon.
			if t.coverHash != "" || t.image.Resource != theme.FolderIcon() {
				t.coverHash = ""
				t.image.Resource = theme.FolderIcon()
				t.image.Image = nil
				t.image.File = ""
				t.image.Refresh()
			}
			t.setFolderStack(false)
		}
		if t.label.Text != folder.Name {
			t.label.SetText(folder.Name)
		}
		p := v.folderProgress[folder.ID]
		count := folderCountText(p.total, p.complete)
		if folder.Unindexed {
			count = "" // no counts for a folder library.ydb hasn't indexed -- not "0 comics"
		}
		if t.statusLabel.Text != count {
			t.statusLabel.SetText(count)
		}
		t.setProgress(p.fraction(), p.visible())
		t.setUnindexed(folder.Unindexed)
		t.onTapped = func() { v.activateItem(id) }
		if folder.Unindexed {
			t.onTappedSecondary = nil
		} else {
			t.onTappedSecondary = func(e *fyne.PointEvent) { v.selectIndex(id); v.showFolderMenu(folder, e) }
		}

	case item.unindexedComic != nil:
		uc := item.unindexedComic
		if t.coverHash != uc.Hash {
			v.setTileCoverUnindexed(t, uc)
		}
		t.setFolderStack(false)
		if t.label.Text != item.displayLabel {
			t.label.SetText(item.displayLabel)
		}
		status, fraction, visible := unindexedStatusText, 0.0, false
		if uc.HasProgress {
			switch {
			case uc.Read:
				status, fraction, visible = "Read", 1, true
			case uc.NumPages <= 0:
				// Shouldn't happen (ScanFolder drops files PageCount fails
				// on) -- guarded like progressFraction to avoid div-by-zero.
				status, visible = fmt.Sprintf("Page %d", uc.CurrentPage+1), true
			default:
				status = fmt.Sprintf("Page %d of %d", uc.CurrentPage+1, uc.NumPages)
				fraction, visible = float64(uc.CurrentPage+1)/float64(uc.NumPages), true
			}
		}
		if t.statusLabel.Text != status {
			t.statusLabel.SetText(status)
		}
		t.setProgress(fraction, visible)
		t.setUnindexed(true)
		t.onTapped = func() { v.activateItem(id) }
		t.onTappedSecondary = func(e *fyne.PointEvent) { v.selectIndex(id); v.showUnindexedComicMenu(*uc, e) }

	default:
		c := *item.comic
		if t.coverHash != c.Hash {
			v.setTileCover(t, c.Hash)
		}
		t.setFolderStack(false)
		if t.label.Text != item.displayLabel {
			t.label.SetText(item.displayLabel)
		}
		if status := statusText(c); t.statusLabel.Text != status {
			t.statusLabel.SetText(status)
		}
		fraction, visible := progressFraction(c)
		t.setProgress(fraction, visible)
		t.setUnindexed(false)
		t.onTapped = func() { v.activateItem(id) }
		t.onTappedSecondary = func(e *fyne.PointEvent) { v.selectIndex(id); v.showComicMenu(c, e) }
	}
	t.setSelected(id == v.selected)
	t.Refresh()
}

// windowResizeObserverLayout fills its single child to the available
// size, like a plain Stack, and calls onResize once per Layout call.
// Used as v.container's own layout so every window resize (manual
// drag, OS maximize, or fullscreen enter/exit) can be observed --
// fyne.Window has no public resize callback of its own.
type windowResizeObserverLayout struct {
	onResize func()
}

func (l windowResizeObserverLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	var min fyne.Size
	for _, o := range objects {
		min = min.Max(o.MinSize())
	}
	return min
}

func (l windowResizeObserverLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objects {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(size)
	}
	if l.onResize != nil {
		l.onResize()
	}
}

// shouldRescrollSelection reports whether a column-count change from
// oldCols to newCols should re-scroll the selection into view: only
// when the count actually changed, this isn't the very first layout
// (oldCols == 0), and something is selected.
func shouldRescrollSelection(oldCols, newCols, selected int) bool {
	return oldCols != 0 && newCols != oldCols && selected >= 0
}

// onWindowResized re-scrolls the selected item into view if the
// window's resize changed the grid's column count -- see
// shouldRescrollSelection. Uses ScrollTo, not Select: Select no-ops
// when its argument is already the selected index, which is always the
// case here since the selection itself isn't changing.
func (v *View) onWindowResized() {
	cols := v.grid.ColumnCount()
	if shouldRescrollSelection(v.lastColumnCount, cols, v.selected) {
		v.grid.ScrollTo(v.selected)
	}
	v.lastColumnCount = cols
}

// selectIndex sets the selection cursor to idx, clamped into
// [0, len(cachedItems)-1] (a no-op if cachedItems is empty), and paints
// GridWrap's own persistent highlight to match -- Select also scrolls
// the item into view, so no separate scroll call is needed.
func (v *View) selectIndex(idx int) {
	count := len(v.cachedItems)
	if count == 0 {
		return
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= count {
		idx = count - 1
	}
	v.selected = idx
	v.grid.Select(idx)
}

// clearSelection marks nothing as selected. Must be called explicitly
// whenever selection should be empty: widget.GridWrap tracks its own
// selected index internally (independent of v.selected), and rebuilding
// cachedItems doesn't touch it on its own -- skipping this call would
// leave GridWrap painting whatever tile now happens to occupy its
// previous numeric index.
func (v *View) clearSelection() {
	v.selected = -1
	v.grid.UnselectAll()
}

// activateItem opens the item at idx -- a folder descends into it, a
// comic opens it in the Reader -- after first moving the selection
// cursor there, so mouse taps and Enter share one cursor. A no-op if idx
// is out of range: deliberately its own bounds check, not delegated to
// selectIndex's clamping, since Enter with nothing selected (idx == -1)
// must do nothing, not clamp up to 0 and open whatever sits there.
func (v *View) activateItem(idx int) {
	if idx < 0 || idx >= len(v.cachedItems) {
		return
	}
	v.selectIndex(idx)
	item := v.cachedItems[idx]
	switch {
	case item.folder != nil:
		v.openFolder(item.folder)
	case item.unindexedComic != nil:
		v.onOpenUnindexedComic(item.unindexedComic.FolderPath, item.unindexedComic.Name, item.unindexedComic.Hash)
	default:
		v.onOpenComic(*item.comic)
	}
}

// comicIndex returns hash's position in v.cachedItems, or -1 if it
// isn't a comic currently in the list -- shared by NeighboringComic's
// two callers (cmd/longbox-reader's openComicInReader/onSkipComic).
func (v *View) comicIndex(hash string) int {
	for i, item := range v.allItems {
		if item.comic != nil && item.comic.Hash == hash {
			return i
		}
	}
	return -1
}

// NeighboringComic returns the comic immediately before (forward=false)
// or after (forward=true) the one identified by hash in v.cachedItems --
// the exact order currently displayed (comics sorted alphabetically by
// title/filename, or unread-first if that checkbox is on; see
// buildItems). Used both to seed the Reader's skip-to-previous/skip-to-
// next-comic buttons' enabled state (ok) and cover thumbnails, and as
// what those buttons actually open once clicked. Unindexed comics
// (buildItems interleaves them into the same run as real ones) are
// transparently skipped over while looking for a real neighbor, rather
// than treated as a hard stop -- an unindexed comic dropped between two
// real ones must not disable skip-to-next/previous for either of them.
// ok is false if hash isn't found (shouldn't happen for those callers),
// there's no such neighbor, or that neighbor is a folder rather than a
// comic -- buildItems always lists folders before comics, so only the
// first comic in a folder that also has subfolders can have a folder as
// its immediate predecessor.
func (v *View) NeighboringComic(hash string, forward bool) (yacreader.Comic, bool) {
	i := v.comicIndex(hash)
	if i < 0 {
		return yacreader.Comic{}, false
	}
	step := -1
	if forward {
		step = 1
	}
	f := v.itemFilter()
	j := i + step
	for j >= 0 && j < len(v.allItems) && (v.allItems[j].unindexedComic != nil || !f.passes(v.allItems[j])) {
		j += step
	}
	if j < 0 || j >= len(v.allItems) || v.allItems[j].comic == nil {
		return yacreader.Comic{}, false
	}
	return *v.allItems[j].comic, true
}

// CurrentFolderComics returns the displayed folder's library-relative
// path and the hashes of every comic in it (indexed and unindexed).
func (v *View) CurrentFolderComics() (folderPath string, hashes []string) {
	folderPath = v.path[len(v.path)-1].Path
	for _, item := range v.allItems {
		switch {
		case item.comic != nil:
			hashes = append(hashes, item.comic.Hash)
		case item.unindexedComic != nil:
			hashes = append(hashes, item.unindexedComic.Hash)
		}
	}
	return folderPath, hashes
}

// setTileCover shows hash's cover on t: immediately from v.covers'
// cache if it's already been decoded, otherwise a grey placeholder
// while the decode runs in the background (see coverloader.go -- doing
// this synchronously here, as the old code did via t.image.File, is
// what used to freeze the whole window for as long as every visible
// tile's cover took to decode combined).
//
// t.coverHash records which comic t is currently trying to show;
// widget.GridWrap recycles tile instances as the grid scrolls, so by
// the time a background decode finishes, t may already have been
// reassigned to a different item. The callback checks coverHash still
// matches before applying the result, dropping it otherwise.
func (v *View) setTileCover(t *tile, hash string) {
	t.coverHash = hash
	if img, ok := v.covers.get(hash); ok {
		t.setCoverImage(img)
		return
	}
	t.setCoverPlaceholder()
	v.covers.setScale(v.win.Canvas().Scale())
	v.covers.load(hash, v.state.CoverPath(hash), func(img image.Image, ok bool) {
		v.dispatch(func() {
			if t.coverHash != hash {
				return
			}
			if ok {
				t.setCoverImage(img)
			} else {
				t.setCoverBroken()
			}
		})
	})
}

// setTileCoverUnindexed mirrors setTileCover, decoding an unindexed
// comic's own first page as its cover instead of reading a
// covers/<hash>.jpg file library.ydb hasn't generated yet. Same v.covers
// cache, keyed by the real hash, so it's reused once indexed for real.
func (v *View) setTileCoverUnindexed(t *tile, item *UnindexedComic) {
	t.coverHash = item.Hash
	if img, ok := v.covers.get(item.Hash); ok {
		t.setCoverImage(img)
		return
	}
	t.setCoverPlaceholder()
	v.covers.setScale(v.win.Canvas().Scale())
	path := v.state.UnindexedComicPath(item.FolderPath, item.Name)
	v.covers.loadArchiveCover(item.Hash, path, func(img image.Image, ok bool) {
		v.dispatch(func() {
			if t.coverHash != item.Hash {
				return
			}
			if ok {
				t.setCoverImage(img)
			} else {
				t.setCoverBroken()
			}
		})
	})
}

func (v *View) refreshTree() {
	v.scheduleLoadingIndicator()
	v.worker.Submit(func() (any, error) {
		folders, err := v.state.FolderTree()
		if err != nil {
			return nil, err
		}
		return BuildTree(folders)
	}, func(result any, err error) {
		v.dispatch(func() {
			nav := v.pendingNav
			v.pendingNav = nil
			if err != nil {
				v.loadingIndicator.Hide()
				dialog.ShowError(err, v.win)
				if nav != nil {
					nav.then(false)
				}
				return
			}
			root := result.(*Node)
			v.root = root
			v.path = []*Node{root}
			initial := v.initialFolderPath
			if nav != nil {
				initial = nav.path
			}
			chain := FindPathChain(root, initial)
			if chain != nil {
				v.path = chain
			}
			v.notifyFolderChanged()
			v.showBackdrop(v.path[len(v.path)-1])
			done := noDone
			if nav != nil {
				found := chain != nil
				done = func(err error, stillCurrent bool) { nav.then(found && err == nil && stillCurrent) }
			}
			v.refreshComicsAndGrid(true, done)
		})
	})
}

func (v *View) notifyFolderChanged() {
	v.onFolderChanged(v.path[len(v.path)-1].Path)
}

func (v *View) openFolder(n *Node) {
	v.enterFolder(func() {
		current := v.path[len(v.path)-1]
		v.folderChildMemory[current.Path] = n.Path
		v.path = append(v.path, n)
	})
}

func (v *View) openBreadcrumb(index int) {
	v.enterFolder(func() {
		v.path = v.path[:index+1]
	})
}

// enterFolder mutates v.path via mutatePath, then immediately renders
// the new folder -- from folderCache if visited before this session
// (instant, stale-while-revalidate), or a blank grid otherwise -- before
// kicking off refreshComicsAndGrid's fresh fetch in the background. A
// fetch landing for a folder no longer current updates folderCache but
// never the live display -- see refreshComicsAndGrid.
// loadingIndicatorDelay avoids a distracting flash on a fast folder
// fetch. A var, not a const, so tests can shrink it (see internal/reader's
// resizeDebounceDelay for the same pattern).
var loadingIndicatorDelay = 350 * time.Millisecond

// scheduleLoadingIndicator shows loadingIndicator after
// loadingIndicatorDelay, unless content has landed by then
// (v.cachedItems no longer nil).
func (v *View) scheduleLoadingIndicator() {
	time.AfterFunc(loadingIndicatorDelay, func() {
		v.dispatch(func() {
			if v.cachedItems == nil {
				v.loadingIndicator.Show()
			}
		})
	})
}

func (v *View) enterFolder(mutatePath func()) {
	v.enterFolderThen(mutatePath, noDone)
}

// enterFolderThen is enterFolder plus refreshComicsAndGrid's done callback.
func (v *View) enterFolderThen(mutatePath func(), done func(err error, stillCurrent bool)) {
	mutatePath()
	v.notifyFolderChanged()
	v.refreshBreadcrumb() // reflect the new v.path immediately, not just on a cache hit or once the fetch lands
	current := v.path[len(v.path)-1]
	v.showBackdrop(current)
	if cached, ok := v.folderCache[current.Path]; ok {
		v.applyFolderResult(current, cached)
	} else {
		v.allItems, v.cachedItems = nil, nil
		v.clearSelection()
		v.grid.Refresh()
		v.scheduleLoadingIndicator()
	}
	v.refreshComicsAndGrid(true, done)
}

// folderCacheCapacity bounds folderCache: the most recently fetched
// folders (each ~ its comics list) are kept for instant re-entry.
const folderCacheCapacity = 64

// cacheFolderResult stores r for path in folderCache, without r's
// folders/counts: those cover the whole library (~900 folders), and a
// copy per visited folder grew memory with every folder browsed. A cache
// hit keeps the tree/progress already loaded until the refetch lands.
func (v *View) cacheFolderResult(path string, r comicsAndCounts) {
	r.folders, r.counts, r.mangaFolders = nil, nil, nil
	if _, ok := v.folderCache[path]; ok {
		for i, p := range v.folderCacheOrder {
			if p == path {
				v.folderCacheOrder = append(v.folderCacheOrder[:i], v.folderCacheOrder[i+1:]...)
				break
			}
		}
	}
	v.folderCache[path] = r
	v.folderCacheOrder = append(v.folderCacheOrder, path)
	if len(v.folderCacheOrder) > folderCacheCapacity {
		delete(v.folderCache, v.folderCacheOrder[0])
		v.folderCacheOrder = v.folderCacheOrder[1:]
	}
}

// comicsAndCounts bundles refreshComicsAndGrid's fetches into one worker
// result -- Worker.Submit's result is a single any. Also what
// folderCache stores per folder path.
type comicsAndCounts struct {
	comics         []yacreader.Comic
	counts         map[int64]yacreader.ComicCounts
	resumeOK       bool
	resumeIsFolder bool
	resumeKey      string
	scan           localscan.Result
	// folders is the whole folder tree, refetched every call so
	// YACReaderLibrary rescans show up -- see remapPath.
	folders []yacreader.Folder
	// mangaFolders: see View.mangaFolders. nil keeps the current set.
	mangaFolders map[string]bool
}

// applyFolderResult applies r -- a comics/scan/tree fetch for current --
// to v's live state: rebuilds v.root and remaps v.path from r.folders
// (see remapPath), then comics/scan/folder-progress/grid/breadcrumb.
// Shared by refreshComicsAndGrid's completion callback and enterFolder's
// instant cache-hit path.
//
// Deliberately skips "select next unread in folder" -- a cache-hit's
// snapshot may have stale read state, and computing it from that then
// jumping the selection again once fresh data lands would flicker.
// Callers that want it run selectNextUnreadComic themselves afterward,
// only once real (non-cached) data has landed.
func (v *View) applyFolderResult(current *Node, r comicsAndCounts) {
	if r.folders != nil { // nil for a folderCache entry -- keep the current tree
		if newRoot, err := BuildTree(r.folders); err == nil {
			v.root = newRoot
			v.path = remapPath(newRoot, v.path)
		}
	}
	if r.mangaFolders != nil {
		v.mangaFolders = r.mangaFolders
	}
	v.comics = r.comics
	v.scan = r.scan
	if r.counts != nil && !current.Unindexed && v.root != nil {
		v.folderProgress = computeFolderProgress(v.root, r.counts)
	}
	v.refreshGrid()
	if v.selected < 0 {
		v.restoreRememberedChild(current.Path)
	}
	v.refreshBreadcrumb()
	v.refreshBookmarkButton()
	v.mangaIndicator.SetVisible(v.mangaFolders[current.Path])
}

// enteringFolder distinguishes refreshComicsAndGrid calls that should
// (re-)apply "Select next unread in folder" -- entering a folder, or
// returning to it from the Reader (View.Refresh) -- from in-place
// re-fetches (e.g. after a context-menu mark-read) that must leave the
// current selection alone.
//
// done runs once the fetch lands, on every outcome; stillCurrent is
// whether the folder was still the one shown.
func (v *View) refreshComicsAndGrid(enteringFolder bool, done func(err error, stillCurrent bool)) {
	current := v.path[len(v.path)-1]
	targetPath := current.Path
	v.worker.Submit(func() (any, error) {
		folders, err := v.state.FolderTree()
		if err != nil {
			return nil, err
		}
		mangaFolders, err := v.state.MangaFolders()
		if err != nil {
			return nil, err
		}

		if current.Unindexed {
			scan, err := v.state.ScanFolder(current.Path, nil, nil)
			if err != nil {
				return nil, err
			}
			return comicsAndCounts{scan: scan, folders: folders, mangaFolders: mangaFolders}, nil
		}

		comics, err := v.state.ComicsInFolder(current.ID)
		if err != nil {
			return nil, err
		}
		counts, err := v.state.FolderComicCounts()
		if err != nil {
			return nil, err
		}
		// order is (isFolder, key, ok, err) -- isFolder/ok are both bool,
		// so a swapped order compiles but binds the wrong value.
		resumeIsFolder, resumeKey, resumeOK, err := v.state.FolderResumeChild(current.Path)
		if err != nil {
			return nil, err
		}

		// knownDirs comes from the tree just refetched above, not
		// current's own (possibly stale) Children -- so a folder just
		// indexed by YACReaderLibrary isn't reported as unindexed here.
		knownDirs := map[string]bool{}
		if freshRoot, err := BuildTree(folders); err == nil {
			if freshCurrent := findNode(freshRoot, current.Path); freshCurrent != nil {
				for _, c := range freshCurrent.Children {
					knownDirs[c.Name] = true
				}
			}
		}
		knownFiles := make(map[string]bool, len(comics))
		for _, c := range comics {
			knownFiles[c.FileName] = true
		}
		scan, err := v.state.ScanFolder(current.Path, knownDirs, knownFiles)
		if err != nil {
			return nil, err
		}

		return comicsAndCounts{comics, counts, resumeOK, resumeIsFolder, resumeKey, scan, folders, mangaFolders}, nil
	}, func(result any, err error) {
		v.dispatch(func() {
			stillCurrent := len(v.path) > 0 && v.path[len(v.path)-1].Path == targetPath
			if err != nil {
				if stillCurrent {
					v.loadingIndicator.Hide()
				}
				dialog.ShowError(err, v.win)
				done(err, stillCurrent)
				return
			}
			r := result.(comicsAndCounts)
			v.cacheFolderResult(targetPath, r)
			// Only touch the live display if still on this folder --
			// otherwise this outdated result would flash over whatever's
			// actually being shown.
			if stillCurrent {
				v.applyFolderResult(current, r)
				// Only fresh data is trusted to place the "next unread"
				// cursor -- see applyFolderResult's doc comment.
				if enteringFolder && v.selectNextUnread {
					v.selectNextUnreadComic(r.resumeOK, r.resumeIsFolder, r.resumeKey)
				}
			}
			done(nil, stillCurrent)
		})
	})
}

// selectNextUnreadComic selects resumeSelectionIndex's target, computed
// in natural order, then located by identity in v.cachedItems' order.
func (v *View) selectNextUnreadComic(resumeOK, resumeIsFolder bool, resumeKey string) {
	natural := buildItems(v.path, v.comics, v.scan, false, v.hideDuplicateSeriesNames, v.hideFileExtensions)
	idx := resumeSelectionIndex(natural, v.folderProgress, resumeOK, resumeIsFolder, resumeKey)
	if idx < 0 {
		return
	}
	if i, ok := v.findItemIndex(keyOf(natural[idx])); ok {
		v.selectIndex(i)
	}
}

// NavigateToPath descends v.path to the folder whose Path equals path,
// if one exists in the already-loaded tree (see FindPathChain) -- a
// no-op otherwise (e.g. the folder was deleted/moved/renamed since a
// bookmark to it was saved). Used by cmd/longbox-reader's
// OnOpenBookmark handler when the bookmarked folder is in the library
// already open (no engine reopen needed); switching libraries first
// goes through openLibrary's own InitialFolderPath resolution instead,
// same mechanism as this app's startup.
func (v *View) NavigateToPath(path string) {
	if v.root == nil {
		return
	}
	chain := FindPathChain(v.root, path)
	if chain == nil {
		return
	}
	v.enterFolder(func() { v.path = chain })
}

// NavigateToPathThen is NavigateToPath plus a completion callback, called
// once path's items have loaded (ok true) or navigation failed (ok false:
// no such folder, load error, or navigated away first). Waits for the
// folder tree if it hasn't loaded yet (latest call wins).
func (v *View) NavigateToPathThen(path string, then func(ok bool)) {
	if v.root == nil {
		if v.pendingNav != nil {
			v.pendingNav.then(false)
		}
		v.pendingNav = &pendingNav{path: path, then: then}
		return
	}
	chain := FindPathChain(v.root, path)
	if chain == nil {
		then(false)
		return
	}
	v.enterFolderThen(func() { v.path = chain }, func(err error, stillCurrent bool) {
		then(err == nil && stillCurrent)
	})
}

// pendingNav is a NavigateToPathThen call waiting for the folder tree.
type pendingNav struct {
	path string
	then func(ok bool)
}

func noDone(error, bool) {}

// toggleBookmark is bookmarkBtn's tap handler: reports the current
// folder's Path to onToggleBookmark, which owns deciding add vs. remove
// (by checking its own bookmarks list) and reports the result back via
// SetBookmarks. A no-op if onToggleBookmark is nil, or if v.path is
// empty (shouldn't happen once the tree has loaded).
func (v *View) toggleBookmark() {
	if v.onToggleBookmark == nil || len(v.path) == 0 {
		return
	}
	v.onToggleBookmark(v.path[len(v.path)-1].Path)
}

// SetBookmarks updates the full bookmarks list (switcher popup section
// and bookmarkBtn's toolbar state) -- called by cmd/longbox-reader after
// any bookmark change: a toolbar toggle (see toggleBookmark), or a future
// edit-bookmarks dialog (todo item 17).
func (v *View) SetBookmarks(bookmarks []BookmarkEntry) {
	v.bookmarks = bookmarks
	v.refreshBookmarkButton()
}

// refreshBookmarkButton shows/hides bookmarkBtn (visible only while
// browsing inside a folder, hidden at the library root -- per the todo's
// own wording) and, while visible, sets its bookmarked state by checking
// whether the current folder's (LibraryDir, Path) appears in v.bookmarks.
// Called after every navigation (refreshComicsAndGrid) and after
// SetBookmarks.
func (v *View) refreshBookmarkButton() {
	if len(v.path) <= 1 {
		v.bookmarkBtn.Hide()
		return
	}
	v.bookmarkBtn.Show()
	current := v.path[len(v.path)-1]
	bookmarked := false
	for _, b := range v.bookmarks {
		if b.LibraryDir == v.activeLibraryDir && b.Path == current.Path {
			bookmarked = true
			break
		}
	}
	v.bookmarkBtn.SetBookmarked(bookmarked)
}

// restoreRememberedChild selects the child folder last descended into
// from parentPath, if any -- consulted only when refreshGrid's own
// same-folder identity preserve found nothing (v.selected < 0), which in
// practice means the current folder just changed. A no-op if nothing was
// ever remembered for parentPath, or if the remembered child no longer
// appears in the newly built cachedItems.
func (v *View) restoreRememberedChild(parentPath string) {
	childPath, ok := v.folderChildMemory[parentPath]
	if !ok {
		return
	}
	if idx, ok := v.findItemIndex(selectedItemKey{isFolder: true, folderPath: childPath}); ok {
		v.selectIndex(idx)
	}
}

func (v *View) refreshGrid() {
	v.loadingIndicator.Hide()
	priorKey, hadSelection := v.selectedKey()
	v.allItems = buildSortedItems(v.path, v.comics, v.scan, v.sortOrder, v.unreadFirst, v.hideDuplicateSeriesNames, v.hideFileExtensions)
	v.cachedItems = v.itemFilter().apply(v.allItems)
	v.clearSelection()
	if hadSelection {
		if idx, ok := v.findItemIndex(priorKey); ok {
			v.selectIndex(idx)
		}
	}
	v.grid.Refresh()
}

// itemFilter is the toolbar filter's current selection, as of now.
func (v *View) itemFilter() itemFilter {
	return newItemFilter(v.filter, v.folderProgress, time.Now())
}

// selectedKey returns the currently selected item's identity key, if
// v.selected points at a real item.
func (v *View) selectedKey() (selectedItemKey, bool) {
	if v.selected < 0 || v.selected >= len(v.cachedItems) {
		return selectedItemKey{}, false
	}
	return keyOf(v.cachedItems[v.selected]), true
}

// findItemIndex returns the index of the first item in cachedItems whose
// identity matches key.
func (v *View) findItemIndex(key selectedItemKey) (int, bool) {
	for i, item := range v.cachedItems {
		if keyOf(item) == key {
			return i, true
		}
	}
	return 0, false
}

// refreshBreadcrumb shows v.path in the breadcrumb row, reusing pooled
// buttons/separators. Rebuilding them each time needed
// v.outerTheme.Refresh() to theme the new widgets, but every
// ThemeOverride.Refresh registers a new theme scope, and Fyne caches a
// full parsed font set per scope, never freed -- ~4.7MB leaked per folder
// visited. A pooled widget keeps its scope, so the override is only
// refreshed when the pool grows (a new deepest level this session).
func (v *View) refreshBreadcrumb() {
	grew := false
	for len(v.crumbBtns) < len(v.path) {
		idx := len(v.crumbBtns)
		btn := widget.NewButton("", func() { v.openBreadcrumb(idx) })
		btn.Importance = widget.LowImportance
		v.crumbBtns = append(v.crumbBtns, btn)
		v.crumbSeps = append(v.crumbSeps, widget.NewLabel(">"))
		grew = true
	}

	objs := []fyne.CanvasObject{v.storageBtn}
	for i, n := range v.path {
		label := n.Name
		if i == 0 {
			label = v.libraryName
			if label == "" {
				label = "Library"
			}
		}
		if v.crumbBtns[i].Text != label {
			v.crumbBtns[i].SetText(label)
		}
		objs = append(objs, v.crumbBtns[i])
		if i < len(v.path)-1 {
			objs = append(objs, v.crumbSeps[i])
		}
	}
	v.breadcrumbRow.Objects = objs
	v.breadcrumbRow.Refresh()
	if grew {
		v.outerTheme.Refresh() // theme the new pool widgets -- see above
	}
}

// openLibrarySwitcher is v.storageBtn's tap handler: shows a popup menu
// (see buildLibrarySwitcherMenu) listing every configured library,
// anchored just below the storage icon. A no-op if onSwitchLibrary is
// nil -- unlike OnSettings (guarded inside librarySettingsButton's own
// Tapped, since it's stored as that widget's onTapped directly),
// v.storageBtn's onTapped is this bound method itself, always non-nil,
// so the nil-callback guard has to live in here instead.
func (v *View) openLibrarySwitcher() {
	if v.onSwitchLibrary == nil {
		return
	}
	onOpenBookmark := v.onOpenBookmark
	if onOpenBookmark == nil {
		onOpenBookmark = func(BookmarkEntry) {}
	}
	menu := buildLibrarySwitcherMenu(v.libraries, v.activeLibraryDir, v.bookmarks, v.onSwitchLibrary, onOpenBookmark)
	widget.ShowPopUpMenuAtRelativePosition(menu, v.win.Canvas(), fyne.NewPos(0, libraryStorageButtonSize), v.storageBtn)
}

// comicMenuLabelMarkRead/comicMenuLabelMarkUnread are the tile context
// menu's two possible actions' labels -- see comicMenuItems.
const (
	comicMenuLabelMarkRead   = "Mark as read"
	comicMenuLabelMarkUnread = "Mark as unread"
)

// comicMenuItems returns the tile context menu's items for c:
// "Mark as read" while c isn't already read, "Mark as unread" once c
// has progress (c.HasBeenOpened).
func comicMenuItems(c yacreader.Comic, onMarkRead, onClearProgress func()) []*fyne.MenuItem {
	return readMenuItems(c.Read, c.HasBeenOpened, onMarkRead, onClearProgress)
}

// unindexedComicMenuItems is comicMenuItems for an unindexed comic, where
// "has progress" is a local progress row (HasProgress).
func unindexedComicMenuItems(uc UnindexedComic, onMarkRead, onClearProgress func()) []*fyne.MenuItem {
	return readMenuItems(uc.HasProgress && uc.Read, uc.HasProgress, onMarkRead, onClearProgress)
}

func readMenuItems(read, hasProgress bool, onMarkRead, onClearProgress func()) []*fyne.MenuItem {
	var items []*fyne.MenuItem
	if !read {
		items = append(items, fyne.NewMenuItem(comicMenuLabelMarkRead, onMarkRead))
	}
	if hasProgress {
		items = append(items, fyne.NewMenuItem(comicMenuLabelMarkUnread, onClearProgress))
	}
	return items
}

const comicMenuLabelOpenFolder = "Open containing folder"

// showComicMenu shows c's tile context menu: comicMenuItems, then
// "Open containing folder".
func (v *View) showComicMenu(c yacreader.Comic, e *fyne.PointEvent) {
	items := comicMenuItems(c, func() { v.setRead(c, true) }, func() { v.clearProgress(c) })
	v.showMenuWithOpenFolder(items, func() { v.openContainingFolder(c) }, e)
}

// showUnindexedComicMenu is showComicMenu for an unindexed comic.
func (v *View) showUnindexedComicMenu(uc UnindexedComic, e *fyne.PointEvent) {
	items := unindexedComicMenuItems(uc, func() { v.setUnindexedRead(uc, true) }, func() { v.setUnindexedRead(uc, false) })
	v.showMenuWithOpenFolder(items, func() { v.openUnindexedContainingFolder(uc) }, e)
}

func (v *View) showMenuWithOpenFolder(items []*fyne.MenuItem, onOpenFolder func(), e *fyne.PointEvent) {
	if len(items) > 0 {
		items = append(items, fyne.NewMenuItemSeparator())
	}
	items = append(items, fyne.NewMenuItem(comicMenuLabelOpenFolder, onOpenFolder))
	menu := fyne.NewMenu("", items...)
	widget.NewPopUpMenu(menu, v.win.Canvas()).ShowAtPosition(e.AbsolutePosition)
}

// openContainingFolder opens c's folder in the OS file manager with c
// selected (see reveal.InFolder).
func (v *View) openContainingFolder(c yacreader.Comic) {
	v.revealOnWorker(func() (string, error) {
		path, ok, err := v.state.ComicArchivePath(c.Hash)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", fmt.Errorf("%s is no longer in the library", c.FileName)
		}
		return path, nil
	})
}

func (v *View) openUnindexedContainingFolder(uc UnindexedComic) {
	v.revealOnWorker(func() (string, error) {
		return v.state.UnindexedComicPath(uc.FolderPath, uc.Name), nil
	})
}

// revealOnWorker resolves a path and reveals it off the UI goroutine,
// showing any error in a dialog.
func (v *View) revealOnWorker(resolve func() (string, error)) {
	v.worker.Submit(func() (any, error) {
		path, err := resolve()
		if err != nil {
			return nil, err
		}
		return nil, v.revealInFolder(path)
	}, func(_ any, err error) {
		if err != nil {
			v.dispatch(func() { dialog.ShowError(err, v.win) })
		}
	})
}

// folderMenuLabelMarkRead/folderMenuLabelMarkUnread are the folder tile
// context menu's two possible actions' labels -- see folderMenuItems.
const (
	folderMenuLabelMarkRead   = "Mark folder as read"
	folderMenuLabelMarkUnread = "Mark folder as unread"
)

// folderMenuItems mirrors comicMenuItems, gated by p (the folder's own
// recursive progress) rather than a single comic's Read/HasBeenOpened:
// "Mark folder as read" while it isn't already 100% complete, "Mark
// folder as unread" once it has any progress at all.
func folderMenuItems(p folderProgress, onMarkRead, onMarkUnread func()) []*fyne.MenuItem {
	var items []*fyne.MenuItem
	if !(p.total > 0 && p.complete == p.total) {
		items = append(items, fyne.NewMenuItem(folderMenuLabelMarkRead, onMarkRead))
	}
	if p.complete > 0 {
		items = append(items, fyne.NewMenuItem(folderMenuLabelMarkUnread, onMarkUnread))
	}
	return items
}

// showFolderMenu shows folder's tile context menu, if it has any items
// to offer (folderMenuItems) -- a no-op otherwise, same as showComicMenu.
func (v *View) showFolderMenu(folder *Node, e *fyne.PointEvent) {
	p := v.folderProgress[folder.ID]
	items := folderMenuItems(p, func() { v.setFolderRead(folder, true) }, func() { v.setFolderRead(folder, false) })
	if len(items) == 0 {
		return
	}
	menu := fyne.NewMenu("", items...)
	widget.NewPopUpMenu(menu, v.win.Canvas()).ShowAtPosition(e.AbsolutePosition)
}

// setRead's local-cache update mirrors State.SetRead's own persisted
// effect exactly (see its doc comment): marking read also advances
// CurrentPage to the last page, and either direction sets
// HasBeenOpened (Checkpoint's WriteProgress always does, regardless of
// the read value). Without this, cachedItems would still carry the pre-read
// CurrentPage, and tapping this same tile again without an intervening
// folder navigation (which would otherwise Refresh() and re-fetch
// correct data) would feed that stale value into comic.Open, whose
// AdoptIfNotPending would then overwrite the correct last-page value
// State.SetRead just persisted.
func (v *View) setRead(c yacreader.Comic, read bool) {
	v.worker.Submit(func() (any, error) {
		return nil, v.state.SetRead(c, read)
	}, func(_ any, err error) {
		v.dispatch(func() {
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			for i := range v.comics {
				if v.comics[i].Hash == c.Hash {
					v.comics[i].Read = read
					v.comics[i].HasBeenOpened = true
					if read && v.comics[i].NumPages > 0 {
						v.comics[i].CurrentPage = v.comics[i].NumPages - 1
					}
					break
				}
			}
			v.refreshGrid()
		})
	})
}

// setUnindexedRead is unindexedComicMenuItems' action: read marks it read
// at its last page, !read clears its local progress entirely. Patches
// v.scan to match, like setRead does v.comics.
func (v *View) setUnindexedRead(uc UnindexedComic, read bool) {
	v.worker.Submit(func() (any, error) {
		if read {
			return nil, v.state.SetUnindexedRead(uc.Hash, uc.NumPages)
		}
		return nil, v.state.ClearUnindexedProgress(uc.Hash)
	}, func(_ any, err error) {
		v.dispatch(func() {
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			for i := range v.scan.Files {
				f := &v.scan.Files[i]
				if f.Hash != uc.Hash {
					continue
				}
				f.HasProgress, f.Read, f.CurrentPage = read, read, 0
				if read && f.NumPages > 0 {
					f.CurrentPage = f.NumPages - 1
				}
				break
			}
			v.refreshGrid()
		})
	})
}

// clearProgress is comicMenuItems' "Mark as unread" action: unlike
// setRead(c, false), which only flips the read flag, this resets the
// current page back to 0 too -- see State.ClearProgress's own doc
// comment for why it's a distinct call rather than an extra parameter
// on setRead.
func (v *View) clearProgress(c yacreader.Comic) {
	v.worker.Submit(func() (any, error) {
		return nil, v.state.ClearProgress(c)
	}, func(_ any, err error) {
		v.dispatch(func() {
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			for i := range v.comics {
				if v.comics[i].Hash == c.Hash {
					v.comics[i].Read = false
					v.comics[i].CurrentPage = 0
					v.comics[i].HasBeenOpened = false
					break
				}
			}
			v.refreshGrid()
		})
	})
}

// setFolderRead marks every comic in folder's subtree read or unread.
// Unlike setRead/clearProgress, this can touch comics well beyond
// v.comics (the currently displayed folder's own direct comics) --
// folder is a sibling in that same listing, not the folder being
// browsed -- so rather than hand-patching a local cache for a
// potentially large, recursively-affected set, this just re-fetches
// everything refreshComicsAndGrid already would (comics and folder
// progress alike).
func (v *View) setFolderRead(folder *Node, read bool) {
	v.worker.Submit(func() (any, error) {
		return nil, v.state.SetFolderRead(folder.ID, read)
	}, func(_ any, err error) {
		v.dispatch(func() {
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			v.refreshComicsAndGrid(false, noDone)
		})
	})
}
