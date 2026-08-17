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

// Colors match the approved design exactly (see the visual brainstorm
// session referenced in the commit that added this file): a warm
// off-white canvas, a slightly lighter box body with a darker cream
// border/fold-line, and a near-black cutout.
var (
	colorCanvas = color.NRGBA{R: 0xef, G: 0xe9, B: 0xde, A: 0xff}
	colorBox    = color.NRGBA{R: 0xf7, G: 0xf2, B: 0xe8, A: 0xff}
	colorBorder = color.NRGBA{R: 0xc9, G: 0xc0, B: 0xac, A: 0xff}
	colorCutout = color.NRGBA{R: 0x2a, G: 0x26, B: 0x22, A: 0xff}
)

// drawIcon renders the design into a size x size canvas. Every
// coordinate below is that same design at its original 160x160 scale
// (see the approved brainstorm mockup), just multiplied by s = size/160
// -- so the box's portrait proportions, fold-line position, and the
// cutout's centering all stay identical at every output size.
func drawIcon(size int) *gg.Context {
	dc := gg.NewContext(size, size)
	s := float64(size) / 160

	dc.SetColor(colorCanvas)
	dc.DrawRoundedRectangle(0, 0, float64(size), float64(size), 28*s)
	dc.Fill()

	boxX, boxY, boxW, boxH, boxR := 22*s, 10*s, 116*s, 140*s, 10*s
	dc.SetColor(colorBox)
	dc.DrawRoundedRectangle(boxX, boxY, boxW, boxH, boxR)
	dc.FillPreserve()
	dc.SetColor(colorBorder)
	dc.SetLineWidth(2 * s)
	dc.Stroke()

	dc.SetColor(colorBorder)
	dc.SetLineWidth(2 * s)
	dc.DrawLine(boxX, 34*s, boxX+boxW, 34*s)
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
