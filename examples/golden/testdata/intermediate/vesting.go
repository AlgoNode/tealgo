// Package vesting releases a token grant linearly over a fixed number of rounds.
//
//tealgo:app
package vesting

import "tealgo/asa"

var beneficiary = Global[address]("beneficiary")
var token = Global[uint64]("token")
var start = Global[uint64]("start")
var duration = Global[uint64]("duration")
var total = Global[uint64]("total")
var claimed = Global[uint64]("claimed")

//tealgo:create
func Create(to address, rounds uint64) {
	Assert(to != Zero() && rounds > 0, "bad schedule")
	beneficiary = to
	duration = rounds
	token = 0
	total = 0
	claimed = 0
}

//tealgo:method
func Open(id uint64) {
	Assert(txn.Sender == app.Creator && token == 0 && id != 0, "cannot open")
	token = id
	asa.OptIn(id)
}

//tealgo:method
func Fund(p axfer) uint64 {
	Assert(txn.Sender == app.Creator && p.Sender == txn.Sender && total == 0, "cannot fund")
	Assert(p.AssetReceiver == app.Address && p.XferAsset == token && p.AssetAmount > 0, "bad grant")
	Assert(p.AssetSender == Zero() && p.AssetCloseTo == Zero() && p.RekeyTo == Zero(), "unsafe transfer")
	total = p.AssetAmount
	start = global.Round
	return total
}

//tealgo:method
func Claim() uint64 {
	Assert(txn.Sender == beneficiary && total > 0, "only beneficiary")
	elapsed := min(global.Round-start, duration)
	vested := MulDiv(total, elapsed, duration)
	Assert(vested > claimed, "nothing vested")
	amount := vested - claimed
	claimed = vested
	itxn.Submit(itxn.AssetTransfer{Asset: token, Receiver: beneficiary, Amount: amount, Fee: 0})
	return amount
}

//tealgo:clear
func Clear() bool { return true }
