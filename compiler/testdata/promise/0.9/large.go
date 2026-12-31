// Package large creates a contract whose program is longer than one value can
// be, so it goes in two parts.
//
//tealgo:app extra=2
package large

var twin = Program("compiler/testdata/promise/0.9/embedded/large.go")

type Twin interface {
	At(i uint64) (byte, byte)
}

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Ask(i uint64) (byte, byte, byte, byte) {
	itxn.Submit(itxn.ApplicationCall{Program: twin, Fee: 0})
	id := InnerField(0, CreatedApplicationID)
	a, b := Twin{ApplicationID: id, Fee: 0}.At(0)
	c, d := Twin{ApplicationID: id, Fee: 0}.At(i)
	return a, b, c, d
}

//tealgo:clear
func Clear() bool { return true }
