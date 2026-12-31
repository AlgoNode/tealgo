// Derived from AVM.sol, Copyright (C) 2026 Algorand Foundation.
// License: MIT, see ../LICENSE.
// Source: github.com/algorandfoundation/puya-sol/src/libs/AVM.sol
// at 8285292d4197c786ec7d5c4c5635bb8f69b29cbc.
// Translated to TealGo for the ARC-4 profile, 2026-12-27.

//tealgo:package
package accounts

// Resolve implements AVM.sol's convention for account arguments. A zero
// prefix of 24 bytes and a nonzero suffix name an application by ID.
func Resolve(who address) address {
	raw := AddressBytes(who)
	if who != Zero() && raw[:24] == ZeroBytes(24) {
		escrow, ok := AppParam(ExtractUint64(raw, 24), AppAddress)
		Assert(ok, "account application does not exist")
		return escrow
	}
	return who
}

func Balance(who address) uint64    { return avm.Balance(Resolve(who)) }
func MinBalance(who address) uint64 { return avm.MinBalance(Resolve(who)) }
