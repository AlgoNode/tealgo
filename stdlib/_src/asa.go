// Derived from AVM.sol, Copyright (C) 2026 Algorand Foundation.
// License: MIT, see ../LICENSE.
// Source: github.com/algorandfoundation/puya-sol/src/libs/AVM.sol
// at 8285292d4197c786ec7d5c4c5635bb8f69b29cbc.
// Translated to TealGo for the ARC-4 profile, 2026-12-27.

//tealgo:package
package asa

import "tealgo/accounts"

// Each write submits one zero-fee inner transaction. Callers must authorize
// the operation, make its resources available and pool the fee.
func Create(total uint64, decimals uint8, name, symbol string) uint64 {
	return CreateWithDefaultFrozen(total, decimals, name, symbol, false)
}

func CreateWithDefaultFrozen(total uint64, decimals uint8, name, symbol string, frozen bool) uint64 {
	self := app.Address
	itxn.Submit(itxn.AssetConfig{
		Total: total, Decimals: uint64(decimals), Name: bytes(name), UnitName: bytes(symbol), DefaultFrozen: frozen,
		Manager: self, Reserve: self, Freeze: self, Clawback: self, Fee: 0,
	})
	return InnerField(0, CreatedAssetID)
}

func Destroy(id uint64) {
	itxn.Submit(itxn.AssetConfig{Asset: id, Fee: 0})
}

func OptIn(id uint64) {
	itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: app.Address, Amount: 0, Fee: 0})
}

func Freeze(id uint64, holder address, frozen bool) {
	who := accounts.Resolve(holder)
	InnerBegin(afrz)
	InnerSet(FreezeAsset, id)
	InnerSet(FreezeAssetAccount, who)
	InnerSet(FreezeAssetFrozen, frozen)
	InnerFee(0)
	InnerSubmit()
}

// Transfer uses clawback whenever this application controls it, even
// from itself. Never expose this operation without checking the caller.
func Transfer(id uint64, from, to address, amount uint64) {
	sender := accounts.Resolve(from)
	receiver := accounts.Resolve(to)
	clawback, ok := AssetParam(id, AssetClawback)
	Assert(ok, "missing asset")
	self := app.Address
	if clawback != self {
		Assert(sender == self, "transfer requires application sender")
	}
	InnerBegin(axfer)
	InnerFee(0)
	InnerSet(XferAsset, id)
	InnerSet(AssetReceiver, receiver)
	InnerSet(AssetAmount, amount)
	if clawback == self {
		InnerSet(AssetSender, sender)
	}
	InnerSubmit()
}

func Balance(holder address, id uint64) uint64 {
	value, _ := Holding(accounts.Resolve(holder), id, AssetBalance)
	return value
}
func TotalSupply(id uint64) uint64 { value, _ := AssetParam(id, AssetTotal); return value }
func Decimals(id uint64) uint8 {
	value, _ := AssetParam(id, AssetDecimals)
	return Narrow[uint8](value)
}
func UnitName(id uint64) string { value, _ := AssetParam(id, AssetUnitName); return string(value) }
func Name(id uint64) string     { value, _ := AssetParam(id, AssetName); return string(value) }
