// Package transactions reads the group and the own transaction by the packages
// group and tx.
//
//tealgo:app local=1,0
package transactions

import "tealgo/group"
import "tealgo/tx"

//tealgo:bare create NoOp
func Create() {}

//tealgo:readonly
func Payment(i uint64) (uint64, address, address, uint64, uint64, uint64, address, address) {
	return group.Size(), group.TxnSender(i), group.TxnReceiver(i), group.TxnAmount(i), group.TxnFee(i), group.TxnTypeEnum(i), group.TxnRekeyTo(i), group.TxnCloseRemainderTo(i)
}

//tealgo:readonly
func Transfer(i uint64) (address, uint64, uint64, address, uint64) {
	return group.TxnAssetReceiver(i), group.TxnAssetAmount(i), group.TxnAssetID(i), group.TxnAssetCloseTo(i), group.TxnApplicationID(i)
}

//tealgo:method call NoOp,OptIn
func Current(a uint64) (address, uint64, bytes, bytes, uint64, uint64, address, address, address) {
	Assert(tx.FirstValid() == txn.FirstValid && tx.LastValid() == txn.LastValid, "rounds")
	Assert(tx.LastValid() > tx.FirstValid() && len(tx.ID()) == 32 && tx.ApplicationID() == app.ID, "own")
	return tx.Sender(), tx.Fee(), tx.Note(), tx.Lease(), tx.TypeEnum(), tx.GroupIndex(), tx.RekeyTo(), tx.CloseRemainderTo(), tx.AssetCloseTo()
}

//tealgo:method call NoOp,OptIn,CloseOut,DeleteApplication
func Action(b bytes) (bytes, uint64, bytes) {
	name := "none"
	switch tx.OnCompletion() {
	case tx.ActionNoOp:
		name = "NoOp"
	case tx.ActionOptIn:
		name = "OptIn"
	case tx.ActionCloseOut:
		name = "CloseOut"
	case tx.ActionClearState:
		name = "ClearState"
	case tx.ActionUpdateApplication:
		name = "Update"
	case tx.ActionDeleteApplication:
		name = "Delete"
	}
	return name, tx.NumAppArgs(), tx.AppArg(1)
}

// Kinds is behind a transaction of each type.
//
//tealgo:readonly
func Kinds() [6]bool {
	return [6]bool{Group(0).TypeEnum == tx.KindPayment, Group(1).TypeEnum == tx.KindKeyRegistration, Group(2).TypeEnum == tx.KindAssetConfig,
		Group(3).TypeEnum == tx.KindAssetTransfer, Group(4).TypeEnum == tx.KindAssetFreeze, Group(5).TypeEnum == tx.KindApplicationCall}
}

//tealgo:clear
func Clear() bool { return true }
