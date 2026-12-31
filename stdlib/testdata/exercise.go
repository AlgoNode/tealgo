// Test fixture for isolated ledgers only. The asset methods deliberately
// accept any caller so tests can inspect both clawbacks and ordinary sends.
// Every method returns what the library answered. The test compares it with
// transactions and ledger state that it made itself.
//
//tealgo:app extra=3
package exercise

import "tealgo/asa"
import "tealgo/accounts"
import "tealgo/tx"
import "tealgo/globals"
import "tealgo/group"
import "tealgo/crypto"
import "tealgo/bits"
import "tealgo/math"
import "tealgo/bin"
import "tealgo/scratch"
import "tealgo/guard"
import "tealgo/send"
import "tealgo/fixed"

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func InitApp() {}

//tealgo:method
func Mint(total uint64, decimals uint8, name, symbol string) uint64 {
	return asa.Create(total, decimals, name, symbol)
}

//tealgo:method
func MintFrozen(total uint64, decimals uint8, name, symbol string, frozen bool) uint64 {
	return asa.CreateWithDefaultFrozen(total, decimals, name, symbol, frozen)
}

//tealgo:method
func Destroy(id uint64) { asa.Destroy(id) }

//tealgo:method
func Opt(id uint64) { asa.OptIn(id) }

//tealgo:method
func Freeze(id uint64, holder address, on bool) { asa.Freeze(id, holder, on) }

//tealgo:method
func Transfer(id uint64, from, to address, amount uint64) { asa.Transfer(id, from, to, amount) }

//tealgo:readonly
func Info(id uint64) (uint64, uint8, string, string) {
	return asa.TotalSupply(id), asa.Decimals(id), asa.UnitName(id), asa.Name(id)
}

//tealgo:readonly
func Holding(id uint64, holder address) uint64 { return asa.Balance(holder, id) }

//tealgo:readonly
func Resolve(who address) address { return accounts.Resolve(who) }

//tealgo:readonly
func Balance(who address) uint64 { return accounts.Balance(who) }

//tealgo:readonly
func Least(who address) uint64 { return accounts.MinBalance(who) }

//tealgo:readonly
func Member(i uint64) (address, address, uint64, address, uint64, uint64, uint64, uint64, uint64, address, address, address, uint64) {
	return group.TxnSender(i), group.TxnReceiver(i), group.TxnAmount(i),
		group.TxnAssetReceiver(i), group.TxnAssetAmount(i), group.TxnAssetID(i),
		group.TxnApplicationID(i), group.TxnFee(i), group.TxnTypeEnum(i),
		group.TxnRekeyTo(i), group.TxnCloseRemainderTo(i), group.TxnAssetCloseTo(i), group.Size()
}

//tealgo:method call NoOp,OptIn
func Current(a uint64, b bytes) (address, uint64, uint64, uint64, bytes, bytes, uint64, uint64, bytes, address, address, address, uint64, uint64, uint64) {
	return tx.Sender(), tx.Fee(), tx.FirstValid(), tx.LastValid(), tx.Note(), tx.Lease(), tx.TypeEnum(), tx.GroupIndex(), tx.ID(),
		tx.RekeyTo(), tx.CloseRemainderTo(), tx.AssetCloseTo(), tx.ApplicationID(), tx.OnCompletion(), tx.NumAppArgs()
}

//tealgo:readonly
func Argument(i uint64, b bytes) bytes { return tx.AppArg(i) }

//tealgo:readonly
func Environment() (uint64, address, address, bytes, uint64, uint64, uint64) {
	return globals.CurrentApplicationID(), globals.CurrentApplicationAddress(), globals.CreatorAddress(),
		globals.GroupID(), globals.LatestTimestamp(), globals.Round(), globals.CallerApplicationID()
}

//tealgo:readonly
func Budget() (uint64, uint64) { return globals.OpcodeBudget(), global.OpcodeBudget } // the second read is without the library

//tealgo:readonly
func Hashes(data bytes) (bytes, bytes) { return crypto.SHA512_256(data), crypto.SHA3_256(data) }

//tealgo:readonly
func Verify(which uint64, data, sig, key bytes) bool {
	if which == 0 {
		return crypto.Ed25519VerifyBare(data, sig, key)
	}
	return crypto.FalconVerify(data, sig, key)
}

//tealgo:readonly
func Vrf(data, proof, key bytes) (bytes, bool) { return crypto.VRFVerify(data, proof, key) }

// Fill stores a different word in each slot, then reads all of them.
//
//tealgo:method
func Fill(base uint64) bytes {
	for i := range 10 {
		scratch.Store(11+i, base+i)
	}
	out := ""
	for i := range 10 {
		out += Itob(scratch.LoadSelf(11 + i))
	}
	return out
}

//tealgo:method
func FillBytes(base uint64) bytes {
	for i := range 10 {
		scratch.StoreBytes(11+i, Itob(base+i))
	}
	out := ""
	for i := range 10 {
		out += scratch.LoadBytesSelf(11 + i)
	}
	return out
}

