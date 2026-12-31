// Package payment numbers receipts for exact payments to the merchant.
//
//tealgo:app
package payment

var price = Global[uint64]("price")
var serial = Global[uint64]("serial")

//tealgo:create
func Create(amount uint64) {
	Assert(amount > 0, "zero price")
	price = amount
	serial = 0
}

//tealgo:method
func Receipt(p pay) uint64 {
	Assert(p.Sender == txn.Sender && p.Receiver == app.Creator, "wrong parties")
	Assert(p.CloseRemainderTo == Zero() && p.RekeyTo == Zero(), "unsafe payment")
	Assert(p.Amount == price, "wrong price")
	serial++
	return serial
}

//tealgo:clear
func Clear() bool { return true }
