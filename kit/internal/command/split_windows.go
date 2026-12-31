package command

import "golang.org/x/sys/windows"

// splitCommand reads a command of a project file by the rules of Windows, as AlgoKit does
// there: a backslash belongs to a path, and only double quotes keep words together.
func splitCommand(text string) ([]string, error) { return windows.DecomposeCommandLine(text) }

func joinCommand(all ...string) string { return windows.ComposeCommandLine(all) }
