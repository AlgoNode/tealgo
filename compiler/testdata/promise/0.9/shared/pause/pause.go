// Package pause lets the owner stop a contract.
//
//tealgo:package
package pause

import "github.com/AlgoNode/tealgo/compiler/testdata/promise/0.9/shared/owner"

// Stopped is one while the contract is stopped. The key is absent before the
// first call of Set.
var Stopped = Global[uint64]("stopped")

// Set stops the contract or lets it run again.
func Set(stop bool) {
	owner.Only()
	next := 0
	if stop {
		next = 1
	}
	Assert(Stopped.GetOr(0) != next, "nothing to change")
	Stopped = next
}

// Running refuses a call while the contract is stopped.
func Running() { Assert(Stopped.GetOr(0) == 0, "stopped") }
