package dropdown

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

func TestNewDropdown_InitialState(t *testing.T) {
	_ = test.NewApp()
	d := New([]string{"1 page", "2 pages"}, 0, Dark, true, nil)

	if d.Selected != 0 {
		t.Errorf("Selected = %d, want 0", d.Selected)
	}
	if d.label.Text != "1 page" {
		t.Errorf("label.Text = %q, want %q", d.label.Text, "1 page")
	}
}

func TestNewDropdown_InitialState_SecondOption(t *testing.T) {
	_ = test.NewApp()
	d := New([]string{"1 page", "2 pages"}, 1, Dark, true, nil)

	if d.label.Text != "2 pages" {
		t.Errorf("label.Text = %q, want %q", d.label.Text, "2 pages")
	}
}

func TestDropdown_MinSize_SameRegardlessOfSelected(t *testing.T) {
	_ = test.NewApp()
	a := New([]string{"1 page", "2 pages"}, 0, Dark, true, nil)
	b := New([]string{"1 page", "2 pages"}, 1, Dark, true, nil)

	if a.MinSize() != b.MinSize() {
		t.Errorf("MinSize() differs by Selected: %v (index 0) vs %v (index 1), want equal (fixed-width contract)", a.MinSize(), b.MinSize())
	}
}

func TestDropdown_Tapped_OpensPopup(t *testing.T) {
	_ = test.NewApp()
	d := New([]string{"1 page", "2 pages"}, 0, Dark, true, nil)
	_ = test.NewTempWindow(t, d)

	d.Tapped(&fyne.PointEvent{})

	if !d.open {
		t.Fatal("open = false after Tapped, want true")
	}
	if len(d.rows) != 2 {
		t.Fatalf("len(rows) = %d, want 2", len(d.rows))
	}
}

func TestDropdown_TapRow_SelectsAndFiresOnChangedAndCloses(t *testing.T) {
	_ = test.NewApp()
	var got []int
	d := New([]string{"1 page", "2 pages"}, 0, Dark, true, func(i int) { got = append(got, i) })
	_ = test.NewTempWindow(t, d)

	d.Tapped(&fyne.PointEvent{})
	d.rows[1].Tapped(&fyne.PointEvent{})

	if d.Selected != 1 {
		t.Errorf("Selected = %d, want 1", d.Selected)
	}
	if len(got) != 1 || got[0] != 1 {
		t.Errorf("OnChanged calls = %v, want [1]", got)
	}
	if d.open {
		t.Error("open = true after selecting a row, want false")
	}
}

func TestDropdown_TapRow_SameSelection_DoesNotFireOnChanged(t *testing.T) {
	_ = test.NewApp()
	called := false
	d := New([]string{"1 page", "2 pages"}, 0, Dark, true, func(int) { called = true })
	_ = test.NewTempWindow(t, d)

	d.Tapped(&fyne.PointEvent{})
	d.rows[0].Tapped(&fyne.PointEvent{})

	if called {
		t.Error("OnChanged was called for selecting the already-current option")
	}
}

func TestDropdown_Keyboard_OpenNavigateCommit(t *testing.T) {
	_ = test.NewApp()
	var got int
	called := false
	d := New([]string{"1 page", "2 pages"}, 0, Dark, true, func(i int) { called = true; got = i })
	_ = test.NewTempWindow(t, d)

	d.FocusGained()
	d.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter})
	if !d.open {
		t.Fatal("open = false after Enter while focused, want true")
	}

	d.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	if d.highlighted != 1 {
		t.Fatalf("highlighted = %d after Down, want 1", d.highlighted)
	}
	if d.Selected != 0 {
		t.Fatalf("Selected = %d after Down (before commit), want unchanged 0", d.Selected)
	}

	d.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter})
	if d.open {
		t.Error("open = true after Enter commits, want false")
	}
	if d.Selected != 1 {
		t.Errorf("Selected = %d after commit, want 1", d.Selected)
	}
	if !called || got != 1 {
		t.Errorf("OnChanged called = %v with %v, want true with 1", called, got)
	}
}

func TestDropdown_Escape_ClosesWithoutChangingSelected(t *testing.T) {
	_ = test.NewApp()
	called := false
	d := New([]string{"1 page", "2 pages"}, 0, Dark, true, func(int) { called = true })
	_ = test.NewTempWindow(t, d)

	d.FocusGained()
	d.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter})
	d.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	d.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})

	if d.open {
		t.Error("open = true after Escape, want false")
	}
	if d.Selected != 0 {
		t.Errorf("Selected = %d after Escape, want unchanged 0", d.Selected)
	}
	if called {
		t.Error("OnChanged was called on Escape, want no call")
	}
}

func TestDropdown_FocusLost_ClosesPopupWithoutChangingSelected(t *testing.T) {
	_ = test.NewApp()
	d := New([]string{"1 page", "2 pages"}, 0, Dark, true, nil)
	_ = test.NewTempWindow(t, d)

	d.Tapped(&fyne.PointEvent{})
	if !d.open {
		t.Fatal("setup: open = false after Tapped, want true")
	}

	d.FocusLost()

	if d.open {
		t.Error("open = true after FocusLost, want false")
	}
	if d.Selected != 0 {
		t.Errorf("Selected = %d after FocusLost, want unchanged 0", d.Selected)
	}
}

