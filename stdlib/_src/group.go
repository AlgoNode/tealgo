// Derived from AVM.sol, Copyright (C) 2026 Algorand Foundation.
// License: MIT, see ../LICENSE.
// Source: github.com/algorandfoundation/puya-sol/src/libs/AVM.sol
// at 8285292d4197c786ec7d5c4c5635bb8f69b29cbc.
// Translated to TealGo for the ARC-4 profile, 2026-12-27.

//tealgo:package
package group

func Size() uint64                         { return global.GroupSize }
func TxnSender(i uint64) address           { return Group(i).Sender }
func TxnReceiver(i uint64) address         { return Group(i).Receiver }
func TxnAmount(i uint64) uint64            { return Group(i).Amount }
func TxnAssetReceiver(i uint64) address    { return Group(i).AssetReceiver }
func TxnAssetAmount(i uint64) uint64       { return Group(i).AssetAmount }
func TxnAssetID(i uint64) uint64           { return Group(i).XferAsset }
func TxnApplicationID(i uint64) uint64     { return Group(i).ApplicationID }
func TxnFee(i uint64) uint64               { return Group(i).Fee }
func TxnTypeEnum(i uint64) uint64          { return Group(i).TypeEnum }
func TxnRekeyTo(i uint64) address          { return Group(i).RekeyTo }
func TxnCloseRemainderTo(i uint64) address { return Group(i).CloseRemainderTo }
func TxnAssetCloseTo(i uint64) address     { return Group(i).AssetCloseTo }
