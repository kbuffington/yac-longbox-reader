package library

import (
	"testing"

	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
)

func TestMangaIndicator_Hover_ShowsAndHidesTooltip(t *testing.T) {
	_ = test.NewApp()
	m := newMangaIndicator(true)
	m.SetVisible(true)
	test.NewTempWindow(t, container.NewStack(m, m.Layer()))

	m.MouseIn(nil)
	if !m.tooltip.Visible() {
		t.Fatal("no tooltip after MouseIn")
	}
	m.MouseOut()
	if m.tooltip.Visible() {
		t.Error("tooltip still shown after MouseOut")
	}

	m.MouseIn(nil)
	m.SetVisible(false)
	if m.tooltip.Visible() {
		t.Error("tooltip survived indicator hiding")
	}
}
