//go:build !windows

package copier

import "os/exec"

func shell(text string) *exec.Cmd { return exec.Command("sh", "-c", text) }
