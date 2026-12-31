// Derived from AVM.sol, Copyright (C) 2026 Algorand Foundation.
// License: MIT, see ../LICENSE.
// Source: github.com/algorandfoundation/puya-sol/src/libs/AVM.sol
// at 8285292d4197c786ec7d5c4c5635bb8f69b29cbc.
// Translated to TealGo for the ARC-4 profile, 2026-12-27.

//tealgo:package
package tx

// Our own names for the numbers of TypeEnum: Group(i).TypeEnum == tx.KindPayment.
const (
	KindPayment         uint64 = 1
	KindKeyRegistration uint64 = 2
	KindAssetConfig     uint64 = 3
	KindAssetTransfer   uint64 = 4
	KindAssetFreeze     uint64 = 5
	KindApplicationCall uint64 = 6
)

// The same for OnCompletion: txn.OnCompletion == tx.ActionNoOp.
const (
	ActionNoOp              uint64 = 0
	ActionOptIn             uint64 = 1
	ActionCloseOut          uint64 = 2
	ActionClearState        uint64 = 3
	ActionUpdateApplication uint64 = 4
	ActionDeleteApplication uint64 = 5
)

func Sender() address           { return txn.Sender }
func Fee() uint64               { return txn.Fee }
func FirstValid() uint64        { return txn.FirstValid }
func LastValid() uint64         { return txn.LastValid }
func Note() bytes               { return txn.Note }
func Lease() bytes              { return txn.Lease }
func TypeEnum() uint64          { return txn.TypeEnum }
func GroupIndex() uint64        { return txn.GroupIndex }
func ID() bytes                 { return txn.TxID }
func RekeyTo() address          { return txn.RekeyTo }
func CloseRemainderTo() address { return txn.CloseRemainderTo }
func AssetCloseTo() address     { return txn.AssetCloseTo }
func ApplicationID() uint64     { return txn.ApplicationID }
func OnCompletion() uint64      { return txn.OnCompletion }
func NumAppArgs() uint64        { return txn.NumAppArgs }
func AppArg(i uint64) bytes     { return txn.ApplicationArgs[i] }
