// Package timelock releases a single deposit after a relative round deadline.
//
//tealgo:app
package timelock

var payee = Global[address]("payee")
var unlock = Global[uint64]("unlock")
var amount = Global[uint64]("amount")

//tealgo:create
func Create(to address) {
	Assert(to != Zero(), "missing payee")
	payee = to
	unlock = 0
	amount = 0
}

//tealgo:method
func Lock(p pay, delay uint64) uint64 {
	Assert(txn.Sender == app.Creator && p.Sender == txn.Sender, "only creator")
	Assert(unlock == 0 && delay > 0 && p.Receiver == app.Address && p.Amount > 0, "bad lock")
	Assert(p.CloseRemainderTo == Zero() && p.RekeyTo == Zero(), "unsafe payment")
	amount = p.Amount
	unlock = global.Round + delay
	return unlock
}

//tealgo:method
func Release() uint64 {
	Assert(txn.Sender == payee, "only payee")
	Assert(amount > 0 && global.Round >= unlock, "locked")
	value := amount
	amount = 0
	itxn.Submit(itxn.Payment{Receiver: payee, Amount: value, Fee: 0})
	return value
}

//tealgo:clear
func Clear() bool { return true }
