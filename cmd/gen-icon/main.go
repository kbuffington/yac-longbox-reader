// Command gen-icon renders the app icon (a longbox's end panel -- cream
// box body, a fold line marking the lid seam, and a centered stadium-
// shaped hand-hold cutout) and writes it out as PNGs at every size
// Windows needs, plus a packed multi-resolution icon.ico.
//
// This is a dev-time tool, not part of the shipped app: run it again
// only when the icon design itself changes, then commit the regenerated
// files in cmd/longbox-reader/icon/ (see that package's own icon.go for
// how the 256px PNG gets embedded into the running app, and README.md
// in this directory -- if one exists -- for the resource.syso step that
// embeds icon.ico into the .exe itself).
//
//	go run ./cmd/gen-icon
package main

import (
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"

	"github.com/fogleman/gg"
)

// iconSizes are every pixel size the generated PNGs/icon.ico need to
// cover: 16/32/48 for classic Explorer icon views, 64/128 for larger
// Explorer/Start Menu tiles, 256 for both the modern Windows icon
// convention and the app's own runtime taskbar/title-bar icon (see
// cmd/longbox-reader/icon.go).
var iconSizes = []int{16, 32, 48, 64, 128, 256}

// Colors match the approved design, darkened once from the original
// brainstorm mockup (see the visual brainstorm session referenced in
// the commit that added this file): the box body stays a light cream,
// but its border/fold-line was darkened from a barely-there #c9c0ac to
// this deeper warm brown -- the original was unreadable once shrunk to
// taskbar/Explorer sizes. The cutout stays near-black.
var (
	colorBox    = color.NRGBA{R: 0xf7, G: 0xf2, B: 0xe8, A: 0xff}
	colorBorder = color.NRGBA{R: 0x7a, G: 0x6f, B: 0x57, A: 0xff}
	colorCutout = color.NRGBA{R: 0x2a, G: 0x26, B: 0x22, A: 0xff}
)

// drawIcon renders the design into a size x size canvas. Every
// coordinate below is that same design at its original 160x160 scale
// (see the approved brainstorm mockup), just multiplied by s = size/160
// -- so the box's portrait proportions, fold-line position, and the
// cutout's centering all stay identical at every output size.
//
// The canvas itself is left fully transparent (gg.NewContext's default
// -- nothing is drawn or cleared before the box) rather than filled with
// a background color: a solid canvas rectangle behind the box's own
// rounded corners just added visible "muddy" fill around the box's true
// silhouette at most render sizes, particularly once composited onto a
// taskbar/title-bar that isn't that exact background color anyway.
func drawIcon(size int) *gg.Context {
	dc := gg.NewContext(size, size)
	s := float64(size) / 160

	boxX, boxY, boxW, boxH, boxR := 22*s, 10*s, 116*s, 140*s, 10*s
	// borderWidth is floored at 1.5px absolute, not left as a pure 4*s
	// proportional scale: at size=32, 4*s alone comes out to 0.8px, a
	// sub-pixel stroke width that rasterizes as a shimmering, uneven
	// line rather than a clean one -- confirmed by comparing a zoomed
	// crop of icon-32.png (visibly wavy sides) against icon-256.png
	// (clean) at the same 4*s formula. A hairline stroke this thin just
	// doesn't rasterize reliably; flooring it trades a little bit of
	// "proportionally correct" thinness for a border that actually
	// looks straight at every size.
	borderWidth := math.Max(4*s, 1.5)
	dc.SetColor(colorBox)
	dc.DrawRoundedRectangle(boxX, boxY, boxW, boxH, boxR)
	dc.FillPreserve()
	dc.SetColor(colorBorder)
	dc.SetLineWidth(borderWidth)
	dc.Stroke()

	// The fold line's endpoints are inset by half the border width so
	// its own stroke -- which extends half its width past each endpoint,
	// same as any stroked line segment -- lands exactly on the border's
	// centerline instead of poking out past it. Without this, the fold
	// line visibly overshoots the box's rounded corners into little
	// square nubs (subtle at 256px, glaring by 32px).
	dc.SetColor(colorBorder)
	dc.SetLineWidth(borderWidth)
	dc.DrawLine(boxX+borderWidth/2, 34*s, boxX+boxW-borderWidth/2, 34*s)
	dc.Stroke()

	pillX, pillY, pillW, pillH := 50*s, 64*s, 60*s, 32*s
	dc.SetColor(colorCutout)
	dc.DrawRoundedRectangle(pillX, pillY, pillW, pillH, pillH/2)
	dc.Fill()

	return dc
}

func main() {
	outDir := filepath.Join("cmd", "longbox-reader", "icon")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}

	icoImages := make([]icoImage, 0, len(iconSizes))
	for _, size := range iconSizes {
		dc := drawIcon(size)

		pngPath := filepath.Join(outDir, fmt.Sprintf("icon-%d.png", size))
		if err := dc.SavePNG(pngPath); err != nil {
			fmt.Fprintln(os.Stderr, "error saving", pngPath, ":", err)
			os.Exit(1)
		}
		fmt.Println("wrote", pngPath)

		png, err := encodePNG(dc)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error encoding PNG for ico:", err)
			os.Exit(1)
		}
		icoImages = append(icoImages, icoImage{size: size, png: png})
	}

	icoPath := filepath.Join(outDir, "icon.ico")
	if err := writeICO(icoPath, icoImages); err != nil {
		fmt.Fprintln(os.Stderr, "error writing", icoPath, ":", err)
		os.Exit(1)
	}
	fmt.Println("wrote", icoPath)
}
