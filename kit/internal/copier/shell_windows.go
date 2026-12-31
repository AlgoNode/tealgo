package copier

import (
	"os/exec"
	"syscall"
)

// shell gives the text to cmd as it is, because cmd does not read a command line
// that Go has quoted.
func shell(text string) *exec.Cmd {
	c := exec.Command("cmd", "/c", text)
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /s /c "` + text + `"`}
	return c
}
