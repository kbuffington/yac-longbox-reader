package reveal

import (
	"os/exec"
	"syscall"
)

// inFolder runs explorer /select. CmdLine is set by hand: exec's own
// quoting wraps the whole `/select,<path>` arg in quotes, which explorer
// misparses for paths with spaces. explorer's exit code is meaningless
// (1 on success), so only Start is checked.
func inFolder(path string) error {
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
