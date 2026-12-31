// A signature that opts in to one asset if somebody else pays the fee in the
// same group.
//
//tealgo:lsig
package sign_axfer

//tealgo:sign axfer
func Approve() bool {
	Assert(txn.GroupIndex == 1 && Group(0).Receiver == txn.Sender && Group(0).Amount >= 1000, "fee")
	Assert(txn.RekeyTo == Zero() && txn.AssetCloseTo == Zero() && txn.Fee <= 2000, "account")
	return txn.AssetAmount == 0 && txn.AssetReceiver == txn.Sender
}
