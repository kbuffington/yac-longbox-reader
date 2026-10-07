//go:build !windows && !darwin

package reveal

import (
	"os/exec"
	"path/filepath"
)

// inFolder opens the folder only: xdg-open has no select-a-file option.
func inFolder(path string) error {
	cmd := exec.Command("xdg-open", filepath.Dir(path))
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
