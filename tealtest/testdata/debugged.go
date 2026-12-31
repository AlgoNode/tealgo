// Package debugged uses a package that exists only inside the compiler. The test
// of the debugger steps into it.
//
//tealgo:app
package debugged

import "tealgo/math"

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Third(n uint64) uint64 {
	rest := n + 1
	return math.DivCeil(rest, 3)
}

//tealgo:clear
func Clear() bool { return true }
