// Package factory creates a child from the beginner counter program.
//
//tealgo:app
package factory

var child = Program("examples/golden/testdata/beginner/counter.go")
var last = Global[uint64]("last")

type Counter interface {
	Create(start uint64)
	Increment(expected uint64) uint64
}

//tealgo:create
func Create() { last = 0 }

//tealgo:method
func Spawn(start uint64) uint64 {
	Assert(txn.Sender == app.Creator, "only factory owner")
	Counter{Program: child, Fee: 0}.Create(start)
	last = InnerField(0, CreatedApplicationID)
	return last
}

//tealgo:method
func Next(id, expected uint64) uint64 {
	Assert(id == last && id != 0, "not latest child")
	return Counter{ApplicationID: id, Fee: 0}.Increment(expected)
}

//tealgo:clear
func Clear() bool { return true }
