package reader

import (
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/engineworker"
)

// drainIdle runs dispatched UI updates until none arrive for 200ms --
// continuous mode's fetch count depends on geometry, so tests can't
// drainOne a fixed number of times.
func drainIdle(t *testing.T, pending chan func()) {
	t.Helper()
	for {
		select {
		case fn := <-pending:
			fn()
		case <-time.After(200 * time.Millisecond):
			return
		}
	}
}

// newContinuousTestView opens an n-page comic in pageMode, sized 100x300.
func newContinuousTestView(t *testing.T, n int, pageMode PageDisplayMode) (*View, *fakeEngine, chan func()) {
	t.Helper()
	_ = test.NewApp()
	worker := engineworker.New()
	t.Cleanup(worker.Close)
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(n)}
	v, pending := newTestViewWithPages(win, worker, engine, testPage(), pageMode, nil)
	v.continuous.Resize(fyne.NewSize(100, 300))
	drainIdle(t, pending)
	return v, engine, pending
}

func TestView_Continuous_OpensInContinuousAndFetchesPages(t *testing.T) {
	v, _, _ := newContinuousTestView(t, 10, PageDisplayContinuous)

	if v.pageArea.Visible() || !v.continuous.Visible() {
		t.Fatalf("pageArea visible=%v continuous visible=%v, want false/true", v.pageArea.Visible(), v.continuous.Visible())
	}
	if s := v.continuous.slots[0]; s == nil || s.img.Image == nil {
		t.Error("page 0 image not delivered")
	}
}

func TestView_Continuous_ScrollToBottom_SyncsLastPageAndMarksRead(t *testing.T) {
	v, engine, pending := newContinuousTestView(t, 5, PageDisplayContinuous)

	v.continuous.ScrollBy(1e6)
	drainIdle(t, pending)

	if engine.current != 4 || !engine.markReadCalled {
		t.Errorf("engine.current=%d markReadCalled=%v, want 4/true", engine.current, engine.markReadCalled)
	}
	if v.progressBar.currentLabel.Text != "5" {
		t.Errorf("progressBar label = %q, want %q", v.progressBar.currentLabel.Text, "5")
	}
}

func TestView_Continuous_DownAtBottom_ShowsBars(t *testing.T) {
	v, _, pending := newContinuousTestView(t, 3, PageDisplayContinuous)
	v.continuous.ScrollBy(1e6)
	drainIdle(t, pending)

	v.win.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyDown})

	if !v.barsShown {
		t.Error("Down at bottom did not show bars")
	}
}

func TestView_Continuous_DownKeyScrolls(t *testing.T) {
	v, _, _ := newContinuousTestView(t, 10, PageDisplayContinuous)

	v.win.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyDown})

	if want := continuousLineStep * 300; v.continuous.offset != want {
		t.Errorf("offset = %v, want %v", v.continuous.offset, want)
	}
}

func TestView_Continuous_RightKeyJumpsToNextPageTop(t *testing.T) {
	v, _, _ := newContinuousTestView(t, 10, PageDisplayContinuous)

	v.win.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyRight})

	if want := v.continuous.stack.tops[1]; v.continuous.offset != want {
		t.Errorf("offset = %v, want page 1 top %v", v.continuous.offset, want)
	}
}

func TestView_Continuous_EndKeyJumpsToLastPage(t *testing.T) {
	v, engine, pending := newContinuousTestView(t, 10, PageDisplayContinuous)

	v.win.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyEnd})
	drainIdle(t, pending)

	if engine.current != 9 {
		t.Errorf("engine.current = %d, want 9", engine.current)
	}
}

