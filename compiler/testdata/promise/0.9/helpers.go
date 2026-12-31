// Package helpers uses the small packages of the library: every function that
// needs no state of its own.
//
//tealgo:app extra=3
package helpers

import "tealgo/accounts"
import "tealgo/asa"
import "tealgo/bin"
import "tealgo/bits"
import "tealgo/closing"
import "tealgo/crypto"
import "tealgo/fixed"
import "tealgo/globals"
import "tealgo/guard"
import "tealgo/math"
import "tealgo/scratch"
import "tealgo/send"

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Mint(total uint64, frozen bool) (uint64, uint64) {
	return asa.Create(total, 2, "Name", "UN"), asa.CreateWithDefaultFrozen(total, 0, "Cold", "CO", frozen)
}

//tealgo:method
func Move(id uint64, from, to address, n uint64) uint64 {
	asa.Transfer(id, from, to, n)
	return asa.Balance(to, id)
}

//tealgo:method
func Freeze(id uint64, who address, on bool) { asa.Freeze(id, who, on) }

//tealgo:method
func Destroy(id uint64) { asa.Destroy(id) }

//tealgo:method
func Join(id uint64) { asa.OptIn(id) }

//tealgo:readonly
func Asset(id uint64) (uint64, uint8, string, string) {
	return asa.TotalSupply(id), asa.Decimals(id), asa.UnitName(id), asa.Name(id)
}

//tealgo:readonly
func Account(who address) (address, bool, uint64) {
	return accounts.Resolve(who), accounts.Balance(who) == Balance(who), accounts.MinBalance(who)
}

//tealgo:readonly
func Here() (bool, bool, bool, uint64, bool) {
	return globals.CurrentApplicationID() == app.ID && globals.CurrentApplicationAddress() == app.Address, globals.CreatorAddress() == app.Creator,
		globals.GroupID() == global.GroupID, globals.CallerApplicationID(),
		globals.LatestTimestamp() == global.LatestTimestamp && globals.Round() == global.Round && globals.OpcodeBudget() > 100
}

//tealgo:method
func Pay(to address, n, fee uint64) { send.Payment(to, n, fee) }

//tealgo:method
func Hand(id uint64, to address, n, fee uint64) { send.Asset(id, to, n, fee) }

//tealgo:readonly
func Hashes(data bytes) (bytes, bytes) { return crypto.SHA512_256(data), crypto.SHA3_256(data) }

//tealgo:readonly
func Verify(data, sig, key bytes) bool { return crypto.Ed25519VerifyBare(data, sig, key) }

//tealgo:readonly
func Falcon(data, sig bytes) bool { return crypto.FalconVerify(data, sig, Group(0).ApplicationArgs[1]) }

//tealgo:readonly
func Vrf(data, proof, key bytes) (bytes, bool) { return crypto.VRFVerify(data, proof, key) }

// Fill keeps a word in half of the slots and text in the others.
//
//tealgo:method
func Fill(base uint64) (uint64, bytes) {
	for i := range 5 {
		scratch.Store(11+i, base+i)
		scratch.StoreBytes(16+i, Itob(base+i))
	}
	return scratch.LoadSelf(12), scratch.LoadBytesSelf(17)
}

//tealgo:readonly
func Peek(at, slot uint64) (uint64, bytes) {
	return scratch.Load(at, slot), scratch.LoadBytes(at, slot+5)
}

//tealgo:readonly
func Guard(which, i uint64, from, to address, id, n uint64) {
	switch which {
	case 0:
		guard.NoRekey(Group(i))
	case 1:
		guard.Payment(Group(i), from, to, n)
	default:
		guard.AssetTransfer(Group(i), from, to, id, n)
	}
}

//tealgo:readonly
func Reasons() [8]string {
	Assert(true, closing.ErrReceiver)
	Assert(true, guard.ErrKind)
	Assert(true, guard.ErrSender)
	Assert(true, guard.ErrReceiver)
	Assert(true, guard.ErrAmount)
	Assert(true, guard.ErrAsset)
	Assert(true, guard.ErrClawback)
	Assert(true, guard.ErrClose)
	Assert(true, guard.ErrRekey)
	Assert(true, fixed.ErrScale)
	Assert(true, fixed.ErrRounding)
	return [8]string{}
}

//tealgo:readonly
func Scale(a, b, d uint64) ([4]uint64, [3]uint64) {
	return [4]uint64{fixed.MulFloor(a, b, d), fixed.MulCeil(a, b, d), fixed.DivFloor(a, b, d), fixed.DivCeil(a, b, d)},
		[3]uint64{fixed.Rescale(a, b, d, fixed.Floor), fixed.Rescale(a, b, d, fixed.Ceil), fixed.Rescale(a, b, d, fixed.Nearest)}
}

//tealgo:readonly
func Round(a, b, d, how uint64) uint64 { return fixed.Rescale(a, b, d, fixed.Rounding(how)) }

//tealgo:readonly
func Calc(a, b, d uint64) [9]uint64 {
	return [9]uint64{math.Min(a, b), math.Max(a, b), math.Clamp(a, b, d), math.AbsDiff(a, b), math.Average(a, b), math.DivCeil(a, b),
		math.MulDivCeil(a, b, d), math.MulDivRound(a, b, d), math.GCD(a, b)}
}

//tealgo:readonly
func Roots(n uint64) (uint64, uint64, uint64) { return math.Pow10(n), math.Log2(n), math.SqrtCeil(n) }

//tealgo:readonly
func Words(x bytes, at uint64) (uint64, uint64, uint64) {
	return bin.ExtractUint16(x, at), bin.ExtractUint32(x, at), bin.ExtractUint64(x, at)
}

//tealgo:readonly
func Pad(x bytes, n uint64, wide uint256) (bytes, bytes, uint64) {
	return bin.PadLeft(x, n), bin.PadRight(x, n), bits.BitLength(wide)
}

//tealgo:clear
func Clear() bool { return true }
