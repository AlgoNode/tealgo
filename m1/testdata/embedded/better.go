// Package better takes the place of the counter. It keeps the state and cannot
// be created itself.
//
//tealgo:app global=2,2
package better

import "github.com/AlgoNode/tealgo/m1/testdata/shared/owner"

var total = Global[uint64]("total")
var calls = Global[uint64]("calls")

//tealgo:method
func Add(n uint64) uint64 {
	owner.Only()
	calls = calls.GetOr(0) + 1
	total += n * 10
	return total
}

//tealgo:method call UpdateApplication
func Update() { owner.Only() }

//tealgo:method call DeleteApplication
func Remove() uint64 {
	owner.Only()
	return total
}

//tealgo:clear
func Clear() bool { return true }
