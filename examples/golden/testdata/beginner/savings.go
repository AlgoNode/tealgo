// Package savings tracks one depositor's principal separately from the account minimum.
//
//tealgo:app
package savings

var saved = Global[uint64]("saved")

//tealgo:create
func Create() { saved = 0 }

//tealgo:method
func Deposit(p pay) uint64 {
	Assert(txn.Sender == app.Creator && p.Sender == txn.Sender, "only owner")
	Assert(p.Receiver == app.Address && p.Amount > 0, "invalid deposit")
	Assert(p.CloseRemainderTo == Zero() && p.RekeyTo == Zero(), "unsafe payment")
	saved += p.Amount
	return saved
}

//tealgo:method
func Withdraw(amount uint64) uint64 {
	Assert(txn.Sender == app.Creator, "only owner")
	Assert(amount > 0 && amount <= saved, "insufficient savings")
	saved -= amount
	itxn.Submit(itxn.Payment{Receiver: txn.Sender, Amount: amount, Fee: 0})
	return saved
}

//tealgo:clear
func Clear() bool { return true }
