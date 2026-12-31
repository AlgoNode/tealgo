// A vault for one Smart ASA of another application. A deposit is a transfer of
// the holder and a call of deposit in one group. The vault counts what arrived.
//
//tealgo:app global=3,0
package smartvault

import "tealgo/smartasaclient"

var (
	assetID    = Global[uint64]("asset")
	controller = Global[uint64]("controller")
	counted    = Global[uint64]("counted") // units that belong to somebody
	shares     = BoxMap[address, uint64]("s")
)

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Open(id, control uint64) {
	Assert(txn.Sender == app.Creator, "only the creator")
	Assert(!assetID.Exists(), "open already")
	smartasaclient.Verify(id, control)
	smartasaclient.OptIn(id)
	assetID.Set(id)
	controller.Set(control)
	counted.Set(0)
}

// Deposit credits the caller with all units that nobody has yet.
//
//tealgo:method
func Deposit() uint64 {
	held, before := smartasaclient.Held(assetID.Must()), counted.Must()
	Assert(held > before, "nothing arrived")
	who := txn.Sender
	shares.Set(who, shares.GetOr(who, 0)+held-before)
	counted.Set(held)
	return held - before
}

//tealgo:method
func Withdraw(amount uint64) {
	who := txn.Sender
	have := shares.GetOr(who, 0)
	Assert(amount <= have, "more than deposited")
	if amount == have {
		_ = shares.Delete(who)
	} else {
		shares.Set(who, have-amount)
	}
	counted.Set(counted.Must() - amount)
	smartasaclient.Send(assetID.Must(), controller.Must(), amount, who)
}

//tealgo:clear
func Clear() bool { return true }
