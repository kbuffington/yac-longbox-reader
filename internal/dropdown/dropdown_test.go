package dropdown

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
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

func TestDropdown_LeadingIcon_OnButtonOnly(t *testing.T) {
	_ = test.NewApp()
	d := New([]string{"1 page", "2 pages"}, 0, Dark, true, nil)
	_ = test.NewTempWindow(t, d)
	before := d.MinSize().Width

	d.SetLeadingIcon(theme.SearchIcon())

	if !d.leadIcon.Visible() || d.MinSize().Width <= before {
		t.Errorf("leading icon visible=%v width %v -> %v, want visible and wider", d.leadIcon.Visible(), before, d.MinSize().Width)
	}
	if d.label.Position().X <= d.leadIcon.Position().X {
		t.Errorf("label x %v not after icon x %v", d.label.Position().X, d.leadIcon.Position().X)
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
