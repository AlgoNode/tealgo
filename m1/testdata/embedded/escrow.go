// Package escrow is an account that anybody can use for small payments. The
// factory knows its address.
//
//tealgo:lsig
package escrow

const most = Template[uint64]("MOST")

//tealgo:sign pay
func Approve() bool {
	Assert(txn.RekeyTo == Zero() && txn.CloseRemainderTo == Zero(), "account")
	return txn.Fee <= 1000 && txn.Amount <= most
}
