// A signature for new assets with this account as the manager.
//
//tealgo:lsig
package sign_acfg

//tealgo:sign acfg allow=rekey
func Approve() bool {
	return txn.Fee <= 10_000 && txn.ConfigAsset == 0 && txn.ConfigAssetManager == txn.Sender && txn.ConfigAssetTotal == 7
}
