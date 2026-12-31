// Package voting allows each of two registered voters to cast one ballot.
//
//tealgo:app
package voting

var second = Global[address]("second")
var voted = Global[uint64]("voted")
var yes = Global[uint64]("yes")

//tealgo:create
func Create(other address) {
	Assert(other != txn.Sender && other != Zero(), "distinct voters")
	second = other
	voted = 0
	yes = 0
}

//tealgo:method
func Vote(support bool) uint64 {
	who := txn.Sender
	Assert(who == app.Creator || who == second, "not a voter")
	bit := 1
	if who == second {
		bit = 2
	}
	Assert(voted&bit == 0, "already voted")
	voted |= bit
	if support {
		yes++
	}
	return yes
}

//tealgo:clear
func Clear() bool { return true }
