package reader

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
)

func TestPageArea_TapLeftHalf_InvokesOnLeft(t *testing.T) {
	var leftCalled, rightCalled bool
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, func() { leftCalled = true }, func() { rightCalled = true }, func() {})
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(200, 100))
	p.Resize(fyne.NewSize(200, 100))

	test.TapAt(p, fyne.NewPos(40, 50))

	if !leftCalled || rightCalled {
		t.Errorf("leftCalled = %v, rightCalled = %v, want left only", leftCalled, rightCalled)
	}
}

func TestPageArea_TapRightHalf_InvokesOnRight(t *testing.T) {
	var leftCalled, rightCalled bool
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, func() { leftCalled = true }, func() { rightCalled = true }, func() {})
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(200, 100))
	p.Resize(fyne.NewSize(200, 100))

	test.TapAt(p, fyne.NewPos(160, 50))

	if leftCalled || !rightCalled {
		t.Errorf("leftCalled = %v, rightCalled = %v, want right only", leftCalled, rightCalled)
	}
}

func TestPageArea_MouseIn_InvokesOnMouseMove(t *testing.T) {
	var moved bool
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, func() {}, func() {}, func() { moved = true })

	p.MouseIn(&desktop.MouseEvent{})

	if !moved {
		t.Error("MouseIn did not invoke onMouseMove")
	}
}

func TestPageArea_MouseMoved_InvokesOnMouseMove(t *testing.T) {
	var moved bool
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, func() {}, func() {}, func() { moved = true })

	p.MouseMoved(&desktop.MouseEvent{})

	if !moved {
		t.Error("MouseMoved did not invoke onMouseMove")
	}
}