func TestView_Continuous_SwitchInAndOut(t *testing.T) {
	v, engine, pending := newContinuousTestView(t, 10, PageDisplaySingle)

	v.setPageDisplayMode(PageDisplayContinuous)
	drainIdle(t, pending)
	if v.pageArea.Visible() || !v.continuous.Visible() {
		t.Fatal("switching in: want continuous shown, pageArea hidden")
	}

	v.continuous.JumpToPage(3)
	drainIdle(t, pending)
	v.setPageDisplayMode(PageDisplaySingle)
	drainIdle(t, pending)

	if !v.pageArea.Visible() || v.continuous.Visible() {
		t.Fatal("switching out: want pageArea shown, continuous hidden")
	}
	if engine.current != 3 {
		t.Errorf("engine.current = %d, want 3 (continuous's page)", engine.current)
	}
	if len(v.continuous.slots) != 0 {
		t.Errorf("continuous still holds %d slots after switching out", len(v.continuous.slots))
	}
}

func TestView_Continuous_DisplayCapIsWidthBound(t *testing.T) {
	v, _, _ := newContinuousTestView(t, 3, PageDisplayContinuous)

	w, h := v.displayCapFor(fyne.NewSize(1000, 500))
	if w != 500 || h != 500*continuousCapHeightFactor {
		t.Errorf("displayCapFor = %d,%d want 500,%d", w, h, 500*continuousCapHeightFactor)
	}
}

func TestView_Continuous_HeldKeyAtBottom_DoesNotContinueToNextIssue(t *testing.T) {
	_ = test.NewApp()
	worker := engineworker.New()
	t.Cleanup(worker.Close)
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	skipped := false
	v, pending := newTestViewWithContinueToNextIssue(win, worker, engine, testPage(), PageDisplayContinuous, false, true, true, func() { skipped = true })
	v.continuous.Resize(fyne.NewSize(100, 300))
	v.continuous.ScrollBy(1e6)
	drainIdle(t, pending)
	key := v.win.Canvas().OnTypedKey()

	key(&fyne.KeyEvent{Name: fyne.KeyDown}) // fresh: shows bars
	if !v.barsShown {
		t.Fatal("first Down at bottom did not show bars")
	}
	key(&fyne.KeyEvent{Name: fyne.KeyDown}) // key repeat: swallowed
	drainIdle(t, pending)
	if skipped {
		t.Fatal("repeated Down continued to next issue, want swallowed")
	}

	v.lastContinuousInput = time.Now().Add(-time.Second)
	key(&fyne.KeyEvent{Name: fyne.KeyDown}) // fresh again: continues
	drainIdle(t, pending)
	if !skipped {
		t.Error("fresh Down with bars shown did not continue to next issue")
	}
}

func TestView_Continuous_SetWidth_ReportsCapsAndReflows(t *testing.T) {
	v, engine, pending := newContinuousTestView(t, 10, PageDisplayContinuous)
	var got ContinuousWidth = -1
	v.onContinuousWidthChanged = func(w ContinuousWidth) { got = w }

	v.topBar.widthDropdown.Choose(int(ContinuousWidthFull))
	// Checked before draining: newView's debounced startup resize would
	// otherwise overwrite the cap with the test window's own size.
	capW, capH := engine.lastDisplayCapW, engine.lastDisplayCapH
	drainIdle(t, pending)

	if got != ContinuousWidthFull {
		t.Errorf("onContinuousWidthChanged got %d, want Full", got)
	}
	if v.continuous.stack.width != 100 {
		t.Errorf("page width = %v, want 100", v.continuous.stack.width)
	}
	if capW != 100 || capH != 100*continuousCapHeightFactor {
		t.Errorf("SetDisplayCap(%d, %d), want (100, %d)", capW, capH, 100*continuousCapHeightFactor)
	}
	if !v.topBar.widthDropdown.Visible() || v.topBar.fitDropdown.Visible() {
		t.Error("continuous: want width dropdown shown, fit hidden")
	}
}

func TestView_Continuous_DefaultWidthIsHalf(t *testing.T) {
	v, _, _ := newContinuousTestView(t, 10, PageDisplayContinuous)
	if v.continuous.stack.width != 50 {
		t.Errorf("page width = %v, want 50", v.continuous.stack.width)
	}
}
