package library

import (
	"errors"
	"image"
	"image/color"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/engineworker"
)

func (f *fakeEngine) ComicArchivePath(hash string) (string, bool, error) {
	f.comicArchivePathCalls = append(f.comicArchivePathCalls, hash)
	p, ok := f.archivePaths[hash]
	return p, ok, nil
}

// fakeBackdropLoader serves preset images by hash; hashes with no entry
// fail. A hash in block waits for its channel to close before returning.
type fakeBackdropLoader struct {
	images map[string]image.Image
	block  map[string]chan struct{}

	mu    sync.Mutex
	calls []string // "hash@archivePath", in completion order
}

func (f *fakeBackdropLoader) Load(hash, archivePath string) (image.Image, error) {
	if ch := f.block[hash]; ch != nil {
		<-ch
	}
	f.mu.Lock()
	f.calls = append(f.calls, hash+"@"+archivePath)
	img, ok := f.images[hash]
	f.mu.Unlock()
	if !ok {
		return nil, errors.New("no backdrop")
	}
	return img, nil
}

func (f *fakeBackdropLoader) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// backdropTestEngine: root -> A (first child a1) -> B (first child b1).
func backdropTestEngine() *fakeEngine {
	return &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A", FirstChildHash: "a1"},
			{ID: 3, ParentID: 2, Name: "B", Path: "/A/B", FirstChildHash: "b1"},
		},
		comics:       map[int64][]yacreader.Comic{},
		archivePaths: map[string]string{"a1": "/lib/A/A 1.cbz", "b1": "/lib/A/B/B 1.cbz"},
	}
}

// startBackdropTestView builds a View with loader as its backdrop source
// (nil = feature off) and drains startup's two dispatches. Assigning
// v.backdrops after newView is safe: it's only read from dispatched
// closures (run on this goroutine) and goroutines they start.
func startBackdropTestView(t *testing.T, engine *fakeEngine, loader backdropLoader) (*View, chan func()) {
	t.Helper()
	_ = test.NewApp()
	worker := engineworker.New()
	t.Cleanup(worker.Close)

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	v.backdrops = loader
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // folder tree load
	drainOne(t, pending) // root's comics load
	return v, pending
}

// drainQuiet runs dispatched closures until none arrives for d -- for
// asserting something did NOT change.
func drainQuiet(pending chan func(), d time.Duration) {
	for {
		select {
		case fn := <-pending:
			fn()
		case <-time.After(d):
			return
		}
	}
}

func TestNewView_BackdropLayersStartHidden(t *testing.T) {
	v, _ := startBackdropTestView(t, backdropTestEngine(), nil)

	if v.backdropImage.Visible() || v.backdropTint.Visible() {
		t.Error("backdrop image/tint should start hidden")
	}
	if v.backdropImage.FillMode != canvas.ImageFillCover {
		t.Errorf("backdropImage.FillMode = %v, want ImageFillCover", v.backdropImage.FillMode)
	}
}

func TestSetBlackBackground_UpdatesBackdropTint(t *testing.T) {
	v, _ := startBackdropTestView(t, backdropTestEngine(), nil)

	want := color.NRGBAModel.Convert(theme.Color(theme.ColorNameBackground)).(color.NRGBA)
	want.A = backdropTintAlpha
	if got := v.backdropTint.FillColor; got != want {
		t.Errorf("tint in White mode = %v, want the theme background at alpha %#x (%v)", got, backdropTintAlpha, want)
	}

	v.SetBlackBackground(true)
	if got, want := v.backdropTint.FillColor, (color.NRGBA{A: backdropTintAlpha}); got != want {
		t.Errorf("tint in Black mode = %v, want %v", got, want)
	}
}

func TestShowBackdrop_NilStore_NoRequests(t *testing.T) {
	engine := backdropTestEngine()
	v, pending := startBackdropTestView(t, engine, nil)

	v.activateItem(0) // enter "A"
	drainQuiet(pending, 100*time.Millisecond)

	if len(engine.comicArchivePathCalls) != 0 {
		t.Errorf("ComicArchivePath called %v with backdrops off", engine.comicArchivePathCalls)
	}
	if v.backdropImage.Visible() {
		t.Error("backdropImage visible with backdrops off")
	}
}

func TestShowBackdrop_EnteringFolder_ShowsItsBackdrop(t *testing.T) {
	imgA := image.NewRGBA(image.Rect(0, 0, 4, 4))
	loader := &fakeBackdropLoader{images: map[string]image.Image{"a1": imgA}}
	v, pending := startBackdropTestView(t, backdropTestEngine(), loader)

	v.activateItem(0) // enter "A"
	drainUntil(t, pending, func() bool { return v.backdropImage.Visible() })

	if v.backdropImage.Image != image.Image(imgA) {
		t.Error("backdropImage.Image is not A's backdrop")
	}
	if !v.backdropTint.Visible() {
		t.Error("backdropTint should show with the image")
	}
	if got := loader.callList(); len(got) != 1 || got[0] != "a1@/lib/A/A 1.cbz" {
		t.Errorf("loader calls = %v, want [a1@/lib/A/A 1.cbz]", got)
	}
}

