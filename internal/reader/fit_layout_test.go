package reader

import (
	"image"
	"testing"

	"fyne.io/fyne/v2"
)

func rectImg(w, h int) image.Image { return image.NewRGBA(image.Rect(0, 0, w, h)) }

func assertRect(t *testing.T, name string, got fitRect, x, y, w, h float32) {
	t.Helper()
	want := fitRect{fyne.NewPos(x, y), fyne.NewSize(w, h)}
	if got != want {
		t.Errorf("%s = %+v, want %+v", name, got, want)
	}
}

func TestFitSpread_Height_WidePageOverflows(t *testing.T) {
	r := fitSpread(FitHeight, fyne.NewSize(100, 100), rectImg(200, 100), nil, false)
	assertRect(t, "left", r.left, 0, 0, 200, 100)
	if r.content != fyne.NewSize(200, 100) {
		t.Errorf("content = %v", r.content)
	}
}

func TestFitSpread_Height_NarrowPageCentered(t *testing.T) {
	r := fitSpread(FitHeight, fyne.NewSize(100, 100), rectImg(50, 100), nil, false)
	assertRect(t, "left", r.left, 25, 0, 50, 100)
	if r.content != fyne.NewSize(100, 100) {
		t.Errorf("content = %v", r.content)
	}
}

func TestFitSpread_Height_TwoPagesTouchAtSeam(t *testing.T) {
	r := fitSpread(FitHeight, fyne.NewSize(100, 100), rectImg(80, 100), rectImg(60, 100), true)
	assertRect(t, "left", r.left, 0, 0, 80, 100)
	assertRect(t, "right", r.right, 80, 0, 60, 100)
	if r.seamX != 80 || r.content != fyne.NewSize(140, 100) {
		t.Errorf("seamX = %v, content = %v", r.seamX, r.content)
	}
}

func TestFitSpread_Height_NilDimsFallsBackToBox(t *testing.T) {
	r := fitSpread(FitHeight, fyne.NewSize(100, 100), nil, rectImg(50, 100), true)
	assertRect(t, "left", r.left, 0, 0, 50, 100)
	assertRect(t, "right", r.right, 50, 0, 50, 100)
}

func TestFitSpread_Width_TallPageOverflows(t *testing.T) {
	r := fitSpread(FitWidth, fyne.NewSize(100, 100), rectImg(100, 300), nil, false)
	assertRect(t, "left", r.left, 0, 0, 100, 300)
	if r.content != fyne.NewSize(100, 300) {
		t.Errorf("content = %v", r.content)
	}
}

func TestFitSpread_Width_ShortPageCentered(t *testing.T) {
	r := fitSpread(FitWidth, fyne.NewSize(100, 100), rectImg(200, 100), nil, false)
	assertRect(t, "left", r.left, 0, 25, 100, 50)
}

func TestFitSpread_Width_TwoPagesHalfWidthShorterCentered(t *testing.T) {
	r := fitSpread(FitWidth, fyne.NewSize(100, 100), rectImg(50, 200), rectImg(50, 100), true)
	assertRect(t, "left", r.left, 0, 0, 50, 200)
	assertRect(t, "right", r.right, 50, 50, 50, 100)
	if r.seamX != 50 || r.content != fyne.NewSize(100, 200) {
		t.Errorf("seamX = %v, content = %v", r.seamX, r.content)
	}
}

func TestFitSpread_Width_NilDimsFallsBackToViewportHeight(t *testing.T) {
	r := fitSpread(FitWidth, fyne.NewSize(100, 80), nil, nil, false)
	assertRect(t, "left", r.left, 0, 0, 100, 80)
}

func TestFitAxis(t *testing.T) {
	cases := []struct {
		fit  FitMode
		h, v bool
	}{{FitHeight, true, false}, {FitWidth, false, true}, {FitBoth, false, false}}
	for _, c := range cases {
		if h, v := fitAxis(c.fit); h != c.h || v != c.v {
			t.Errorf("fitAxis(%d) = %v,%v want %v,%v", c.fit, h, v, c.h, c.v)
		}
	}
}
