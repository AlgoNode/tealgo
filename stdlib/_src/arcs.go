// Package arcs calls the shared applications of ARC-21, ARC-54, ARC-59 and ARC-62 and
// has helpers for the metadata of ARC-3 and ARC-19. All inner fees are zero, so
// the group pays them. The contract must check who calls. See docs/STDLIB.md.
//
//tealgo:package
package arcs

import "tealgo/ledger"

// The shared applications, by the texts of the ARCs. The beacon is that of the
// Algorand Foundation, checked on both networks on 2026-12-28.
const (
	BeaconMainNet uint64 = 1_615_566_206
	BeaconTestNet uint64 = 600_011_887
	BurnMainNet   uint64 = 1_257_620_981
	BurnTestNet   uint64 = 497_806_551
	InboxMainNet  uint64 = 2_449_590_623
	InboxTestNet  uint64 = 643_020_148
	SupplyMainNet uint64 = 3_749_374_065
	SupplyTestNet uint64 = 774_666_409
)

// URLs of ARC-19 for a reserve address that is a SHA-256 digest: one file with a
// CID of version 1, and a directory with one of version 1 or 0. A path can follow.
const (
	URLRaw         bytes = "template-ipfs://{ipfscid:1:raw:reserve:sha2-256}"
	URLDirectory   bytes = "template-ipfs://{ipfscid:1:dag-pb:reserve:sha2-256}"
	URLDirectoryV0 bytes = "template-ipfs://{ipfscid:0:dag-pb:reserve:sha2-256}"
)

var (
	ErrAsset    = errors.Logged("NoAsset", "no such asset")
	ErrClawback = errors.Logged("Revocable", "an asset with a clawback address cannot be burned")
	ErrDigest   = errors.Logged("NoDigest", "a digest of zeros would remove the reserve address")
	ErrReserve  = errors.Logged("NoReserve", "the asset has no reserve address and can never get one")
)

type Burner interface {
	Arc54_optIntoASA(asa asset)
}

type Supply interface {
	Arc62_get_circulating_supply(asset_id uint64) uint64
}

type SendAssetInfo struct {
	ItxnCount                 uint64
	MBR                       uint64
	RouterOptedIn             bool
	ReceiverOptedIn           bool
	ReceiverNeedsForClaim     uint64
	ReceiverNeedsForWorstCase uint64
}

type Inbox interface {
	Arc59_optRouterIn(asa uint64)
	Arc59_getOrCreateInbox(receiver address) address
	Arc59_getSendAssetInfo(receiver address, asset uint64) SendAssetInfo
	Arc59_sendAsset(transfer axfer, receiver address, additionalReceiverFunds uint64) address
	Arc59_claim(asa uint64)
	Arc59_reject(asa uint64)
	Arc59_getInbox(receiver address) address
	Arc59_claimAlgo()
}

type Beacon interface {
	Get(round uint64, user_data bytes) bytes
	Must_get(round uint64, user_data bytes) bytes
}

// Random is the random value of a round from a beacon of ARC-21, mixed with the
// data. It fails until the beacon has it and after the beacon forgot it. The round
// must be fixed before anybody can know the value. See docs/STDLIB.md.
func Random(beacon, round uint64, data bytes) bytes {
	return Beacon{ApplicationID: beacon, Fee: 0}.Must_get(round, data)
}

// Burn sends units of this application to the application of ARC-54, for good. If
// that one does not hold the asset yet, it opts in, and this application pays for
// its minimum balance as far as it is short.
func Burn(burner, id, amount uint64) {
	clawback, exists := AssetParam(id, AssetClawback)
	Assert(exists, ErrAsset)
	Assert(clawback == Zero(), ErrClawback)
	to := ledger.AccountOf(burner)
	if !ledger.HoldsAsset(to, id) {
		has, _ := AccountParam(to, AcctBalance)
		least, _ := AccountParam(to, AcctMinBalance)
		need := least + global.AssetOptInMinBalance
		if has < need {
			itxn.Submit(itxn.Payment{Receiver: to, Amount: need - has, Fee: 0})
		}
		Burner{ApplicationID: burner, Fee: 0}.Arc54_optIntoASA(id)
	}
	itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: to, Amount: amount, Fee: 0})
}

// CirculatingSupply asks an application of ARC-62. The issuer decides which one
// answers for its asset, and what it counts.
func CirculatingSupply(supply, id uint64) uint64 {
	return Supply{ApplicationID: supply, Fee: 0}.Arc62_get_circulating_supply(id)
}

// SendOrInbox sends units of this application to the receiver, or to the inbox of
// the receiver in the router of ARC-59 if the receiver has not opted in. This
// application pays the deposits, which nobody returns, and extra Algos for the
// receiver. The result is the account that got the units. For a receiver that has
// opted in the router is not called: it would need Algos of its own to opt in.
func SendOrInbox(router, id, amount uint64, to address, extra uint64) address {
	if ledger.HoldsAsset(to, id) {
		if extra != 0 {
			itxn.Submit(itxn.Payment{Receiver: to, Amount: extra, Fee: 0})
		}
		itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: to, Amount: amount, Fee: 0})
		return to
	}
	info := Inbox{ApplicationID: router, Fee: 0}.Arc59_getSendAssetInfo(to, id)
	self := ledger.AccountOf(router)
	if info.MBR+extra != 0 {
		itxn.Submit(itxn.Payment{Receiver: self, Amount: info.MBR + extra, Fee: 0})
	}
	if !info.RouterOptedIn {
		Inbox{ApplicationID: router, Fee: 0}.Arc59_optRouterIn(id)
	}
	return Inbox{ApplicationID: router, Fee: 0}.Arc59_sendAsset(itxn.AssetTransfer{Asset: id, Receiver: self, Amount: amount, Fee: 0}, to, extra)
}

// MetadataHash is the hash of ARC-3 for a JSON file without extra_metadata.
func MetadataHash(json bytes) bytes { return Hash(sha256, json) }

// ExtraMetadataHash is the one for a file that has the property, also if empty.
// The extra metadata are the bytes, not their base64 text.
func ExtraMetadataHash(json, extra bytes) bytes {
	return Hash(sha512_256, "arc0003/am"+Hash(sha512_256, "arc0003/amj"+json)+extra)
}

// Repoint changes the content of an asset with a URL of ARC-19 and keeps its
// other addresses. This application must be the manager. The ledger reads a
// reserve address of zeros as "none" and never sets one again, so both fail here.
func Repoint(id uint64, digest [32]byte) {
	reserve, exists := AssetParam(id, AssetReserve)
	Assert(exists, ErrAsset)
	Assert(reserve != Zero(), ErrReserve)
	Assert(AsAddress(digest[:]) != Zero(), ErrDigest)
	manager, _ := AssetParam(id, AssetManager)
	freeze, _ := AssetParam(id, AssetFreeze)
	clawback, _ := AssetParam(id, AssetClawback)
	itxn.Submit(itxn.AssetConfig{Asset: id, Manager: manager, Reserve: AsAddress(digest[:]), Freeze: freeze, Clawback: clawback, Fee: 0})
}
