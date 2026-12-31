// A small safe. Only the creator puts something in, and in the end the creator
// empties it with the package closing.
//
//tealgo:app
package safe

import "tealgo/closing"

var notes = BoxMap[uint64, bytes]("n")

func onlyCreator() { Assert(txn.Sender == app.Creator, "only the creator") }

//tealgo:create
func Create() {}

// Join opts in to an asset.
//
//tealgo:method
func Join(id uint64) {
	onlyCreator()
	itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: app.Address, Amount: 0, Fee: 0})
}

// Leave sends all units of an asset away and opts out. With fee 0 the group pays.
//
//tealgo:method
func Leave(id uint64, to address, fee uint64) {
	onlyCreator()
	closing.Asset(id, to, fee)
}

// Empty sends all Algos away.
//
//tealgo:method
func Empty(to address, fee uint64) {
	onlyCreator()
	closing.Account(to, fee)
}

//tealgo:method
func Keep(key uint64, note bytes) {
	onlyCreator()
	notes[key] = note
}

//tealgo:method
func Remove(key uint64) {
	onlyCreator()
	delete(notes, key)
}

//tealgo:readonly
func Holds(key uint64) bool { return notes.Exists(key) }

//tealgo:clear
func Clear() bool { return true }
