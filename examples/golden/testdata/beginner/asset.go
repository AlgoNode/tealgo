// Package asset issues one fixed supply with no administrative roles.
//
//tealgo:app
package asset

var token = Global[uint64]("token")

//tealgo:create
func Create() { token = 0 }

//tealgo:method
func Issue(supply uint64) uint64 {
	Assert(txn.Sender == app.Creator, "only issuer")
	Assert(token == 0 && supply > 0, "invalid issue")
	itxn.Submit(itxn.AssetConfig{Total: supply, Decimals: 0, Name: "Workshop", UnitName: "DEMO", Fee: 0})
	token = InnerField(0, CreatedAssetID)
	return token
}

//tealgo:clear
func Clear() bool { return true }
