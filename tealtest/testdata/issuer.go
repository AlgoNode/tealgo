// An application that creates assets with any addresses, for the tests of
// smartasaclient.
//
//tealgo:app
package issuer

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Make(frozen bool, manager, freeze, clawback address) uint64 {
	itxn.Submit(itxn.AssetConfig{Total: 10, DefaultFrozen: frozen, Manager: manager, Freeze: freeze, Clawback: clawback, Fee: 0})
	return InnerField(0, CreatedAssetID)
}

//tealgo:clear
func Clear() bool { return true }
