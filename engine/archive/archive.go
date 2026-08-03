package archive

// Page describes one image entry within an archive, in reading order.
type Page struct {
	Name string
	Size int64
}

// Archive provides read access to a comic archive's pages in natural
// reading order.
type Archive interface {
	// Pages returns all image page entries in natural sort order.
	Pages() []Page
	// PageBytes returns the decompressed bytes of the page at index i.
	PageBytes(i int) ([]byte, error)
	Close() error
}
