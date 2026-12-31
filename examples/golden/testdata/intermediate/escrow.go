// Package escrow lets a buyer release funds or a seller return them.
//
//tealgo:app
package escrow

var seller = Global[address]("seller")
var held = Global[uint64]("held")

//tealgo:create
func Create(to address) {
	Assert(to != Zero() && to != txn.Sender, "bad seller")
	seller = to
	held = 0
}

//tealgo:method
func Lock(p pay) uint64 {
	Assert(txn.Sender == app.Creator && p.Sender == txn.Sender, "only buyer")
	Assert(p.Receiver == app.Address && p.Amount > 0 && held == 0, "invalid lock")
	Assert(p.CloseRemainderTo == Zero() && p.RekeyTo == Zero(), "unsafe payment")
	held = p.Amount
	return held
}

//tealgo:method
func Settle() uint64 {
	who := txn.Sender
	Assert(who == seller || who == app.Creator, "not a party")
	Assert(held > 0, "empty escrow")
	to := seller
	if who == seller {
		to = app.Creator
	}
	amount := held
	held = 0
	itxn.Submit(itxn.Payment{Receiver: to, Amount: amount, Fee: 0})
	return amount
}

//tealgo:clear
func Clear() bool { return true }
