package archive

import (
	"fmt"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/webassembly"
)

const (
	// pdfiumMaxInstances bounds concurrently open PDFs (each holds one
	// instance until Close): the Reader's comic plus a cover/backdrop
	// render of another.
	pdfiumMaxInstances = 2
	// pdfiumGetTimeout is how long OpenPdf waits for a free instance.
	pdfiumGetTimeout = 30 * time.Second
)

var (
	pdfiumOnce    sync.Once
	pdfiumPool    pdfium.Pool
	pdfiumInitErr error
)

// getPdfiumInstance checks out a PDFium WASM instance, creating the
// process-wide pool on first use so non-PDF sessions never compile the
// module. Instances must be Closed to return them.
func getPdfiumInstance() (pdfium.Pdfium, error) {
	pdfiumOnce.Do(func() {
		pdfiumPool, pdfiumInitErr = webassembly.Init(webassembly.Config{
			MinIdle:  0,
			MaxIdle:  pdfiumMaxInstances,
			MaxTotal: pdfiumMaxInstances,
		})
	})
	if pdfiumInitErr != nil {
		return nil, fmt.Errorf("init pdfium: %w", pdfiumInitErr)
	}
	inst, err := pdfiumPool.GetInstance(pdfiumGetTimeout)
	if err != nil {
		return nil, fmt.Errorf("get pdfium instance: %w", err)
	}
	return inst, nil
}
