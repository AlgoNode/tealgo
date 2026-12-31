// Package closing gives away everything that the application still has. Send
// never does that, so the import of this package is the place to look at.
// Callers must check who calls and where the rest goes. With fee 0 the group
// has to pay.
//
//tealgo:package
package closing

// The ledger reads the zero address as "do not close", and nothing would fail.
var ErrReceiver = errors.New("closes to the zero address")

// Asset sends all units of the asset to an account that holds it and ends the
// holding of the application. The next Payment has 0.1 Algo more to spend.
func Asset(id uint64, to address, fee uint64) {
	Assert(to != Zero(), ErrReceiver)
	itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: to, Amount: 0, AssetCloseTo: to, Fee: fee})
}

// Account sends all Algos away, also the minimum balance. The ledger refuses it
// while the application has a holding, a box, an own asset or an own application.
func Account(to address, fee uint64) {
	Assert(to != Zero(), ErrReceiver)
	itxn.Submit(itxn.Payment{Receiver: to, Amount: 0, CloseRemainderTo: to, Fee: fee})
}
