// Package staking reserves a fixed one percent bonus for each timed deposit.
//
//tealgo:app
package staking

var rewards = Global[uint64]("rewards")
var term = Global[uint64]("term")

type Position struct {
	Payout uint64
	Unlock uint64
}

var positions = BoxMap[address, Position]("s")

//tealgo:create
func Create(rounds uint64) {
	Assert(rounds > 0, "zero term")
	term = rounds
	rewards = 0
}

func check(from, to, closeTo, rekey address, value uint64) {
	Assert(from == txn.Sender && to == app.Address && value > 0, "bad deposit")
	Assert(closeTo == Zero() && rekey == Zero(), "unsafe payment")
}

//tealgo:method
func Sponsor(p pay) uint64 {
	check(p.Sender, p.Receiver, p.CloseRemainderTo, p.RekeyTo, p.Amount)
	rewards += p.Amount
	return rewards
}

//tealgo:method
func Stake(p pay) uint64 {
	check(p.Sender, p.Receiver, p.CloseRemainderTo, p.RekeyTo, p.Amount)
	Assert(!positions.Exists(txn.Sender), "position exists")
	bonus := p.Amount / 100
	Assert(bonus > 0 && bonus <= rewards, "bonus unavailable")
	rewards -= bonus
	payout := p.Amount + bonus
	positions[txn.Sender] = Position{Payout: payout, Unlock: global.Round + term}
	return payout
}

//tealgo:method
func Exit() uint64 {
	who := txn.Sender
	pos, exists := positions[who]
	Assert(exists && global.Round >= pos.Unlock, "stake locked")
	delete(positions, who)
	itxn.Submit(itxn.Payment{Receiver: who, Amount: pos.Payout, Fee: 0})
	return pos.Payout
}

//tealgo:clear
func Clear() bool { return true }