//tealgo:method
func Peek(at uint64) bytes {
	out := ""
	for i := range 10 {
		out += Itob(scratch.Load(at, 11+i))
	}
	return out
}

//tealgo:method
func PeekBytes(at uint64) bytes {
	out := ""
	for i := range 10 {
		out += scratch.LoadBytes(at, 11+i)
	}
	return out
}

// Slot makes one access, for the refusals. The last two mix the kinds.
//
//tealgo:method
func Slot(op, at, n uint64) bytes {
	switch op {
	case 0:
		scratch.Store(n, 1)
	case 1:
		return Itob(scratch.LoadSelf(n))
	case 2:
		return Itob(scratch.Load(at, n))
	case 3:
		scratch.StoreBytes(n, Itob(1))
	case 4:
		return scratch.LoadBytesSelf(n)
	case 5:
		return scratch.LoadBytes(at, n)
	case 6:
		scratch.Store(n, 1)
		return scratch.LoadBytesSelf(n)
	default:
		scratch.StoreBytes(n, Itob(1))
		return Itob(scratch.LoadSelf(n))
	}
	return ""
}

//tealgo:readonly
func Bit(x uint256) uint64 { return bits.BitLength(x) }

//tealgo:readonly
func Codec(x bytes) bytes { return Encode(Decode[uint64](x)) }

type entry struct {
	Count uint64
	Text  string
	Small uint16
}

// Record returns the fields that it decoded and their encoding by the program.
//
//tealgo:readonly
func Record(x bytes) (uint64, string, uint16, bytes) {
	e := Decode[entry](x)
	return e.Count, e.Text, e.Small, Encode(entry{Count: e.Count, Text: e.Text, Small: e.Small})
}

// Reply decodes logs that the test makes up.
//
//tealgo:readonly
func Reply(log bytes) uint64 { return DecodeLog[uint64](log) }

//tealgo:readonly
func Replies(log bytes) (uint64, string, uint16) {
	e := DecodeLog[entry](log)
	return e.Count, e.Text, e.Small
}

type fixture struct {
	On    bool
	Off   bool
	Who   address
	Marks [9]bool
	Rate  ufixed64x6
}

//tealgo:readonly
func Sizes() (uint64, uint64, uint64, uint64) {
	return SizeOf[bool](), SizeOf[fixture](), SizeOf[[3]fixture](), SizeOf[[4000]uint64]()
}

type other interface {
	Set(values []uint64, payment pay, who account) bool
}

//tealgo:readonly
func Constants() (bytes, bytes, bytes, bytes, bytes, bytes) {
	return Selector(Record), Selector(other.Set), Selector("record(byte[])(uint64,string,uint16,byte[])"),
		FromHex("00Ff7f80"), FromBase32("AD7X7AA"), FromBase64("AP9/gA==")
}

// Check runs one guard for the member i.
//
//tealgo:readonly
func Check(which, i uint64, from, to address, id, n uint64) {
	switch which {
	case 0:
		guard.NoRekey(Group(i))
	case 1:
		guard.Payment(Group(i), from, to, n)
	default:
		guard.AssetTransfer(Group(i), from, to, id, n)
	}
}

//tealgo:method
func Give(to address, n, fee uint64) { send.Payment(to, n, fee) }

//tealgo:method
func Hand(id uint64, to address, n, fee uint64) { send.Asset(id, to, n, fee) }

//tealgo:readonly
func Scale(op, a, b, d, round uint64) uint64 {
	switch op {
	case 0:
		return fixed.MulFloor(a, b, d)
	case 1:
		return fixed.MulCeil(a, b, d)
	case 2:
		return fixed.DivFloor(a, b, d)
	case 3:
		return fixed.DivCeil(a, b, d)
	default:
		return fixed.Rescale(a, b, d, fixed.Rounding(round))
	}
}

//tealgo:readonly
func Calc(op, a, b, d uint64) uint64 {
	switch op {
	case 0:
		return math.Min(a, b)
	case 1:
		return math.Max(a, b)
	case 2:
		return math.Clamp(a, b, d)
	case 3:
		return math.AbsDiff(a, b)
	case 4:
		return math.Average(a, b)
	case 5:
		return math.DivCeil(a, b)
	case 6:
		return math.MulDivCeil(a, b, d)
	case 7:
		return math.MulDivRound(a, b, d)
	case 8:
		return math.Pow10(a)
	case 9:
		return math.Log2(a)
	case 10:
		return math.SqrtCeil(a)
	default:
		return math.GCD(a, b)
	}
}

//tealgo:readonly
func Word(width uint64, x bytes, at uint64) uint64 {
	switch width {
	case 2:
		return bin.ExtractUint16(x, at)
	case 4:
		return bin.ExtractUint32(x, at)
	default:
		return bin.ExtractUint64(x, at)
	}
}

//tealgo:readonly
func Pad(left bool, x bytes, n uint64) bytes {
	if left {
		return bin.PadLeft(x, n)
	}
	return bin.PadRight(x, n)
}

//tealgo:clear
func Clear() bool { return true }
