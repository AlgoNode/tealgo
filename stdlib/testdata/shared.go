// Every helper for the shared applications of the ARCs, for the creator.
//
//tealgo:app
package shared

import "tealgo/arcs"

func only() { Assert(txn.Sender == app.Creator, "only the creator") }

//tealgo:bare create NoOp
func Create() {}

// Mint makes an asset with content that can change, by ARC-19. The reserve
// address is the digest of the content.
//
//tealgo:method
func Mint(total uint64, digest [32]byte, clawback address) uint64 {
	only()
	self := app.Address
	itxn.Submit(itxn.AssetConfig{Total: total, Name: "Shared", UnitName: "SHR", URL: arcs.URLRaw,
		Manager: self, Reserve: AsAddress(digest[:]), Freeze: self, Clawback: clawback, Fee: 0})
	return InnerField(0, CreatedAssetID)
}

//tealgo:method
func Repoint(id uint64, digest [32]byte) {
	only()
	arcs.Repoint(id, digest)
}

//tealgo:method
func Burn(burner, id, amount uint64) {
	only()
	arcs.Burn(burner, id, amount)
}

//tealgo:method
func Send(router, id, amount uint64, to address, extra uint64) address {
	only()
	return arcs.SendOrInbox(router, id, amount, to, extra)
}

//tealgo:method
func Supply(counter, id uint64) uint64 { return arcs.CirculatingSupply(counter, id) }

//tealgo:method
func Hashes(json, extra bytes) (bytes, bytes) {
	return arcs.MetadataHash(json), arcs.ExtraMetadataHash(json, extra)
}

//tealgo:method
func Random(beacon, round uint64, data bytes) bytes { return arcs.Random(beacon, round, data) }

//tealgo:clear
func Clear() bool { return true }
