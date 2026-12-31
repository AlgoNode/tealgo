// Package vault keeps Algos for others and takes a fee from each deposit. It
// shares its owner, its switch and the fee with another contract.
//
//tealgo:app global=2,1
package vault

import "github.com/AlgoNode/tealgo/compiler/testdata/promise/0.9/shared/fees"
import "github.com/AlgoNode/tealgo/compiler/testdata/promise/0.9/shared/owner"
import "github.com/AlgoNode/tealgo/compiler/testdata/promise/0.9/shared/pause"

var rate = Global[uint64]("rate")
var credits = BoxMap[address, uint64]("c")

//tealgo:create
func Create(bps uint64) {
	Assert(bps <= fees.Whole, "rate")
	owner.Start()
	rate = bps
}

//tealgo:method call NoOp name=transfer_ownership
func HandOver(to address) { owner.Hand(to) }

//tealgo:method
func Stop(on bool) { pause.Set(on) }

//tealgo:readonly
func Quote(amount uint64) fees.Split { return fees.Of(amount, rate) }

//tealgo:method
func Deposit(payment pay) fees.Split {
	pause.Running()
	Assert(payment.Receiver == app.Address, "receiver")
	split := fees.Of(payment.Amount, rate)
	who := payment.Sender
	credits[who] = credits.GetOr(who, 0) + split.Net
	return split
}

//tealgo:method
func Withdraw(amount uint64) uint64 {
	pause.Running()
	who := txn.Sender
	left := credits[who] - amount
	credits[who] = left
	itxn.Submit(itxn.Payment{Receiver: who, Amount: amount, Fee: 0})
	return left
}

//tealgo:clear
func Clear() bool { return true }
