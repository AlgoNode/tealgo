// Package amm trades Algos for a token against two tracked reserves.
//
//tealgo:app
package amm

import "tealgo/asa"

var token = Global[uint64]("token")
var cash = Global[uint64]("cash")
var units = Global[uint64]("units")

//tealgo:create
func Create(id uint64) {
	Assert(id > 0, "invalid token")
	token = id
	cash = 0
	units = 0
}

//tealgo:method
func Open() {
	Assert(txn.Sender == app.Creator && cash == 0, "only provider")
	asa.OptIn(token)
}

func checkPayment(from, to, closeTo, rekey address, value uint64) {
	Assert(from == txn.Sender && to == app.Address && value > 0, "bad deposit")
	Assert(closeTo == Zero() && rekey == Zero(), "unsafe payment")
}

//tealgo:method
func Seed(p pay, a axfer) uint64 {
	Assert(txn.Sender == app.Creator && cash == 0, "only provider")
	checkPayment(p.Sender, p.Receiver, p.CloseRemainderTo, p.RekeyTo, p.Amount)
	Assert(a.Sender == txn.Sender && a.AssetReceiver == app.Address && a.XferAsset == token && a.AssetAmount > 0, "wrong tokens")
	Assert(a.AssetSender == Zero() && a.AssetCloseTo == Zero() && a.RekeyTo == Zero(), "unsafe transfer")
	cash = p.Amount
	units = a.AssetAmount
	return units
}

// Floor the output so the product of reserves never decreases.
//
//tealgo:method
func Swap(p pay, least uint64) uint64 {
	checkPayment(p.Sender, p.Receiver, p.CloseRemainderTo, p.RekeyTo, p.Amount)
	Assert(cash > 0, "empty market")
	out := MulDiv(units, p.Amount, cash+p.Amount)
	Assert(out >= least && out > 0, "slippage")
	cash += p.Amount
	units -= out
	itxn.Submit(itxn.AssetTransfer{Asset: token, Receiver: txn.Sender, Amount: out, Fee: 0})
	return out
}

//tealgo:method
func Drain() {
	Assert(txn.Sender == app.Creator && cash > 0, "only provider")
	itxn.Submit(itxn.AssetTransfer{Asset: token, Receiver: txn.Sender, Amount: units, Fee: 0}, itxn.Payment{Receiver: txn.Sender, Amount: cash, Fee: 0})
	cash = 0
	units = 0
}

//tealgo:clear
func Clear() bool { return true }
