package library

import (
	"fmt"
	"image"
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"

	"longbox-reader/engine/backdrop"
)

// backdropTintAlpha is the tint overlay's opacity (0-255) over the folder
// backdrop image.
const backdropTintAlpha = 0xD9

// backdropFadeDuration is how long a newly shown backdrop takes to fade
// in -- see setBackdrop.
const backdropFadeDuration = 2 * time.Second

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

// backdropTintColor is backdropTintColorAt at the full backdropTintAlpha --
// the tint's resting (not mid-fade) opacity.
func (v *View) backdropTintColor() color.Color {
	return v.backdropTintColorAt(backdropTintAlpha)
}

// backdropTintColorAt is the active background color (black in Black
// mode, the theme's own background otherwise) at the given alpha: dims
// the image toward black in Black mode and washes it out in White mode,
// so text stays readable either way. A separate alpha parameter (rather
// than always backdropTintAlpha) lets the fade-in animation share this
// color logic while ramping its own opacity.
func (v *View) backdropTintColorAt(alpha uint8) color.Color {
	var bg color.Color = libraryDarkBackgroundColor
	if !v.blackBackground {
		bg = theme.Color(theme.ColorNameBackground)
	}
	r, g, b, _ := bg.RGBA()
	return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: alpha}
}

// backdropFadeTranslucency is canvas.Image.Translucency (0 opaque, 1
// invisible) at progress (0 at fade start, 1 at fade end).
func backdropFadeTranslucency(progress float32) float64 {
	return float64(1 - progress)
}

// setBackdrop shows img, its backdropImage layer fading in over
// backdropFadeDuration, or (nil) clears and hides both layers immediately
// -- only an appearing backdrop fades, not a disappearing one.
// backdropTint is set to its full resting alpha immediately and is never
// touched by the fade -- only the image itself ramps in. Any fade already
// in flight (a folder change landing before the previous one finished) is
// stopped first, so the two don't fight over backdropImage's state.
func (v *View) setBackdrop(img image.Image) {
	if v.backdropFade != nil {
		v.backdropFade.Stop()
		v.backdropFade = nil
	}
	if img == nil {
		v.backdropImage.Image = nil
		v.backdropImage.Refresh()
		v.backdropImage.Hide()
		v.backdropTint.Hide()
		return
	}

	v.backdropImage.Image = img
	v.backdropImage.Translucency = backdropFadeTranslucency(0)
	v.backdropImage.Refresh()
	v.backdropImage.Show()
	v.backdropTint.FillColor = v.backdropTintColor()
	v.backdropTint.Refresh()
	v.backdropTint.Show()

	v.backdropFade = fyne.NewAnimation(backdropFadeDuration, func(progress float32) {
		v.backdropImage.Translucency = backdropFadeTranslucency(progress)
		v.backdropImage.Refresh()
	})
	v.backdropFade.Start()
}

// backdropHashFor returns n's own FirstChildHash, or (root's is always
// empty -- see yacreader.Folder.FirstChildHash) the first non-empty one
// found walking n.Children. "" if the subtree has no comics at all.
func backdropHashFor(n *Node) string {
	if n.FirstChildHash != "" {
		return n.FirstChildHash
	}
	for _, c := range n.Children {
		if hash := backdropHashFor(c); hash != "" {
			return hash
		}
	}
	return ""
}

// showBackdrop displays n's folder backdrop (see backdropHashFor), called
// wherever v.path's tail changes. While a new one loads the previous one
// stays up (a cache hit is one small JPEG decode; clearing first would
// flash). Latest request wins: a load landing after the user navigated on
// is dropped. No-op with backdrops off.
func (v *View) showBackdrop(n *Node) {
	if v.backdrops == nil {
		return
	}
	hash := backdropHashFor(n)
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
