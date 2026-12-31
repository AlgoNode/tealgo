// Package savings keeps Algos for anyone, the amount of each account in a box
// of its own.
//
//tealgo:app
package savings

import "tealgo/ledger"

// boxCost is the minimum balance that one box adds to the application account:
// 2,500 and 400 for each byte of its name (1 + 32) and of its value (8).
const boxCost uint64 = 2_500 + 400*(1+32+8)

var (
	owner    = Global[address]("owner")
	paused   = Global[uint64]("paused") // until this time nobody can deposit
	balances = BoxMap[address, uint64]("b")
)

// Paid is logged when Algos leave the contract.
type Paid struct {
	To     address
	Amount uint64
}

//tealgo:create
func Create() {
	owner = txn.Sender
	paused = 0
}

// Deposit takes the payment directly before the call. The first one of an
// account also pays for its box, the very first one also for the application.
//
//tealgo:method
func Deposit(payment pay) uint64 {
	Assert(global.LatestTimestamp >= paused, "deposits are paused")
	Assert(payment.Sender == txn.Sender, "payment from another account")
	Assert(payment.Receiver == app.Address, "payment to another account")
	// guard.Payment would also refuse a close or rekey. Here only the payer loses by them.
	amount := payment.Amount
	held, known := balances[payment.Sender]
	if !known {
		amount = min(amount, ledger.Spendable(app.Address)) // the minimum stays
		Assert(amount > boxCost, "too little for a new account")
		amount -= boxCost
	}
	held += amount
	balances[payment.Sender] = held
	return held
}

// Withdraw pays the caller. The last withdrawal gives the cost of the box back.
//
//tealgo:method
func Withdraw(amount uint64) uint64 {
	who := txn.Sender
	held := balances[who] // fails without a box
	Assert(amount > 0 && amount <= held, "amount")
	held -= amount
	if held == 0 {
		delete(balances, who)
		amount += boxCost
	} else {
		balances[who] = held
	}
	itxn.Submit(itxn.Payment{Receiver: who, Amount: amount, Fee: 0}) // the caller pays the fee
	Emit(Paid{To: who, Amount: amount})
	return held
}

// Pause stops deposits until a time. Withdrawals always work.
//
//tealgo:method
func Pause(until uint64) {
	Assert(txn.Sender == owner, "only the owner")
	paused = until
}

//tealgo:readonly
func Balance(who address) uint64 { return balances.GetOr(who, 0) }

//tealgo:clear
func Clear() bool { return true }
