// A signature for one method of any application.
//
//tealgo:lsig
package sign_appl

type Shop interface{ Buy(item uint64) bool }

func safe() bool { return txn.RekeyTo == Zero() && txn.Fee <= 10_000 }

//tealgo:sign appl allow=fee
func Approve(limit uint64) bool {
	if txn.OnCompletion != 0 || txn.NumAppArgs != 2 {
		return false
	}
	Assert(txn.ApplicationArgs[0] == Selector(Shop.Buy), "method")
	return safe() && Decode[uint64](txn.ApplicationArgs[1]) == limit
}