func TestDropdown_Hover_ShowsAndHidesBorder(t *testing.T) {
	_ = test.NewApp()
	d := New([]string{"1 page", "2 pages"}, 0, Dark, true, nil)

	d.MouseIn(nil)
	if d.btnBg.StrokeWidth == 0 {
		t.Error("btnBg.StrokeWidth = 0 while hovered, want a visible hover border")
	}

	d.MouseOut()
	if d.btnBg.StrokeWidth != 0 {
		t.Errorf("btnBg.StrokeWidth = %v after MouseOut, want 0", d.btnBg.StrokeWidth)
	}
}

func TestDropdown_OptionIcons_OnButtonOnly(t *testing.T) {
	_ = test.NewApp()
	d := New([]string{"1 page", "2 pages"}, 0, Dark, true, nil)
	_ = test.NewTempWindow(t, d)
	before := d.MinSize().Width

	d.SetOptionIcons([]fyne.Resource{theme.SearchIcon(), theme.HomeIcon()})

	if !d.leadIcon.Visible() || d.MinSize().Width <= before {
		t.Errorf("icon visible=%v width %v -> %v, want visible and wider", d.leadIcon.Visible(), before, d.MinSize().Width)
	}
	if d.label.Position().X <= d.leadIcon.Position().X {
		t.Errorf("label x %v not after icon x %v", d.label.Position().X, d.leadIcon.Position().X)
	}
	if d.LeadingIcon() != theme.SearchIcon() {
		t.Error("LeadingIcon isn't option 0's icon")
	}
	d.Choose(1)
	if d.LeadingIcon() != theme.HomeIcon() || d.leadIcon.Resource != d.tinted[1] {
		t.Error("after Choose(1), shown icon isn't option 1's")
	}
	d.Tapped(&fyne.PointEvent{})
	for _, r := range d.rows {
		for _, o := range r.CreateRenderer().Objects() {
			if _, isImage := o.(*canvas.Image); isImage {
				t.Fatal("list row contains an image, want text only")
			}
		}
	}
}

// Icons keep their own aspect at full height, and the button reserves the
// widest, so switching options doesn't resize it.
func TestDropdown_OptionIcons_WidthStable(t *testing.T) {
	_ = test.NewApp()
	narrow := fyne.NewStaticResource("n.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 16"><path d="M0 0h8v16H0z"/></svg>`))
	wide := fyne.NewStaticResource("w.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 16"><path d="M0 0h32v16H0z"/></svg>`))
	d := New([]string{"a", "b"}, 0, Dark, false, nil)
	w := test.NewTempWindow(t, d)
	d.SetOptionIcons([]fyne.Resource{narrow, wide})
	w.Resize(d.MinSize().AddWidthHeight(40, 20))
	width0, icon0 := d.MinSize().Width, d.leadIcon.Size()

	d.Choose(1)
	if d.MinSize().Width != width0 {
		t.Errorf("MinSize width changed %v -> %v", width0, d.MinSize().Width)
	}
	icon1 := d.leadIcon.Size()
	if icon0.Height != icon1.Height || icon1.Width != 4*icon0.Width {
		t.Errorf("icon sizes %v then %v, want equal heights and 4x width", icon0, icon1)
	}
}

func TestDropdown_Open_ClearsButtonOutline(t *testing.T) {
	_ = test.NewApp()
	d := New([]string{"1 page", "2 pages"}, 0, Dark, true, nil)
	_ = test.NewTempWindow(t, d)

	d.MouseIn(nil)
	d.Tapped(&fyne.PointEvent{})
	if d.btnBg.StrokeWidth != 0 {
		t.Errorf("btnBg.StrokeWidth = %v while open, want 0", d.btnBg.StrokeWidth)
	}
	d.Choose(1)
	if d.btnBg.StrokeWidth == 0 {
		t.Error("hover outline not restored after closing while still hovered")
	}
}

func TestDropdown_Popup_CenteredUnderButton(t *testing.T) {
	_ = test.NewApp()
	d := New([]string{"A-Z", "Date Added (recent first)"}, 0, Dark, true, nil)
	d.SetOptionIcons([]fyne.Resource{theme.MenuIcon(), theme.MenuIcon()})
	w := test.NewTempWindow(t, container.NewCenter(d))
	w.Resize(fyne.NewSize(800, 600))

	d.Tapped(&fyne.PointEvent{})

	drv := fyne.CurrentApp().Driver()
	btnCenter := drv.AbsolutePositionForObject(d).X + d.Size().Width/2
	content := d.popUp.Content
	popCenter := drv.AbsolutePositionForObject(content).X + content.Size().Width/2
	if diff := popCenter - btnCenter; diff < -1 || diff > 1 {
		t.Errorf("popup center x = %v, button center x = %v, want equal", popCenter, btnCenter)
	}
}

func TestDropdown_Popup_ClampedToWindowLeftEdge(t *testing.T) {
	_ = test.NewApp()
	d := New([]string{"A", "A much longer option than the button"}, 0, Dark, false, nil)
	w := test.NewTempWindow(t, container.NewHBox(d, layout.NewSpacer()))
	w.Resize(fyne.NewSize(800, 600))
	d.Resize(fyne.NewSize(20, d.MinSize().Height)) // narrower than the list

	d.Tapped(&fyne.PointEvent{})

	if x := fyne.CurrentApp().Driver().AbsolutePositionForObject(d.popUp.Content).X; x < 0 {
		t.Errorf("popup content x = %v, want >= 0 (inside the window)", x)
	}
}
