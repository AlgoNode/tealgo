// Package counter is created, used and replaced by ../factory.go. It reserves
// more pages and state than it needs, for the programs that can follow it.
//
//tealgo:app global=2,2 local=1,0 extra=2
package counter

import "github.com/AlgoNode/tealgo/compiler/testdata/promise/0.9/shared/owner"

const (
	step  = Template[uint64]("STEP")
	label = Template[bytes]("LABEL")
)

var total = Global[uint64]("total")
var name = Global[bytes]("name")

//tealgo:create
func Create(start uint64) uint64 {
	Assert(start <= 1000, "start")
	owner.Start()
	total = start
	name = label
	return start * step
}

//tealgo:method
func Add(n uint64) uint64 {
	owner.Only()
	total += n * step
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
func Clear() bool { return label != "" }
