// Package deposit is the deposit address of one customer: an account that sends
// everything to the treasury. The customer number makes each address another
// one, and it has to stand in the note.
//
//tealgo:lsig
package deposit

import "tealgo/lsig"

const treasury = Template[address]("TREASURY")

var customer = Later[uint64]("CUSTOMER")

//tealgo:sign pay
func Approve() bool {
	lsig.NoRekey()
	lsig.NoClose()
	Assert(txn.Fee == 0, "paid by another")
	return txn.Receiver == treasury && txn.Note == Itob(customer)
}
