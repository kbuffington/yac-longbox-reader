// genpdf writes ../sample.pdf: a 4-page fixture for engine/archive's PDF
// tests. Run from engine/archive/testdata/genpdf: go run .
package main

import (
	"bytes"
	"fmt"
	"os"
)

func main() {
	pages := []struct {
		w, h      int
		content   string
		resources string
	}{
		{612, 792, "0.8 0.1 0.1 rg 0 0 612 792 re f", ""},
		{1224, 792, "0.1 0.2 0.8 rg 0 0 1224 792 re f", ""},
		{612, 792, "8 w 0 0 0 RG 72 72 m 540 720 l S", ""},
		// 50%-opaque red fill (PDFium still renders it opaque, on white).
		{612, 792, "/GS1 gs 0.8 0.1 0.1 rg 0 0 612 792 re f", " /Resources << /ExtGState << /GS1 << /ca 0.5 >> >> >>"},
	}
	var objs []string
	kids := ""
	for i := range pages {
		kids += fmt.Sprintf("%d 0 R ", 3+2*i)
	}
	objs = append(objs, "<< /Type /Catalog /Pages 2 0 R >>")
	objs = append(objs, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids, len(pages)))
	for i, p := range pages {
		objs = append(objs, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Contents %d 0 R%s >>", p.w, p.h, 4+2*i, p.resources))
		objs = append(objs, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(p.content), p.content))
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	if err := os.WriteFile("../sample.pdf", b.Bytes(), 0o644); err != nil {
		panic(err)
	}
}
