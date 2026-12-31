//go:build !windows

package command

import "github.com/kballard/go-shellquote"

// splitCommand reads a command of a project file like a shell.
func splitCommand(text string) ([]string, error) { return shellquote.Split(text) }

func joinCommand(all ...string) string { return shellquote.Join(all...) }
