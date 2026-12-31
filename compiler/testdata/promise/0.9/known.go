// Package known asks the ledger by the package of that name.
//
//tealgo:app
package known

import "tealgo/ledger"

//tealgo:bare create NoOp
func Create() {}

//tealgo:readonly
func Header() (bool, bool, bool, address, uint64) {
	at := ledger.HeaderRound()
	return at < global.Round, ledger.FeeSink() == Block(at, BlkFeeSink), ledger.BlockTime() == Block(at, BlkTimestamp), ledger.Proposer(), ledger.Bonus()
}

//tealgo:readonly
func Funds(who address, coin, id uint64) (uint64, bool, address) {
	return ledger.Spendable(who), ledger.HoldsAsset(who, coin), ledger.AccountOf(id)
}

//tealgo:readonly
func Times() ([5]uint64, bool) {
	Assert(true, ledger.ErrApp)
	return [5]uint64{ledger.Minute, ledger.Hour, ledger.Day, ledger.Week, ledger.Year}, true
}

//tealgo:clear
func Clear() bool { return true }
