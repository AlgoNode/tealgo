// Derived from AVM.sol, Copyright (C) 2026 Algorand Foundation.
// License: MIT, see ../LICENSE.
// Source: github.com/algorandfoundation/puya-sol/src/libs/AVM.sol
// at 8285292d4197c786ec7d5c4c5635bb8f69b29cbc.
// Translated to TealGo for the ARC-4 profile, 2026-12-27.

//tealgo:package
package scratch

// Restrict run-time slots to the range AVM.sol reserves for exchange.
// Literal slots keep the compiler's scratch allocator out of that range.
func Store(slot uint64, value uint64) { put(slot, value) }

func StoreBytes(slot uint64, value bytes) { put(slot, value) }

func LoadSelf(slot uint64) uint64 { return get[uint64](slot) }

func LoadBytesSelf(slot uint64) bytes { return get[bytes](slot) }

// Load and LoadBytes read a member before this call. They do not ask whose
// program wrote the slot: check Group(i).ApplicationID.
func Load(i, slot uint64) uint64 { return from[uint64](i, slot) }

func LoadBytes(i, slot uint64) bytes { return from[bytes](i, slot) }

func put[T uint64 | bytes](slot uint64, value T) {
	switch slot {
	case 11:
		ScratchPut(11, value)
	case 12:
		ScratchPut(12, value)
	case 13:
		ScratchPut(13, value)
	case 14:
		ScratchPut(14, value)
	case 15:
		ScratchPut(15, value)
	case 16:
		ScratchPut(16, value)
	case 17:
		ScratchPut(17, value)
	case 18:
		ScratchPut(18, value)
	case 19:
		ScratchPut(19, value)
	case 20:
		ScratchPut(20, value)
	default:
		Trap()
	}
}

func get[T uint64 | bytes](slot uint64) T {
	switch slot {
	case 11:
		return ScratchGet[T](11)
	case 12:
		return ScratchGet[T](12)
	case 13:
		return ScratchGet[T](13)
	case 14:
		return ScratchGet[T](14)
	case 15:
		return ScratchGet[T](15)
	case 16:
		return ScratchGet[T](16)
	case 17:
		return ScratchGet[T](17)
	case 18:
		return ScratchGet[T](18)
	case 19:
		return ScratchGet[T](19)
	case 20:
		return ScratchGet[T](20)
	default:
		Trap()
	}
}

func from[T uint64 | bytes](i, slot uint64) T {
	switch slot {
	case 11:
		return GroupScratch[T](i, 11)
	case 12:
		return GroupScratch[T](i, 12)
	case 13:
		return GroupScratch[T](i, 13)
	case 14:
		return GroupScratch[T](i, 14)
	case 15:
		return GroupScratch[T](i, 15)
	case 16:
		return GroupScratch[T](i, 16)
	case 17:
		return GroupScratch[T](i, 17)
	case 18:
		return GroupScratch[T](i, 18)
	case 19:
		return GroupScratch[T](i, 19)
	case 20:
		return GroupScratch[T](i, 20)
	default:
		Trap()
	}
}
