package library

import (
	"fmt"
	"image"
	"image/color"

	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"

	"longbox-reader/engine/backdrop"
)

// backdropTintAlpha is the tint overlay's opacity (0-255) over the folder
// backdrop image. Hand-tuned by eye.
const backdropTintAlpha = 0xD9

// backdropLoader is *backdrop.Store's surface, an interface so tests can
// inject a fake.
type backdropLoader interface {
	Load(hash, archivePath string) (image.Image, error)
}

// newBackdropLoader returns a real store caching under dir, or nil
// (backdrops off) if dir is empty.
func newBackdropLoader(dir string) backdropLoader {
	if dir == "" {
		return nil
	}
	return backdrop.NewStore(dir)
}

// newBackdropImage builds the hidden, fill-the-window backdrop layer.
func newBackdropImage() *canvas.Image {
	img := &canvas.Image{FillMode: canvas.ImageFillCover}
	img.Hide()
	return img
}

// backdropTintColor is the active background color (black in Black mode,
// the theme's own background otherwise) at backdropTintAlpha: dims the
// image toward black in Black mode and washes it out in White mode, so
// text stays readable either way.
func (v *View) backdropTintColor() color.Color {
	var bg color.Color = libraryDarkBackgroundColor
	if !v.blackBackground {
		bg = theme.Color(theme.ColorNameBackground)
	}
	r, g, b, _ := bg.RGBA()
	return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: backdropTintAlpha}
}

// setBackdrop shows img under the tint, or (nil) clears and hides both
// layers -- the tint too, so the no-backdrop look is unchanged.
func (v *View) setBackdrop(img image.Image) {
	if img == nil {
		v.backdropImage.Image = nil
		v.backdropImage.Refresh()
		v.backdropImage.Hide()
		v.backdropTint.Hide()
		return
	}
	v.backdropImage.Image = img
	v.backdropImage.Refresh()
	v.backdropImage.Show()
	v.backdropTint.Show()
}

// showBackdrop displays n's folder backdrop, called wherever v.path's tail
// changes. n.FirstChildHash is empty for the library root and unindexed
// folders -> no backdrop. While a new one loads the previous one stays up
// (a cache hit is one small JPEG decode; clearing first would flash).
// Latest request wins: a load landing after the user navigated on is
// dropped. No-op with backdrops off.
func (v *View) showBackdrop(n *Node) {
	if v.backdrops == nil {
		return
	}
	hash := n.FirstChildHash
	if hash == v.backdropWanted {
		return
	}
	v.backdropWanted = hash
	if hash == "" || v.backdropFailed[hash] {
		v.setBackdrop(nil)
		return
	}

	// The lookup stays on the engine worker like every other state call,
	// but Submit's callback runs *on* that goroutine, so the decode gets
	// its own goroutine rather than stalling other engine calls.
	v.worker.Submit(func() (any, error) {
		path, ok, err := v.state.ComicArchivePath(hash)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("no comic with hash %q", hash)
		}
		return path, nil
	}, func(result any, err error) {
		if err != nil {
			v.dispatch(func() { v.backdropLoaded(hash, nil, err) })
			return
		}
		path := result.(string)
		go func() {
			img, err := v.backdrops.Load(hash, path)
			v.dispatch(func() { v.backdropLoaded(hash, img, err) })
		}()
	})
}

// backdropLoaded applies a finished load on the UI goroutine. A failure is
// remembered for the session (even if stale) so revisiting doesn't reopen
// a known-bad archive; silent otherwise, never a dialog.
func (v *View) backdropLoaded(hash string, img image.Image, err error) {
	failed := err != nil || img == nil
	if failed {
		v.backdropFailed[hash] = true
	}
	if v.backdropWanted != hash {
		return
	}
	if failed {
		v.setBackdrop(nil)
		return
	}
	v.setBackdrop(img)
}
