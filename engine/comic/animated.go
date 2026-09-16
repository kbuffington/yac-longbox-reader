package comic

import "strings"

// isAnimatedPageName reports whether name (an archive entry's path) is a
// GIF page -- every .gif page is treated as animated, regardless of
// whether it actually has more than one frame. See
// docs/superpowers/specs/2026-09-15-animated-gif-support-design.md.
func isAnimatedPageName(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), ".gif")
}
