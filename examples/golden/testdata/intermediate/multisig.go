// Package multisig collects two distinct on-chain approvals for a fixed payment.
//
//tealgo:app
package multisig

var other = Global[address]("other")
var third = Global[address]("third")
var recipient = Global[address]("recipient")
var amount = Global[uint64]("amount")
var first = Global[address]("first")

//tealgo:create
func Create(b, c, to address, value uint64) {
	Assert(b != c && b != txn.Sender && c != txn.Sender && b != Zero() && c != Zero(), "distinct signers")
	Assert(to != Zero() && value > 0, "bad order")
	other = b
	third = c
	recipient = to
	amount = value
	first = Zero()
}

//tealgo:method
func Approve() bool {
	who := txn.Sender
	Assert(who == app.Creator || who == other || who == third, "not a signer")
	Assert(amount > 0 && first != who, "closed or duplicate")
	if first == Zero() {
		first = who
		return false
	}
	itxn.Submit(itxn.Payment{Receiver: recipient, Amount: amount, Fee: 0})
	amount = 0
	return true
}

//tealgo:clear
func Clear() bool { return true }
