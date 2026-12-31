// Package shares uses the shared applications of the ARCs by the package arcs.
// Those are embedded/services.go here.
//
//tealgo:app extra=2
package shares

import "tealgo/arcs"

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Mint(total uint64, digest [32]byte, clawback address) uint64 {
	self := app.Address
	itxn.Submit(itxn.AssetConfig{Total: total, Name: "Shared", UnitName: "SHR", URL: arcs.URLRaw,
		Manager: self, Reserve: AsAddress(digest[:]), Freeze: self, Clawback: clawback, Fee: 0})
	return InnerField(0, CreatedAssetID)
}

//tealgo:method
func Repoint(id uint64, digest [32]byte) { arcs.Repoint(id, digest) }

//tealgo:method
func Burn(burner, id, amount uint64) { arcs.Burn(burner, id, amount) }

//tealgo:method
func Send(router, id, amount uint64, to address, extra uint64) address {
	return arcs.SendOrInbox(router, id, amount, to, extra)
}

//tealgo:method
func Supply(counter, id uint64) uint64 { return arcs.CirculatingSupply(counter, id) }

//tealgo:readonly
func Hashes(json, extra bytes) (bytes, bytes) {
	return arcs.MetadataHash(json), arcs.ExtraMetadataHash(json, extra)
}

//tealgo:method
func Random(beacon, round uint64, data bytes) bytes { return arcs.Random(beacon, round, data) }

// Direct calls the methods that no function of the package has.
//
//tealgo:method
func Direct(id, coin uint64) (bytes, uint64) {
	arcs.Burner{ApplicationID: id, Fee: 0}.Arc54_optIntoASA(coin)
	n := arcs.Supply{ApplicationID: id, Fee: 0}.Arc62_get_circulating_supply(coin)
	var info arcs.SendAssetInfo = arcs.Inbox{ApplicationID: id, Fee: 0}.Arc59_getSendAssetInfo(app.Address, coin)
	return arcs.Beacon{ApplicationID: id, Fee: 0}.Get(1, "x"), n + info.ItxnCount
}

//tealgo:readonly
func Networks() ([8]uint64, bytes, bytes) {
	Assert(true, arcs.ErrAsset)
	Assert(true, arcs.ErrClawback)
	return [8]uint64{arcs.BeaconMainNet, arcs.BeaconTestNet, arcs.BurnMainNet, arcs.BurnTestNet, arcs.InboxMainNet, arcs.InboxTestNet, arcs.SupplyMainNet, arcs.SupplyTestNet},
		arcs.URLDirectory, arcs.URLDirectoryV0
}

//tealgo:clear
func Clear() bool { return true }
