// Package crowdfunding collects contributions until the goal or deadline.
//
//tealgo:app
package crowdfunding

var goal = Global[uint64]("goal")
var end = Global[uint64]("end")
var raised = Global[uint64]("raised")
var paid = Global[uint64]("paid")
var pledges = BoxMap[address, uint64]("p")

// A one-byte prefix, 32-byte address and eight-byte amount.
const boxCost uint64 = 2_500 + 400*(1+32+8)

//tealgo:create
func Create(target, rounds uint64) {
	Assert(target > 0 && rounds > 0, "invalid campaign")
	goal = target
	end = global.Round + rounds
	raised = 0
	paid = 0
}

//tealgo:method
func Pledge(p pay) uint64 {
	Assert(global.Round < end && raised < goal, "closed")
	Assert(p.Sender == txn.Sender && p.Receiver == app.Address && p.Amount > 0, "bad pledge")
	Assert(p.CloseRemainderTo == Zero() && p.RekeyTo == Zero(), "unsafe payment")
	old, exists := pledges[p.Sender]
	value := p.Amount
	if !exists {
		Assert(value > boxCost, "cover box minimum")
		value -= boxCost
	}
	pledges[p.Sender] = old + value
	raised += value
	return raised
}

//tealgo:method
func Collect() uint64 {
	Assert(txn.Sender == app.Creator, "only creator")
	Assert(raised >= goal && paid == 0, "goal or payout")
	paid = 1
	itxn.Submit(itxn.Payment{Receiver: txn.Sender, Amount: raised, Fee: 0})
	return raised
}

// On success the contributor gets only the box minimum back.
// On failure the contributor also gets the pledge back.
//
//tealgo:method
func Refund() uint64 {
	Assert(raised >= goal || global.Round >= end, "no refund")
	who := txn.Sender
	amount, exists := pledges[who]
	Assert(exists, "no pledge")
	delete(pledges, who)
	value := boxCost
	if raised < goal {
		raised -= amount
		value += amount
	}
	itxn.Submit(itxn.Payment{Receiver: who, Amount: value, Fee: 0})
	return value
}

//tealgo:clear
func Clear() bool { return true }
