// Package reveal opens the OS file manager on a file's containing folder,
// selecting the file where the platform supports it.
package reveal

import (
	"fmt"
	"os"
)

// InFolder opens path's containing folder with path selected (Windows,
// macOS) or just the folder (elsewhere). Doesn't wait for the file
// manager.
func InFolder(path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("reveal %s: %w", path, err)
	}
	return inFolder(path)
}
