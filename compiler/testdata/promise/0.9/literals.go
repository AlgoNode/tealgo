// Package literals sends application calls with arguments, key registrations and
// asset configurations as literals. The test compares every field and what the
// ledger holds afterwards with its own values.
//
//tealgo:app extra=1
package literals

var counter = Program("compiler/testdata/promise/0.9/embedded/counter.go", Template("STEP", 3), Template("LABEL", "literal"))

type Config interface {
	Note(config acfg, keys keyreg, any txn, id uint64)
}

//tealgo:bare create NoOp
func Create() {}

// at shows how often and when its argument is evaluated.
func at(n uint64) uint64 {
	Log(Itob(n))
	return n
}

func seen(b bytes) bytes {
	Log(Hash(sha256, b))
	return b
}

// Relay passes values on as raw arguments, with one entry of each other array.
//
//tealgo:method
func Relay(id uint64, first, second bytes, who address, coin uint64) {
	itxn.Submit(itxn.ApplicationCall{Assets: []uint64{at(coin)}, ApplicationArgs: []bytes{seen(first), "", seen(second), Itob(at(id)), "\x00last"},
		ApplicationID: id, Accounts: []address{who}, Applications: []uint64{id}, Fee: 0})
}

// Most sends the largest number of arguments, or one more.
//
//tealgo:method
func Most(id uint64, over bool) {
	if over {
		itxn.Submit(itxn.ApplicationCall{ApplicationID: id, Fee: 0, ApplicationArgs: []bytes{
			"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "a", "b", "c", "d", "e", "f", "too many"}})
		return
	}
	itxn.Submit(itxn.ApplicationCall{ApplicationID: id, Fee: 0, ApplicationArgs: []bytes{
		"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "a", "b", "c", "d", "e", "f"}})
}

// Spawn creates an application by a method, without an interface for it.
//
//tealgo:method
func Spawn(start uint64) (uint64, bytes) {
	itxn.Submit(itxn.ApplicationCall{Program: counter, ApplicationArgs: []bytes{Selector("create(uint64)uint64"), Itob(start)}, Fee: 0})
	return InnerField(0, CreatedApplicationID), InnerField(0, LastLog)
}

//tealgo:method
func Online(vote, selection [32]byte, proof [64]byte, first, last, dilution, fee uint64) {
	itxn.Submit(itxn.KeyRegistration{VoteLast: at(last), VotePK: vote[:], SelectionPK: selection[:], StateProofPK: proof[:],
		VoteFirst: at(first), Fee: at(fee), VoteKeyDilution: at(dilution)})
}

//tealgo:method
func Offline(never bool) {
	if never {
		itxn.Submit(itxn.KeyRegistration{Nonparticipation: never, Fee: 0})
		return
	}
	itxn.Submit(itxn.KeyRegistration{Note: "offline", Fee: itxn.DefaultFee()})
}

//tealgo:method
func Mint(total, decimals uint64, frozen bool, unit, name, url bytes, hash [32]byte, roles [4]address) uint64 {
	itxn.Submit(itxn.AssetConfig{Name: name, UnitName: unit, URL: url, Total: at(total), Decimals: at(decimals), DefaultFrozen: frozen,
		MetadataHash: hash[:], Manager: roles[0], Reserve: roles[1], Freeze: roles[2], Clawback: roles[3], Fee: 0})
	return InnerField(0, CreatedAssetID)
}

//tealgo:method
func Change(id uint64, roles [4]address) {
	itxn.Submit(itxn.AssetConfig{Clawback: roles[3], Freeze: roles[2], Asset: at(id), Reserve: roles[1], Manager: roles[0], Fee: 0})
}

//tealgo:method
func Destroy(id uint64) { itxn.Submit(itxn.AssetConfig{Asset: id, Fee: 0}) }

// Renew updates an application.
//
//tealgo:method
func Renew(id uint64, approval, exit bytes) {
	itxn.Submit(itxn.ApplicationCall{ApplicationID: at(id), OnCompletion: 4, ApprovalProgram: approval, ClearStateProgram: exit, Fee: 0})
}

// All puts the literals into one group with a payment.
//
//tealgo:method
func All(id, amount uint64, who address) uint64 {
	itxn.Submit(
		itxn.AssetConfig{Total: at(amount), Fee: 0},
		itxn.Payment{Receiver: who, Amount: at(amount), Fee: 0},
		itxn.KeyRegistration{Fee: 0},
		itxn.ApplicationCall{ApplicationID: id, ApplicationArgs: []bytes{Itob(at(amount + 1))}, Fee: 0},
	)
	return InnerField(0, CreatedAssetID)
}

// Typed gives them to a method of another application.
//
//tealgo:method
func Typed(id, n uint64) {
	Config{ApplicationID: id, Fee: 0}.Note(itxn.AssetConfig{Total: n, Fee: 0}, itxn.KeyRegistration{Fee: 0},
		itxn.ApplicationCall{ApplicationID: id, ApplicationArgs: []bytes{"raw", Itob(n)}, Fee: 0}, at(n))
}

//tealgo:clear
func Clear() bool { return true }
