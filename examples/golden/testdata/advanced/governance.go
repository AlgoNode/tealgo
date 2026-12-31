// Package governance runs a three-member council with a weighted, expiring proposal.
//
//tealgo:app
package governance

// The chair counts twice, so three of the four votes are a majority.
const majority = 3

var b = Global[address]("b")
var c = Global[address]("c")
var proposal = Global[uint64]("proposal")
var deadline = Global[uint64]("deadline")
var ballots = Global[uint64]("ballots")
var support = Global[uint64]("support")
var limit = Global[uint64]("limit")
var epoch = Global[uint64]("epoch")

//tealgo:create
func Create(second, third address) {
	Assert(second != third && second != txn.Sender && third != txn.Sender && second != Zero() && third != Zero(), "bad council")
	b = second
	c = third
	limit = 0
	deadline = 0
	epoch = 0
}

//tealgo:method
func Propose(value, period uint64) uint64 {
	Assert(txn.Sender == app.Creator, "only chair")
	Assert(period > 0 && global.Round > deadline, "active proposal")
	epoch++
	deadline = global.Round + period
	proposal = value
	ballots = 0
	support = 0
	return epoch
}

//tealgo:method
func Vote(id uint64, yes bool) uint64 {
	Assert(id == epoch && global.Round <= deadline, "wrong proposal")
	var mask, weight uint64
	switch txn.Sender {
	case app.Creator:
		mask, weight = 1, 2
	case b:
		mask, weight = 2, 1
	case c:
		mask, weight = 4, 1
	default:
		panic("not a member")
	}
	Assert(ballots&mask == 0, "already voted")
	ballots |= mask
	if yes {
		support += weight
	}
	if support >= majority {
		limit = proposal
		deadline = 0
	}
	return support
}

//tealgo:readonly
func Current() uint64 { return limit }

//tealgo:clear
func Clear() bool { return true }
