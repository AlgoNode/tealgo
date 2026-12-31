// What a contract can know about the ledger by itself.
//
//tealgo:app
package known

import "tealgo/ledger"
import "tealgo/tx"

// The fee sinks of MainNet and TestNet, by their genesis files.
const (
	mainNet = Address("Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA")
	testNet = Address("A7NMWS3NT3IUDMLVO26ULGXGIIOUQ3ND2TXSER6EBGRZNOBOUIQXHIBGDE")
)

const given = Template[bytes]("GIVEN")

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Header() (uint64, address, uint64, address, uint64) {
	return ledger.HeaderRound(), ledger.FeeSink(), ledger.BlockTime(), ledger.Proposer(), ledger.Bonus()
}

//tealgo:method
func Spendable(who address) uint64 { return ledger.Spendable(who) }

//tealgo:method
func AccountOf(id uint64) address { return ledger.AccountOf(id) }

//tealgo:method
func Holds(who address, id uint64) bool { return ledger.HoldsAsset(who, id) }

//tealgo:readonly
func Literals() (address, address, address) { return mainNet, testNet, Address(given) }

//tealgo:readonly
func Durations() (uint64, uint64, uint64, uint64, uint64) {
	return ledger.Minute, ledger.Hour, ledger.Day, ledger.Week, ledger.Year
}

// Kinds is the last one of six transactions of all kinds.
//
//tealgo:method
func Kinds() {
	Assert(Group(0).TypeEnum == tx.KindPayment, "payment")
	Assert(Group(1).TypeEnum == tx.KindKeyRegistration, "key registration")
	Assert(Group(2).TypeEnum == tx.KindAssetConfig, "asset config")
	Assert(Group(3).TypeEnum == tx.KindAssetTransfer, "asset transfer")
	Assert(Group(4).TypeEnum == tx.KindAssetFreeze, "asset freeze")
	Assert(Group(5).TypeEnum == tx.KindApplicationCall, "application call")
}

//tealgo:method call NoOp,OptIn,CloseOut,UpdateApplication,DeleteApplication
func Action() bytes {
	switch txn.OnCompletion {
	case tx.ActionNoOp:
		return "NoOp"
	case tx.ActionOptIn:
		return "OptIn"
	case tx.ActionCloseOut:
		return "CloseOut"
	case tx.ActionClearState:
		return "ClearState"
	case tx.ActionUpdateApplication:
		return "UpdateApplication"
	case tx.ActionDeleteApplication:
		return "DeleteApplication"
	default:
		return "none"
	}
}

//tealgo:clear
func Clear() bool { return true }
