// Test fixture. The contract account of this signature pays one amount to one
// receiver. All checks of its own transaction come from the library. It needs
// none of the risks that it allows, see TestSignatureOwnMember, but broken
// copies of the library do.
//
//tealgo:lsig
package wallet

import "tealgo/guard"
import "tealgo/tx"

//tealgo:sign any allow=rekey,close,asset-close,fee,group
func Approve(to address, amount uint64) bool {
	guard.Payment(txn, tx.Sender(), to, amount)
	Assert(tx.AssetCloseTo() == Zero(), "asset")
	return tx.Fee() <= 1000
}
