package library

import "fyne.io/fyne/v2"

// filterIconResource is a funnel glyph (Material Symbols "filter_alt",
// Apache 2.0) labeling the toolbar's filter dropdown -- Fyne's theme has
// no filter icon. Wrapped in theme.NewThemedResource at use, so it tints
// with the Library's foreground in both background modes.
var filterIconResource = fyne.NewStaticResource("libraryFilterFunnel.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#000000" d="M4.25 5.61C6.27 8.2 10 13 10 13v6c0 .55.45 1 1 1h2c.55 0 1-.45 1-1v-6s3.72-4.8 5.74-7.39A.998.998 0 0 0 18.95 4H5.04c-.83 0-1.3.95-.79 1.61z"/></svg>`))
