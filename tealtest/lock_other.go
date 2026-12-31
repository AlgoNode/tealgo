//go:build !linux && !darwin

package tealtest

import (
	"fmt"
	"runtime"
)

// lock fails, because node.sh has no node for these systems.
func lock(string) (func(), error) { return nil, fmt.Errorf("no node is built for %s", runtime.GOOS) }
