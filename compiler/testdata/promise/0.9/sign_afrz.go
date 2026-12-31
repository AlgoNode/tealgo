// A signature that may only end a freeze. The signer accepts the other risks.
//
//tealgo:lsig
package sign_afrz

//tealgo:sign afrz allow=rekey,fee,group
func Approve() bool { return !txn.FreezeAssetFrozen && Group(0).Sender == txn.FreezeAssetAccount }