func TestShowBackdrop_FolderWithoutHash_ClearsBackdrop(t *testing.T) {
	loader := &fakeBackdropLoader{images: map[string]image.Image{"a1": image.NewRGBA(image.Rect(0, 0, 4, 4))}}
	v, pending := startBackdropTestView(t, backdropTestEngine(), loader)
	v.activateItem(0) // enter "A"
	drainUntil(t, pending, func() bool { return v.backdropImage.Visible() })

	v.openBreadcrumb(0) // back to root: no FirstChildHash

	if v.backdropImage.Visible() || v.backdropTint.Visible() {
		t.Error("backdrop should be hidden at the root")
	}
	if v.backdropImage.Image != nil {
		t.Error("backdropImage.Image should be released at the root")
	}
}

func TestShowBackdrop_KeepsPreviousWhileNextLoads(t *testing.T) {
	imgA := image.NewRGBA(image.Rect(0, 0, 4, 4))
	imgB := image.NewRGBA(image.Rect(0, 0, 8, 8))
	releaseB := make(chan struct{})
	loader := &fakeBackdropLoader{
		images: map[string]image.Image{"a1": imgA, "b1": imgB},
		block:  map[string]chan struct{}{"b1": releaseB},
	}
	v, pending := startBackdropTestView(t, backdropTestEngine(), loader)
	v.activateItem(0) // enter "A"
	drainUntil(t, pending, func() bool { return v.backdropImage.Visible() })

	v.openFolder(v.path[len(v.path)-1].Children[0]) // enter "B"; its backdrop blocks
	drainQuiet(pending, 100*time.Millisecond)
	if !v.backdropImage.Visible() || v.backdropImage.Image != image.Image(imgA) {
		t.Error("A's backdrop should stay up while B's loads")
	}

	close(releaseB)
	drainUntil(t, pending, func() bool { return v.backdropImage.Image == image.Image(imgB) })
}

func TestShowBackdrop_StaleResultDropped(t *testing.T) {
	imgA := image.NewRGBA(image.Rect(0, 0, 4, 4))
	imgB := image.NewRGBA(image.Rect(0, 0, 8, 8))
	releaseA := make(chan struct{})
	loader := &fakeBackdropLoader{
		images: map[string]image.Image{"a1": imgA, "b1": imgB},
		block:  map[string]chan struct{}{"a1": releaseA},
	}
	v, pending := startBackdropTestView(t, backdropTestEngine(), loader)

	v.activateItem(0)                               // enter "A"; its backdrop load blocks
	v.openFolder(v.path[len(v.path)-1].Children[0]) // navigate on to "B" before A's lands
	drainUntil(t, pending, func() bool { return v.backdropImage.Visible() })
	if v.backdropImage.Image != image.Image(imgB) {
		t.Fatal("B's backdrop should be showing")
	}

	close(releaseA) // A's now-stale load completes
	drainQuiet(pending, 200*time.Millisecond)
	if v.backdropImage.Image != image.Image(imgB) {
		t.Error("stale A backdrop replaced B's")
	}
}

func TestShowBackdrop_LoadFailure_ClearsAndIsNotRetried(t *testing.T) {
	engine := backdropTestEngine()
	loader := &fakeBackdropLoader{images: map[string]image.Image{}} // every Load fails
	v, pending := startBackdropTestView(t, engine, loader)

	v.activateItem(0) // enter "A"
	drainUntil(t, pending, func() bool { return v.backdropFailed["a1"] })
	if v.backdropImage.Visible() {
		t.Error("backdrop visible after a failed load")
	}

	v.openBreadcrumb(0)
	drainQuiet(pending, 100*time.Millisecond)
	v.activateItem(0) // re-enter "A": must not retry a known-bad archive
	drainQuiet(pending, 100*time.Millisecond)

	if n := len(loader.callList()); n != 1 {
		t.Errorf("loader called %d times, want 1", n)
	}
	if n := len(engine.comicArchivePathCalls); n != 1 {
		t.Errorf("ComicArchivePath called %d times, want 1", n)
	}
}

func TestShowBackdrop_ComicNotInLibrary_TreatedAsFailure(t *testing.T) {
	engine := backdropTestEngine()
	engine.archivePaths = map[string]string{} // lookup finds nothing
	loader := &fakeBackdropLoader{images: map[string]image.Image{}}
	v, pending := startBackdropTestView(t, engine, loader)

	v.activateItem(0) // enter "A"
	drainUntil(t, pending, func() bool { return v.backdropFailed["a1"] })

	if v.backdropImage.Visible() {
		t.Error("backdrop visible though the comic wasn't found")
	}
	if n := len(loader.callList()); n != 0 {
		t.Errorf("loader called %d times, want 0 (no archive path)", n)
	}
}
