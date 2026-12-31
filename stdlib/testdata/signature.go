// Test fixture. An application call never closes an account, so only a
// signature program can read these two fields with a value of its own.
//
//tealgo:lsig
package signature

import "tealgo/tx"

//tealgo:sign any allow=rekey,close,asset-close,fee,group
func Approve(remainder, assets address) bool {
	Assert(tx.CloseRemainderTo() == remainder, "remainder")
	Assert(tx.AssetCloseTo() == assets, "asset")
	return true
}
