package reader

import "fyne.io/fyne/v2"

// fitIcons label the fit dropdown's options, in FitMode order: a
// full-height vertical double arrow (fit height), a full-width horizontal
// one (fit width), and both crossed (fit both). Fill-only, every subpath
// clockwise (nonzero winding) -- see pageDisplayIcons for why.
var fitIcons = []fyne.Resource{
	fyne.NewStaticResource("readerFitHeight.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">`+fitArrowV+`</svg>`)),
	fyne.NewStaticResource("readerFitWidth.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">`+fitArrowH+`</svg>`)),
	fyne.NewStaticResource("readerFitBoth.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">`+fitArrowV+fitArrowH+`</svg>`)),
}

// continuousWidthIcons label the continuous width dropdown's options, in
// ContinuousWidth order: horizontal double arrows spanning 50%, 66%, and
// all of the icon's width.
var continuousWidthIcons = []fyne.Resource{
	fyne.NewStaticResource("readerContinuousWidthHalf.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16"><path fill="#000000" d="M6.25 7.5 L9.75 7.5 L9.75 8.5 L6.25 8.5 Z"/><path fill="#000000" d="M4.25 8 L7.25 5 L7.25 11 Z"/><path fill="#000000" d="M11.75 8 L8.75 11 L8.75 5 Z"/></svg>`)),
	fyne.NewStaticResource("readerContinuousWidthTwoThirds.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16"><path fill="#000000" d="M5 7.5 L11 7.5 L11 8.5 L5 8.5 Z"/><path fill="#000000" d="M3 8 L6 5 L6 11 Z"/><path fill="#000000" d="M13 8 L10 11 L10 5 Z"/></svg>`)),
	fyne.NewStaticResource("readerContinuousWidthFull.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">`+fitArrowH+`</svg>`)),
}

// fitArrowV/fitArrowH are edge-to-edge double arrows: a 1-unit shaft with
// 3-deep, 6-wide heads.
const (
	fitArrowV = `<path fill="#000000" d="M7.5 3 L8.5 3 L8.5 13 L7.5 13 Z"/><path fill="#000000" d="M8 0.5 L11 3.5 L5 3.5 Z"/><path fill="#000000" d="M5 12.5 L11 12.5 L8 15.5 Z"/>`
	fitArrowH = `<path fill="#000000" d="M3 7.5 L13 7.5 L13 8.5 L3 8.5 Z"/><path fill="#000000" d="M0.5 8 L3.5 5 L3.5 11 Z"/><path fill="#000000" d="M15.5 8 L12.5 11 L12.5 5 Z"/>`
)
