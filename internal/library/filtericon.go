package library

import "fyne.io/fyne/v2"

// Funnel glyphs (Bootstrap Icons "funnel"/"funnel-fill", MIT) labeling the
// toolbar's filter dropdown -- Fyne's theme has no filter icon. The
// outline shows while nothing is filtered (Everything), the filled one
// while a filter is active. Shown inside the dropdown's button, which
// tints them with its palette.
var (
	// filterIconOutline = fyne.NewStaticResource("libraryFilterFunnelOutline.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#000000" d="M7 6h10l-5.01 6.3L7 6zm-2.75-.39C6.27 8.2 10 13 10 13v6c0 .55.45 1 1 1h2c.55 0 1-.45 1-1v-6s3.72-4.8 5.74-7.39c.51-.66.04-1.61-.79-1.61H5.04c-.83 0-1.3.95-.79 1.61z"/></svg>`))
	filterIconOutline = fyne.NewStaticResource("libraryFilterFunnelOutline.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="#000000" class="bi bi-funnel" viewBox="0 0 16 16" height="16" width="16"><path d="M1.5 1.5A0.5 0.5 0 0 1 2 1h12a0.5 0.5 0 0 1 0.5 0.5v2a0.5 0.5 0 0 1 -0.128 0.334L10 8.692V13.5a0.5 0.5 0 0 1 -0.342 0.474l-3 1A0.5 0.5 0 0 1 6 14.5V8.692L1.628 3.834A0.5 0.5 0 0 1 1.5 3.5zm1 0.5v1.308l4.372 4.858A0.5 0.5 0 0 1 7 8.5v5.306l2 -0.666V8.5a0.5 0.5 0 0 1 0.128 -0.334L13.5 3.308V2z" stroke-width="1"></path></svg>`))
	filterIconFilled  = fyne.NewStaticResource("libraryFilterFunnel.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="#000000" class="bi bi-funnel-fill" viewBox="0 0 16 16" height="16" width="16"><path d="M1.5 1.5A0.5 0.5 0 0 1 2 1h12a0.5 0.5 0 0 1 0.5 0.5v2a0.5 0.5 0 0 1 -0.128 0.334L10 8.692V13.5a0.5 0.5 0 0 1 -0.342 0.474l-3 1A0.5 0.5 0 0 1 6 14.5V8.692L1.628 3.834A0.5 0.5 0 0 1 1.5 3.5z"></path></svg>`))
)

// filterIcons are the dropdown's per-option icons, in filterOptions order.
func filterIcons() []fyne.Resource {
	icons := make([]fyne.Resource, len(filterOptions))
	for i := range icons {
		icons[i] = filterIconFilled
	}
	icons[filterEverything] = filterIconOutline
	return icons
}
