// Package oracle publishes a median only after three independent reports for an epoch.
//
//tealgo:app
package oracle

// The bits of the three reporters together.
const all = 1 | 2 | 4

var b = Global[address]("b")
var c = Global[address]("c")
var epoch = Global[uint64]("epoch")
var first = Global[uint64]("first")
var second = Global[uint64]("second")
var seen = Global[uint64]("seen")
var price = Global[uint64]("price")
var updated = Global[uint64]("updated")

//tealgo:create
func Create(two, three address) {
	Assert(two != three && two != txn.Sender && three != txn.Sender && two != Zero() && three != Zero(), "bad reporters")
	b = two
	c = three
	epoch = 1
	seen = 0
	updated = 0
	price = 0
}

//tealgo:method
func Report(id, value uint64) uint64 {
	Assert(id == epoch && value > 0, "bad observation")
	var bit uint64
	switch txn.Sender {
	case app.Creator:
		bit = 1
	case b:
		bit = 2
	case c:
		bit = 4
	default:
		panic("unknown reporter")
	}
	Assert(seen&bit == 0, "duplicate observation")
	if seen == 0 {
		first = value
	} else if seen|bit != all {
		second = value
	} else {
		price = max(min(first, second), min(max(first, second), value))
		updated = global.Round
		epoch++
		seen = 0
		return price
	}
	seen |= bit
	return 0
}

//tealgo:readonly
func Read(maxAge uint64) uint64 {
	Assert(updated > 0 && global.Round-updated <= maxAge, "stale price")
	return price
}

//tealgo:clear
func Clear() bool { return true }
