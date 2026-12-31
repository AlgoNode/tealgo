// Package events logs ARC-28 events.
//
//tealgo:app
package events

// Swapped is the example of ARC-28.
type Swapped struct {
	A uint64
	B uint64
}

type Point struct {
	X uint16
	Y uint16
}

// Moved has members of every kind.
type Moved struct {
	On    bool
	Off   bool
	Name  string
	At    Point
	Trail []Point
	Who   address
	Data  bytes
}

// Left is only logged when an account leaves.
type Left struct{ Who address }

//tealgo:bare create NoOp
//tealgo:bare call OptIn
func Start() {}

func swapped(a, b uint64) { Emit(Swapped{A: a, B: b}) }

//tealgo:method
func Swap(a, b uint64) { swapped(a, b) }

// Move logs two events and then its result.
//
//tealgo:readonly
func Move(m Moved) uint64 {
	Emit(m)
	swapped(Narrow[uint64](m.At.X), 7)
	return len(m.Trail)
}

//tealgo:method
func Fill(size uint64) {
	Emit(Moved{On: true, At: Point{X: 1, Y: 2}, Data: ZeroBytes(size)})
}

//tealgo:method
func Plain() { Log("no event") }

//tealgo:clear
func Clear() bool {
	Emit(Left{Who: txn.Sender})
	return true
}
