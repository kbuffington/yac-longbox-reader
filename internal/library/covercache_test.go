package library

import (
	"image"
	"image/color"
	"testing"
)

func fakeCoverImage(fill uint8) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: fill, A: 255})
	return img
}

func TestCoverCache_EvictsOldest(t *testing.T) {
	c := newCoverCache(2)
	c.put("h1", fakeCoverImage(1))
	c.put("h2", fakeCoverImage(2))
	c.put("h3", fakeCoverImage(3)) // should evict h1

	if _, ok := c.get("h1"); ok {
		t.Error("h1 should have been evicted")
	}
	if _, ok := c.get("h2"); !ok {
		t.Error("h2 should still be cached")
	}
	if _, ok := c.get("h3"); !ok {
		t.Error("h3 should still be cached")
	}
}

func TestCoverCache_GetRefreshesRecency(t *testing.T) {
	c := newCoverCache(2)
	c.put("h1", fakeCoverImage(1))
	c.put("h2", fakeCoverImage(2))
	c.get("h1")                    // touch h1, making h2 the oldest
	c.put("h3", fakeCoverImage(3)) // should evict h2, not h1

	if _, ok := c.get("h2"); ok {
		t.Error("h2 should have been evicted")
	}
	if _, ok := c.get("h1"); !ok {
		t.Error("h1 should still be cached (recently touched)")
	}
}

func TestCoverCache_PutOverwritesExistingKey(t *testing.T) {
	c := newCoverCache(2)
	c.put("h1", fakeCoverImage(1))
	c.put("h1", fakeCoverImage(9)) // same key, new value

	img, ok := c.get("h1")
	if !ok {
		t.Fatal("h1 should still be cached")
	}
	r, _, _, _ := img.At(0, 0).RGBA()
	if uint8(r>>8) != 9 {
		t.Errorf("h1 image = %v, want the overwritten value", img.At(0, 0))
	}
	if got := c.ll.Len(); got != 1 {
		t.Errorf("internal list length = %d; want 1 (overwrite must not add a second entry)", got)
	}
}
