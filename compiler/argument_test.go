package compiler

import (
	"cmp"
	"crypto/sha512"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The sender of a transaction chooses the arguments, all fields and the group, and
// has seen every earlier signature. A program builds only if the source fixes what
// each risky field is tested against, or if a key of it signs the whole transaction.
// Each kind of refused programs has neighbours that build. Many of the refused ones
// are sound, but only by more than the compiler looks at.
// The programs of a line that starts with @any must settle all risks.
func TestSettledArguments(t *testing.T) {
	head := `//tealgo:lsig
package p
type Terms struct {
	A bytes
	B bytes
}
type Prices struct {
	A bytes
	B uint64
}
const KEY = FromHex("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a")
const COMMIT = FromHex("41ef4bb0b23661e66301aac36066912dac037827b4ae63a7b1165a5aa93ed4eb")
const FEES = FromHex("00000000000003e800000000000007d0")
const RSA = FromHex("ff` + strings.Repeat("00", 255) + `")
const TAG = "0123456789abcdef"
func is(x, y bytes) { Assert(Hash(sha256, x + y) == COMMIT) }
func five() uint64 { return 5 }
func same(x uint64) uint64 { return x }
//tealgo:sign appl allow=rekey
func Approve(a, b, c, sig bytes, n, m uint64, xs, ys []uint64, four [4]uint64, terms Terms, prices Prices, who address, on bool, p [4]byte, q [8]byte, r [16]byte) bool {
`
	for _, group := range []struct{ name, refused, builds string }{
		{"joined values", `
Assert(Hash(sha256, a + b) == COMMIT); return txn.Fee <= Btoi(a)
Assert(Hash(sha256, a + b) == COMMIT); return txn.Fee <= Btoi(b)
Assert(a + b == FEES); return txn.Fee <= Btoi(a)
Assert(VerifyEd25519(a + b, sig, KEY)); return txn.Fee <= Btoi(a)
Assert(VerifyFalcon(FalconDet1024, a + b, sig, ZeroBytes(1761) + KEY)); return txn.Fee <= Btoi(a)
Assert(Hash(sha256, a + b + c) == COMMIT); return txn.Fee <= Btoi(b)
Assert(Hash(sha256, "x" + a + Itob(n) + b) == COMMIT); return txn.Fee <= n
Assert(Hash(sha256, Hash(sha256, a + b)) == COMMIT); return txn.Fee <= Btoi(b)
Assert(Hash(sha256, a + txn.Note) == COMMIT); return txn.Fee <= Btoi(a)
Assert(Hash(sha256, Encode(xs) + Encode(ys)) == COMMIT); return txn.Fee <= ys[0]
Assert(a + b == FEES); return txn.Fee <= ExtractUint64(b, 0)
Assert(string(a) + string(b) == "10001"); return txn.Fee <= len(a) * 100000
is(a, b); return txn.Fee <= Btoi(a)
Assert(Btoi(a) == 1); return txn.Fee <= len(a) * 1000000
Assert(BigEq(BigBytes(a), BigBytes("a"))); return txn.Fee <= len(a) * 1000000
Assert(Hash(sha256, a + a) == COMMIT); return txn.Fee <= Btoi(a)
Assert(Hash(sha256, a[:n] + b) == COMMIT); return txn.Fee <= Btoi(b)
Assert(len(a) <= 8); Assert(Hash(sha256, a + b) == COMMIT); return txn.Fee <= Btoi(b)
Assert(len(a) == n); Assert(Hash(sha256, a + b) == COMMIT); return txn.Fee <= Btoi(b)
Assert(len(a) == len(c)); Assert(Hash(sha256, a + b) == COMMIT); return txn.Fee <= Btoi(b)
Assert(VerifyEd25519(a, sig, KEY)); Assert(Hash(sha256, a + b) == COMMIT); return txn.Fee <= Btoi(b)
if on { Assert(len(a) == 8) }; Assert(Hash(sha256, a + b) == COMMIT); return txn.Fee <= Btoi(b)
return VerifyEd25519(a + Itob(txn.Fee) + b, sig, KEY)
return Hash(sha256, a + Itob(txn.Fee) + b) == COMMIT
return VerifyEd25519(Itob(txn.Fee + n), sig, KEY)
return VerifyEd25519(Itob(txn.Fee) + "x", sig, a + "y")
Assert(len(a) == 8); Assert(Hash(sha256, a + b) == COMMIT); return txn.Fee <= Btoi(a)
Assert(Hash(sha256, a + b) == COMMIT); Assert(len(a) == 8); return txn.Fee <= Btoi(b)
Assert(Hash(sha256, a + b + c) == COMMIT); Assert(len(a) == 8 && len(c) == 1); return txn.Fee <= Btoi(b)
Assert(Hash(sha256, Itob(len(a)) + a + b) == COMMIT); return txn.Fee <= Btoi(b)
Assert(Hash(sha256, Itob(n) + a) == COMMIT); return txn.Fee <= n && txn.Note == a
Assert(Hash(sha256, "x" + a + "y") == COMMIT); return txn.Fee <= Btoi(a)
Assert(Hash(sha256, a + AddressBytes(txn.Sender)) == COMMIT); return txn.Fee <= Btoi(a)
Assert(a + b == FEES); return txn.Fee <= ExtractUint64(a + b, 0)
return Hash(sha256, Itob(txn.Fee) + a) == COMMIT
return Extract(Hash(sha256, a + Itob(txn.Fee)), 0, 16) == TAG
switch Hash(sha256, a + Itob(txn.Fee)) { case COMMIT: return true; case KEY: return n == 5 }; return false
Assert(Hash(sha256, q[:] + b) == COMMIT); return txn.Fee <= Btoi(q[:])
if on { return Hash(sha256, b) == KEY && txn.Fee == 0 }; Assert(Hash(sha256, p[:] + b) == COMMIT); return txn.Fee <= Btoi(p[:])
Assert(Hash(sha256, r[:] + b) == COMMIT); return txn.Fee <= Btoi(r[:8])
x := a + b; Assert(Hash(sha256, x) == COMMIT); return txn.Fee <= Btoi(b)
Assert(Hash(sha256, Replace(ZeroBytes(40), n, a)) == COMMIT); return txn.Fee <= Btoi(a)
Assert(Hash(sha256, BytesXor(a, b)) == COMMIT); return txn.Fee <= Btoi(a)
if on { Assert(Hash(sha256, q[:] + b) == COMMIT); return txn.Fee <= Btoi(q[:]) }; Assert(Hash(sha256, p[:] + b)[0:20] == COMMIT[0:20]); return txn.Fee <= Btoi(p[:])
if on { Assert(Hash(sha256, q[:] + b) == COMMIT); return txn.Fee <= Btoi(q[:]) }; Assert(Hash(sha256, p[:] + b) + "x" == COMMIT + "x"); return txn.Fee <= Btoi(p[:])
if on { Assert(Hash(sha256, q[:] + b) == COMMIT); return txn.Fee <= Btoi(q[:]) }; switch Hash(sha256, p[:] + b) { case COMMIT: return txn.Fee <= Btoi(p[:]) }; return false
`, `
Assert(Hash(sha256, a) == COMMIT); return txn.Fee <= Btoi(a)
Assert(Hash(sha256, Encode(terms)) == COMMIT); return txn.Fee <= Btoi(terms.B)
Assert(Hash(sha256, Encode(prices)) == COMMIT); return txn.Fee <= prices.B
Assert(Btoi(a) == 1); return txn.Fee <= Btoi(a)
Assert(Hash(sha256, a[n:]) == COMMIT); return txn.Fee <= Btoi(a[n:])
return Hash(sha256, Itob(txn.Fee)) == COMMIT
return Hash(sha256, "x" + Itob(txn.Fee)) == COMMIT
Assert(Hash(sha256, Itob(n)) == COMMIT); return txn.Fee <= n
Assert(Hash(sha256, a) == COMMIT); return txn.Fee <= Btoi(a[:8]) && txn.Note == a[8:]
Assert(Hash(sha3_256, a) == Hash(sha256, AddressBytes(txn.Sender))); return txn.Fee <= Btoi(a[:8])
@any Assert(Hash(sha256, a) == COMMIT); return txn.Fee == 0 && txn.RekeyTo == Zero() && txn.AssetCloseTo == Zero() && txn.CloseRemainderTo == AsAddress(a[8:40])
`},
		{"other fields", `
return txn.Fee <= txn.Amount
return txn.Fee <= Group(0).Amount && txn.GroupIndex == 1
return Itob(txn.Fee) == txn.Note
return Hash(sha256, Itob(txn.Fee)) == txn.Lease
return txn.Fee <= txn.FirstValid * 1000
return txn.Fee <= Block(txn.FirstValid - 1, BlkTimestamp)
return txn.Fee <= Block(5, BlkTimestamp)
return txn.Fee <= Btoi(txn.ApplicationArgs[0])
return txn.Fee <= txn.GroupIndex * 1000000
return txn.Fee <= len(txn.Note) * 1000000
return txn.Fee + txn.Amount < 9
return txn.Fee - txn.Amount < 9
return txn.Fee ^ txn.Amount == 0
Assert(txn.Amount > 5); return txn.Fee <= txn.Amount
limit := 1; for i := range txn.Amount { if i > 0 { limit *= 2 } }; return txn.Fee < limit
@any return txn.RekeyTo == txn.Receiver && txn.CloseRemainderTo == Zero() && txn.AssetCloseTo == Zero() && txn.Fee < 9
@any return txn.RekeyTo == txn.CloseRemainderTo && txn.CloseRemainderTo == txn.AssetCloseTo && txn.Fee < 9
@any return txn.RekeyTo == Group(0).Sender && txn.GroupIndex == 1 && txn.CloseRemainderTo == Zero() && txn.AssetCloseTo == Zero() && txn.Fee < 9
`, `
Assert(txn.Amount == 5); return txn.Fee <= txn.Amount
return txn.Amount == 5 && txn.Fee <= txn.Amount
limit := 1; if txn.Amount > 5 { limit = 2 }; return txn.Fee < limit
return txn.Fee < 9 && txn.Fee < txn.Amount
return txn.Fee <= global.MinTxnFee
@any return txn.RekeyTo == Zero() && txn.CloseRemainderTo == txn.RekeyTo && txn.AssetCloseTo == txn.CloseRemainderTo && txn.Fee < 9
@any return txn.RekeyTo == txn.Sender && txn.CloseRemainderTo == txn.Receiver && txn.Receiver == Zero() && txn.AssetCloseTo == Zero() && txn.Fee < 9
`},
		{"key of a signature", `
@any return VerifyEd25519(txn.TxID, sig, a)
@any return VerifyEd25519(txn.TxID, sig, AddressBytes(who))
@any return VerifyEd25519(txn.TxID, sig, txn.Note)
@any return VerifyEd25519(txn.TxID, sig, txn.Lease)
@any return VerifyEd25519(txn.TxID, sig, AddressBytes(txn.Receiver))
@any return VerifyEd25519(txn.TxID, sig, AddressBytes(txn.RekeyTo))
@any return VerifyEd25519(txn.TxID, sig, Group(0).Note)
@any return VerifyEd25519(txn.TxID, sig, AddressBytes(Group(0).Sender)) && txn.GroupIndex == 1
@any return VerifyEd25519(txn.TxID, sig, txn.ApplicationArgs[0])
@any return VerifyEd25519(txn.TxID, sig, global.GroupID)
@any return VerifyEd25519(txn.TxID, sig, Block(txn.FirstValid - 1, BlkSeed))
@any return VerifyEd25519(txn.TxID, sig, Extract(KEY + a, n, 32))
@any return VerifyEd25519(txn.TxID, sig, Extract(KEY + COMMIT, n, 32))
@any return VerifyEd25519(txn.TxID, sig, Extract(KEY + COMMIT, n * 32, 32))
@any return VerifyEd25519(txn.TxID, sig, Extract(KEY, 0, 16) + a)
@any return VerifyEd25519(txn.TxID, sig, KEY) || VerifyEd25519(txn.TxID, sig, a)
@any k := KEY; if on { k = a }; return VerifyEd25519(txn.TxID, sig, k)
@any Assert(VerifyEd25519(a, b, KEY)); return VerifyEd25519(txn.TxID, sig, a)
@any Assert(a != KEY); return VerifyEd25519(txn.TxID, sig, a)
@any return VerifyEd25519Bare(txn.TxID, sig, txn.Note)
@any return VerifyFalcon(FalconDet1024, txn.TxID, sig, a)
@any return VerifyMLDSA(MLDSA44, txn.TxID, sig, a, "")
@any return VerifyMLDSA(MLDSA44, txn.TxID, sig, ZeroBytes(1280) + KEY, a)
@any return VerifyRSA2048(sha256, txn.TxID, sig, a)
@any return VerifyRSA2048(sha256, txn.TxID, sig, txn.Note)
@any return VerifyECDSA(Secp256k1, txn.TxID, a, b, KEY, c)
@any return VerifyECDSA(Secp256k1, txn.TxID, a, b, c, KEY)
@any return VerifyECDSA(Secp256k1, txn.TxID, a, b, txn.Note, txn.Lease)
@any x, y := DecompressECDSA(Secp256k1, c); return VerifyECDSA(Secp256k1, txn.TxID, a, b, x, y)
@any x, _ := RecoverECDSA(Secp256k1, txn.TxID, n, a, b); return x == c
@any x, _ := RecoverECDSA(Secp256k1, txn.TxID, n, a, b); return x == txn.Lease
Assert(VerifyEd25519(a, sig, b)); return txn.Fee <= Btoi(a)
Assert(VerifyEd25519(a, sig, AddressBytes(Group(0).Sender)) && txn.GroupIndex == 1); return txn.Fee <= Btoi(a)
@any Assert(Hash(sha256, a + b) == COMMIT); return VerifyEd25519(txn.TxID, sig, a)
@any Assert(Hash(sha256, a + b) == COMMIT); return VerifyEd25519(txn.TxID, sig, (a + b)[:32])
@any Assert(Hash(sha256, a) == COMMIT); return VerifyEd25519(txn.TxID, sig, a[n:n+32])
@any Assert(Hash(sha256, a) == COMMIT); return VerifyEd25519(txn.TxID, sig, a[:16] + b)
@any Assert(Hash(sha256, a) == b); return VerifyEd25519(txn.TxID, sig, a)
@any Assert(Extract(a, 0, 31) == KEY[:31]); return VerifyEd25519(txn.TxID, sig, a)
@any x, y := RecoverECDSA(Secp256k1, txn.TxID, n, a, b); return x + y == c
@any x, _ := RecoverECDSA(Secp256k1, txn.TxID, n, a, b); return x[:1] == "a"
@any x, _ := RecoverECDSA(Secp256k1, txn.TxID, n, a, b); return Hash(keccak256, x)[:8] == "12345678"
`, `
@any return VerifyEd25519(txn.TxID, sig, KEY)
@any return VerifyEd25519(txn.TxID, sig, AddressBytes(txn.Sender))
@any return VerifyEd25519Bare(txn.TxID, sig, KEY)
@any Assert(Hash(sha256, a) == COMMIT); return VerifyEd25519(txn.TxID, sig, a)
@any switch a { case KEY, COMMIT: return VerifyEd25519(txn.TxID, sig, a) }; return false
@any switch n { case 0, 1: return VerifyEd25519(txn.TxID, sig, Extract(KEY + COMMIT, n * 32, 32)) }; return false
@any k := KEY; if on { k = COMMIT }; return VerifyEd25519(txn.TxID, sig, k)
@any return VerifyEd25519(txn.TxID, sig, KEY) || VerifyEd25519(txn.TxID, sig, COMMIT)
@any v := 0; if VerifyEd25519(txn.TxID, a, KEY) { v++ }; if VerifyEd25519(txn.TxID, b, COMMIT) { v++ }; return v >= 2
@any v := 0; if VerifyEd25519(txn.TxID, a, KEY) { v++ }; if VerifyEd25519(txn.TxID, b, COMMIT) { v++ }; if VerifyEd25519(txn.TxID, c, AddressBytes(txn.Sender)) { v++ }; return v >= 2
@any return VerifyFalcon(FalconDet1024, txn.TxID, sig, ZeroBytes(1761) + KEY)
@any return VerifyMLDSA(MLDSA44, txn.TxID, sig, ZeroBytes(1280) + KEY, "pay")
@any return VerifyRSA2048(sha256, txn.TxID, sig, RSA)
@any return VerifyRSA4096(sha512, txn.TxID, sig, "\xff" + ZeroBytes(479) + KEY)
@any return VerifyECDSA(Secp256k1, txn.TxID, a, b, KEY, COMMIT)
@any x, y := DecompressECDSA(Secp256k1, "\x02" + KEY); return VerifyECDSA(Secp256k1, txn.TxID, a, b, x, y)
@any x, y := RecoverECDSA(Secp256k1, txn.TxID, n, a, b); return x == KEY && y == COMMIT
@any Assert(Hash(sha256, c) == COMMIT); return VerifyEd25519(txn.TxID, a, c[:32]) && VerifyEd25519(txn.TxID, b, c[32:64])
@any Assert(Hash(keccak256, c)[12:] == KEY[12:]); x, y := RecoverECDSA(Secp256k1, txn.TxID, n, a, b); return x == c[:32] && y == c[32:]
@any x, _ := RecoverECDSA(Secp256k1, txn.TxID, n, a, b); return Hash(keccak256, x) == COMMIT
`},
		{"what a key signs besides the ID", `
return VerifyEd25519("pay" + a + Itob(txn.Fee), sig, KEY)
Assert(VerifyEd25519(txn.Note, sig, KEY)); return txn.Fee <= Btoi(txn.Note)
@any x, y := RecoverECDSA(Secp256k1, txn.TxID, n, a, b); return Extract(Hash(keccak256, x + y), 12, 20) == "12345678901234567890"
Assert(VerifyEd25519(a, sig, AddressBytes(txn.Sender))); return txn.Fee <= Btoi(a)
Assert(VerifyFalcon(FalconDet1024, Hash(sha256, a), sig, ZeroBytes(1761) + KEY)); return txn.Fee <= Btoi(a)
Assert(VerifyECDSA(Secp256k1, Hash(sha256, a), b, c, KEY, COMMIT)); return txn.Fee <= ExtractUint64(a, 0)
return VerifyECDSA(Secp256k1, Hash(sha256, Itob(txn.Fee)), b, c, KEY, COMMIT)
x, _ := RecoverECDSA(Secp256k1, Hash(sha256, a), n, b, c); Assert(x == KEY); return txn.Fee <= ExtractUint64(a, 0)
@any x, _ := RecoverECDSA(Secp256k1, Hash(keccak256, "\x19Ethereum Signed Message:\n32" + txn.TxID), n, b, c); return x == KEY
Assert(VerifyEd25519Bare(Hash(sha256, a), sig, KEY)); return txn.Fee <= Btoi(a)
Assert(VerifyEd25519(a, sig, KEY)); return txn.Fee <= Btoi(a)
return VerifyEd25519(Itob(txn.Fee), sig, KEY)
Assert(VerifyRSA2048(sha256, a, sig, RSA)); return txn.Fee <= Btoi(a)
return VerifyRSA2048(sha256, Itob(txn.Fee) + a, sig, RSA)
@any return VerifyEd25519(Extract(txn.TxID, 0, 16), sig, KEY)
@any return VerifyEd25519("app" + txn.TxID + a, sig, KEY)
@any return VerifyEd25519(Hash(sha256, "app" + txn.TxID), sig, KEY)
@any return VerifyEd25519(Extract(Hash(sha256, txn.TxID), 0, 20), sig, KEY)
@any Assert(VerifyEd25519(AddressBytes(who) + b, sig, KEY) && txn.Fee == 0 && txn.AssetCloseTo == Zero() && txn.RekeyTo == Zero()); if on { return txn.CloseRemainderTo == who }; return txn.CloseRemainderTo == Zero()
Assert(VerifyEd25519("fee" + Itob(n) + b, sig, KEY)); return txn.Fee <= n
if on { return VerifyEd25519("note" + b, sig, KEY) && txn.Fee == 0 }; return VerifyEd25519("fee" + Itob(txn.Fee) + b, sig, KEY)
if on { return VerifyEd25519(txn.TxID, sig, KEY) }; return VerifyEd25519(Hash(sha256, Itob(txn.Fee) + b), sig, KEY)
Assert(VerifyEd25519(a, sig, KEY)); return a[:5] == "limit" && txn.Note == a[13:] && txn.Fee <= Btoi(a[5:13])
Assert(VerifyEd25519(Encode(prices), sig, KEY)); return txn.Fee <= prices.B && txn.Note == prices.A
if on { return VerifyEd25519(txn.Note, sig, (KEY + COMMIT)[0:32]) && txn.Fee == 0 }; Assert(VerifyEd25519(q[:] + b, sig, KEY)); return txn.Fee <= Btoi(q[:])
if on { x, _ := RecoverECDSA(Secp256k1, Hash(sha256, txn.Note), n, a, c); return x == KEY && txn.Fee == 0 }; Assert(VerifyECDSA(Secp256k1, Hash(sha256, q[:] + b), a, c, KEY, COMMIT)); return txn.Fee <= Btoi(q[:])
Assert(VerifyEd25519(a, sig, KEY)); if on { return txn.Fee <= ExtractUint64("\x00\x00\x00\x00" + a, 0) }; return txn.Fee <= ExtractUint64(a, 0)
x := Itob(n) + b; Assert(VerifyEd25519(x, sig, KEY)); if on { return txn.Fee <= n }; return txn.Fee <= ExtractUint64(x, 4)
Assert(VerifyEd25519(a, sig, KEY)); if on { return txn.Fee <= Btoi(Base64Decode(StdEncoding, a)) }; return txn.Fee <= Btoi(a)
@any Assert(VerifyEd25519(a, sig, KEY) && txn.Fee == 0 && txn.RekeyTo == Zero() && txn.AssetCloseTo == Zero()); if on { return txn.CloseRemainderTo == AsAddress(a) }; return txn.CloseRemainderTo == Zero() && txn.Note == a
Assert(VerifyECDSA(Secp256k1, Hash(sha256, a), b, c, KEY, COMMIT)); return txn.Fee <= Btoi(a[0:8])
@any return VerifyEd25519(Group(0).TxID, sig, KEY)
@any Assert(a == txn.TxID); return VerifyEd25519(a, sig, KEY)
@any return VerifyRSA2048(sha256, "x" + txn.TxID, sig, RSA)
@any return VerifyRSA2048(sha256, Hash(sha256, txn.TxID), sig, RSA)
`, `
if on { return VerifyEd25519(txn.TxID, sig, KEY) }; return VerifyEd25519(b, sig, KEY) && txn.Fee == 0
return VerifyEd25519(a, sig, KEY) && txn.Fee < 9
`},
		{"data that is no digest", `
Assert(VerifyECDSA(Secp256k1, a, b, c, KEY, COMMIT)); return txn.Fee <= ExtractUint64(a, 0)
Assert(VerifyECDSA(Secp256r1, a, b, c, KEY, COMMIT)); return txn.Fee <= ExtractUint64(a, 0)
Assert(VerifyECDSA(Secp256k1, Itob(n) + ZeroBytes(24), b, c, KEY, COMMIT)); return txn.Fee <= n
return VerifyECDSA(Secp256k1, Itob(txn.Fee) + ZeroBytes(24), b, c, KEY, COMMIT)
return VerifyECDSA(Secp256k1, Itob(txn.Fee) + Extract(a, 0, 24), b, c, KEY, COMMIT)
return VerifyECDSA(Secp256k1, Extract(txn.TxID, 0, 8) + Extract(a, 0, 24), b, c, KEY, COMMIT)
x, y := RecoverECDSA(Secp256k1, a, n, b, c); Assert(x == KEY && y == COMMIT); return txn.Fee <= ExtractUint64(a, 0)
x, _ := RecoverECDSA(Secp256k1, a, n, b, c); Assert(x == KEY); return txn.Fee <= ExtractUint64(a, 0)
x, y := RecoverECDSA(Secp256k1, a, n, b, c); Assert(Extract(Hash(keccak256, x + y), 12, 20) == "12345678901234567890"); return txn.Fee <= ExtractUint64(a, 0)
x, _ := RecoverECDSA(Secp256k1, Itob(txn.Fee) + ZeroBytes(24), n, b, c); return x == KEY
@any Assert(VerifyECDSA(Secp256k1, a, b, c, KEY, COMMIT)); return a == txn.TxID
Assert(VerifyEd25519Bare(a, sig, AddressBytes(txn.Sender))); return txn.Fee <= ExtractUint64(a, 0)
Assert(VerifyEd25519Bare(a, sig, KEY)); return txn.Fee <= Btoi(a)
return VerifyEd25519Bare(Itob(txn.Fee), sig, KEY)
Assert(VerifyFalcon(FalconDet1024, a, sig, ZeroBytes(1761) + KEY)); return txn.Fee <= Btoi(a)
return VerifyFalcon(FalconDet1024, Extract(a, 0, 24) + Itob(txn.Fee), sig, ZeroBytes(1761) + KEY)
`, `
@any return VerifyFalcon(FalconDet1024, txn.TxID, sig, ZeroBytes(1761) + KEY)
`},
		{"power without a signature", `
Assert(a == ModExp(sig, "\x01", RSA)); return txn.Fee <= Btoi(a)
Assert(a == ModExp(sig, "\x03", RSA)); return txn.Fee <= Btoi(a)
Assert(a == ModExp(sig, "\x01\x00\x01", RSA)); return txn.Fee <= Btoi(a)
return Itob(txn.Fee) == ModExp(sig, "\x03", RSA)
return BigEq(BigBytes(Itob(txn.Fee)), BigBytes(ModExp(sig, "\x03", RSA)))
return Hash(sha256, Itob(txn.Fee)) == ModExp(sig, "\x03", RSA)
return Hash(sha256, Itob(txn.Fee)) == ModExp(sig, "\x01\x00\x01", KEY)
return txn.Fee <= ExtractUint64(ModExp(a, "\x03", KEY), 0)
@any return txn.TxID == ModExp(sig, "\x01", RSA)
@any return txn.TxID == ModExp(sig, "\x03", RSA)
@any return txn.TxID == ModExp(sig, "\x03", txn.Note)
@any return txn.TxID == ModExp(sig, a, RSA)
@any return FromHex("01ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff003031300d060960864801650304020105000420") + Hash(sha256, txn.TxID) == ModExp(sig, "\x03", "\xff" + ZeroBytes(127))
@any return "\x01" + a + Hash(sha256, txn.TxID) == ModExp(sig, "\x01\x00\x01", RSA)
@any return FromHex("01ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff") + a + FromHex("003031300d060960864801650304020105000420") + Hash(sha256, txn.TxID) == ModExp(sig, "\x01\x00\x01", RSA)
@any return FromHex("ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff003031300d060960864801650304020105000420") + Hash(sha256, txn.TxID) == ModExp(sig, "\x01\x00\x01", RSA)
@any return FromHex("01ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff") + Hash(sha256, txn.TxID) == ModExp(sig, "\x01\x00\x01", RSA)
@any return FromHex("010000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000003031300d060960864801650304020105000420") + Hash(sha256, txn.TxID) == ModExp(sig, "\x01\x00\x01", RSA)
@any return FromHex("00ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff003031300d060960864801650304020105000420") + Hash(sha256, txn.TxID) == ModExp(sig, "\x01\x00\x01", RSA)
@any return FromHex("01ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff003031300d060960864801650304020105000420") + Hash(sha256, "x" + txn.TxID) == ModExp(sig, "\x01\x00\x01", RSA)
@any return VerifyRSA512(sha256, txn.TxID, sig, "\xff" + ZeroBytes(31) + KEY)
`, `
@any return VerifyRSA1024(sha256, txn.TxID, sig, "\xff" + ZeroBytes(95) + KEY)
@any return FromHex("01ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff003031300d060960864801650304020105000420") + Hash(sha256, txn.TxID) == ModExp(sig, "\x01\x00\x01", RSA)
@any Assert(Hash(sha256, a) == COMMIT); return VerifyRSA2048(sha512, txn.TxID, sig, a)
`},
		{"piece of the ID or of a digest", `
@any return VerifyEd25519(Extract(txn.TxID, 0, 1), sig, KEY)
@any return VerifyEd25519(Extract(txn.TxID, 0, 15), sig, KEY)
@any return VerifyEd25519(Extract(txn.TxID, n, 16), sig, KEY)
@any return VerifyEd25519(Itob(ExtractUint64(txn.TxID, 0)), sig, KEY)
@any return VerifyEd25519(Hash(sha256, txn.TxID)[:1], sig, KEY)
@any return VerifyEd25519(Hash(sha256, Extract(txn.TxID, 0, 1)), sig, KEY)
@any return Extract(txn.TxID, 0, 1) == "a"
@any return ByteAt(txn.TxID, 0) == 5
@any return txn.TxID != KEY
@any return txn.TxID == a
return VerifyEd25519(Extract(Itob(txn.Fee), 7, 1), sig, KEY)
return VerifyEd25519(Itob(txn.Fee % 2), sig, KEY)
return VerifyEd25519(Itob(txn.Fee / 1000000), sig, KEY)
return VerifyEd25519(Itob(len(Itob(txn.Fee))), sig, KEY)
return Extract(Hash(sha256, a + Itob(txn.Fee)), 0, 2) == "ab"
return Extract(Hash(sha256, a + Itob(txn.Fee)), 0, 15) == "0123456789abcde"
return Extract(Hash(sha256, a + Itob(txn.Fee)), n, 16) == TAG
return ExtractUint64(Hash(sha256, a + Itob(txn.Fee)), 0) == 5
return Extract(Hash(sumhash512, a + Itob(txn.Fee)), 0, 16) == TAG
return Hash(sumhash512, a + Itob(txn.Fee)) == KEY + COMMIT
return MiMC(BN254Mp110, a + Itob(txn.Fee)) == COMMIT
return Extract(Hash(sha256, a), 0, 16) == TAG && txn.Fee <= Btoi(b)
Assert(Extract(Hash(sha256, a), 0, 15) == TAG[:15]); return txn.Fee <= Btoi(a)
Assert(Extract(Hash(sha256, a), n, 16) == TAG); return txn.Fee <= Btoi(a)
Assert(Hash(sumhash512, a) == KEY + COMMIT); return txn.Fee <= Btoi(a)
Assert(MiMC(BN254Mp110, a) == COMMIT); return txn.Fee <= Btoi(a)
`, `
Assert(Extract(Hash(sha256, a), 0, 16) == TAG); return txn.Fee <= Btoi(a)
`},
		{"hash of a hash", `
Assert(Hash(sha256, Hash(sha256, a) + Hash(sha256, b)) == COMMIT); return txn.Fee <= Btoi(b)
Assert(Hash(sha256, Hash(sha256, a) + b) == COMMIT); return txn.Fee <= Btoi(a)
return Hash(sha256, Hash(sha256, a + Itob(txn.Fee)) + b) == COMMIT
return VerifyEd25519(Hash(sha256, Hash(sha256, Itob(txn.Fee))), sig, KEY)
Assert(Hash(sha256, a) == COMMIT); Assert(Hash(sha256, b) == a); return txn.Fee <= Btoi(b)
Assert(VerifyEd25519(a, sig, KEY)); Assert(Hash(sha256, b) == a); return txn.Fee <= Btoi(b)
leaf := Hash(sha256, a + Itob(txn.Fee)); if on { leaf = Hash(sha256, leaf + Extract(b, 0, 32)) }; return leaf == COMMIT
leaf := Hash(sha256, Itob(txn.Fee)); for i := range len(b) / 32 { leaf = Hash(sha256, leaf + Extract(b, i * 32, 32)) }; return leaf == COMMIT
return Hash(sha256, a) == Hash(sha256, Itob(txn.Fee))
x := a; for range n { x = Hash(sha256, x) }; Assert(x == COMMIT); return txn.Fee <= Btoi(a[:8])
Assert(Hash(sha256, Hash(sha256, a)) == COMMIT); return txn.Fee <= Btoi(a[:8])
`, `
Assert(Hash(sha256, a) == COMMIT); return txn.Fee <= Btoi(Hash(sha256, a)[:8])
Assert(Hash(sha256, a) == Hash(sha256, KEY)); return txn.Fee <= Btoi(a)
`},
		{"output of VerifyVRF", `
out, _ := VerifyVRF(VrfAlgorand, txn.TxID, a, KEY); return ExtractUint64(out, 0) < 1000
out, _ := VerifyVRF(VrfAlgorand, txn.TxID, a, KEY); return out == COMMIT + COMMIT
out, _ := VerifyVRF(VrfAlgorand, "x", a, KEY); return txn.Fee < ExtractUint64(out, 0)
out, ok := VerifyVRF(VrfAlgorand, txn.TxID, a, KEY); return !ok && ExtractUint64(out, 0) < 1000
out, ok := VerifyVRF(VrfAlgorand, txn.TxID, a, KEY); if on { Assert(ok) }; return ExtractUint64(out, 0) < 1000
_, ok := VerifyVRF(VrfAlgorand, txn.TxID, a, KEY); return ok
_, ok := VerifyVRF(VrfAlgorand, Itob(txn.Fee), a, KEY); return ok
out, ok := VerifyVRF(VrfAlgorand, "x", a, KEY); return ok && txn.Fee < ExtractUint64(out, 0)
out, ok := VerifyVRF(VrfAlgorand, a, b, KEY); return ok && txn.Fee < ExtractUint64(a, 0) && len(out) == 64
`, `
out, ok := VerifyVRF(VrfAlgorand, txn.TxID, a, KEY); return ok && ExtractUint64(out, 0) < 1000 && txn.Fee < 9
`},
		{"proof with points", `
return CurvePairingCheck(BN254g1, a + Itob(txn.Fee), b)
return CurvePairingCheck(BN254g1, a, b + txn.TxID)
@any return CurvePairingCheck(BN254g1, a + CurveScalarMul(BN254g1, ZeroBytes(64), txn.TxID), b)
return !CurvePairingCheck(BN254g1, a + Itob(txn.Fee), b)
return CurveAdd(BN254g1, a, CurveScalarMul(BN254g1, b, Itob(txn.Fee))) == KEY + COMMIT
return CurveScalarMul(BN254g1, KEY + COMMIT, Itob(txn.Fee) + a) == b
`, `
return CurvePairingCheck(BN254g1, a, b) && txn.Fee < 9
`},
		{"piece of a constant", `
return txn.Fee <= ExtractUint64(FEES, n)
return txn.Fee <= ExtractUint64(FEES, n * 4)
return txn.Fee <= ExtractUint64(FEES, n * 8)
return txn.Fee <= ExtractUint64(FEES, n * 8 + 4)
return txn.Fee <= Btoi(Extract(FEES, n, 8))
return n < 9 && txn.Fee <= ExtractUint64(FEES, n)
s := FEES; return txn.Fee <= Btoi(s[n:n + 8])
return txn.Fee <= ByteAt(FEES, n) << 56
return txn.Fee <= ByteAt(FEES, n) * 256 + ByteAt(FEES, m)
limits := [2]uint64{1000, 2000}; return txn.Fee <= limits[n]
limits := [2]uint64{1000, 2000}; return txn.Fee <= limits[n] * limits[m]
limits := [2]uint64{1000, 2000}; return txn.Fee != limits[n]
return txn.Fee <= Btoi(SetBit(ZeroBytes(8), n, 1))
return txn.Fee <= 1 << n
return txn.Fee <= min(n, 1 << 62)
return Hash(sha256, a + Itob(txn.Fee)) == Extract(COMMIT + KEY, n * 32, 32)
`, `
return n == 8 && txn.Fee <= ExtractUint64(FEES, n)
return txn.Fee <= ExtractUint64(FEES, 8)
switch n { case 0, 8: return txn.Fee <= ExtractUint64(FEES, n) }; return false
limits := [2]uint64{1000, 2000}; Assert(n == 0 || n == 1); return txn.Fee <= limits[n]
limits := [2]uint64{1000, 2000}; limit := limits[0]; if on { limit = limits[1] }; return txn.Fee <= limit
`},
		{"value of the group", `
Assert(a == global.GroupID); return txn.Fee <= ExtractUint64(a, 0)
Assert(n == global.GroupSize); return txn.Fee <= n * 1000000
Assert(n == global.OpcodeBudget); return txn.Fee <= n
size := global.GroupSize; Assert(a == Itob(size * 1000000)); return txn.Fee <= Btoi(a)
return txn.Fee <= global.GroupSize * 1000000
return txn.Fee <= ExtractUint64(global.GroupID, 0)
Assert(n == txn.Amount); return txn.Fee <= n
Assert(n == Group(0).Fee && txn.GroupIndex == 1); return txn.Fee <= n
`, `
Assert(n == global.MinTxnFee); return txn.Fee <= n
Assert(a == global.GenesisHash); return txn.Fee <= ExtractUint64(a, 0)
Assert(n == global.GroupSize && global.GroupSize == 2); return txn.Fee <= n * 1000
Assert(n == five()); return txn.Fee <= n
Assert(n == same(5)); return txn.Fee <= n
`},
		{"check with the wrong answer", `
return !VerifyEd25519(txn.TxID, sig, KEY)
return VerifyEd25519(txn.TxID, sig, KEY) == false
if VerifyEd25519(txn.TxID, sig, KEY) { Reject() }; return true
switch VerifyEd25519(txn.TxID, sig, KEY) { case true: return false }; return true
switch Hash(sha256, a + Itob(txn.Fee)) { case COMMIT: return false }; return true
switch Hash(sha256, a + Itob(txn.Fee)) { case COMMIT: return true; case KEY: return true }; return n == 5
return VerifyEd25519(txn.TxID, sig, KEY) == on
return !VerifyRSA2048(sha256, txn.TxID, sig, RSA)
return Hash(sha256, a + Itob(txn.Fee)) != COMMIT
x, y := RecoverECDSA(Secp256k1, txn.TxID, n, a, b); return x != KEY && y != KEY
x, _ := RecoverECDSA(Secp256k1, txn.TxID, n, a, b); if x == KEY { return false }; return true
Assert(txn.Fee ^ n == 0); return txn.Fee ^ n < 5
return VerifyEd25519(txn.TxID, sig, KEY) || on
_ = VerifyEd25519(txn.TxID, sig, KEY); return on
`, `
return VerifyEd25519(txn.TxID, sig, KEY) == true
if !VerifyEd25519(txn.TxID, sig, KEY) { Reject() }; return true
switch VerifyEd25519(txn.TxID, sig, KEY) { case true: return true }; return false
return VerifyEd25519(txn.TxID, sig, KEY) || txn.Fee < 9
ok := VerifyEd25519(txn.TxID, sig, KEY); Assert(ok); return on
`},
		{"count of votes", `
return Btoi(Encode(VerifyEd25519(txn.TxID, sig, KEY))) + 5 >= 3
return Btoi(Encode(VerifyEd25519(txn.TxID, sig, KEY))) < 100
return Btoi(Encode(VerifyEd25519(txn.TxID, sig, KEY))) >= 100
v := 0; if VerifyEd25519(txn.TxID, a, KEY) { v++ }; if VerifyEd25519(txn.TxID, b, COMMIT) { v++ }; return v >= 0
v := 1; if VerifyEd25519(txn.TxID, a, KEY) { v++ }; if VerifyEd25519(txn.TxID, b, COMMIT) { v++ }; return v >= 1
v := 0; if VerifyEd25519(txn.TxID, a, KEY) { v++ }; if VerifyEd25519(txn.TxID, b, c) { v++ }; return v >= 1
v := n; if VerifyEd25519(txn.TxID, a, KEY) { v++ }; return v >= 1
`, `
v := 0; if VerifyEd25519(txn.TxID, a, KEY) { v++ }; if VerifyEd25519(txn.TxID, b, COMMIT) { v++ }; return v >= 1
v := 0; if VerifyEd25519(txn.TxID, a, KEY) { v++ }; if VerifyEd25519(txn.TxID, b, c) { v++ }; return v >= 2
`},
		{"order of the tests", `
Assert(VerifyEd25519(txn.TxID, sig, a)); return b == KEY
Assert(VerifyEd25519(txn.TxID, sig, a)); if a == KEY { return true }; return true
if VerifyEd25519(txn.TxID, sig, a) { return a == KEY }; return true
if txn.Fee <= n { return n == 5 }; return true
if txn.Fee <= n { return n == 5 }; return n == 5
Assert(txn.Fee <= n); return n == 5 || n == m
return txn.Fee == 5 || txn.Fee == n
if txn.Fee == 5 { return true }; return on
switch txn.Fee { case 5: return true; case 6: return on }; return on
`, `
Assert(VerifyEd25519(txn.TxID, sig, a)); return a == KEY
Assert(VerifyEd25519(txn.TxID, sig, a)); switch a { case KEY, COMMIT: return true }; return false
Assert(VerifyRSA2048(sha256, txn.TxID, sig, a)); return Hash(sha256, a) == COMMIT
Assert(txn.Fee == n); return n == 5
Assert(n == m && m == 5); return txn.Fee <= n
return n == 5 && txn.Fee <= n
if n == 5 || n == 6 { return txn.Fee <= n }; return false
`},
		{"limit of a loop", `
limit := 0; for i := range n { limit = i * 1000000 }; return txn.Fee <= limit
limit := 1; for range n { limit = limit + limit }; return txn.Fee <= limit
limit := 5; for i := range 200 { if i == n { limit = limit * 1000 } }; return txn.Fee <= limit
f := txn.Fee; for i := range n { f = i }; return f < 9
f := txn.Fee; for range n { f = f / 2 }; return f < 9
`, `
limit := 5; for i := range 200 { limit = limit + i }; return txn.Fee <= limit
f := txn.Fee; for i := range 100 { f = f + i }; return f < 9
limit := 0; for i := range 4 { limit += four[i] }; Assert(Hash(sha256, Encode(four)) == COMMIT); return txn.Fee <= limit
`},
		{"a length of one way", `
Assert(VerifyEd25519(a + txn.Note, sig, KEY)); if len(a) == 8 { return txn.Fee <= Btoi(a) }; return txn.Fee == 0
Assert(VerifyEd25519(a + txn.Note, sig, KEY)); if len(a) > 0 { return txn.CloseRemainderTo == AsAddress(a) && txn.Fee == 0 }; return txn.Fee <= Btoi(a)
@any Assert(VerifyEd25519(a + b, sig, KEY) && txn.Fee == 0 && txn.AssetCloseTo == Zero() && txn.RekeyTo == Zero()); if len(a) == 32 { return txn.CloseRemainderTo == AsAddress(a) }; return txn.CloseRemainderTo == Zero()
@any Assert(VerifyEd25519(a + b, sig, KEY) && txn.Fee == 0 && txn.AssetCloseTo == Zero() && txn.CloseRemainderTo == Zero()); if len(a) == 32 { return txn.RekeyTo == AsAddress(a) }; return txn.RekeyTo == Zero()
Assert(len(a) == 4 || len(a) == 8); Assert(Hash(sha256, a + b) == COMMIT); return txn.Fee <= Btoi(a)
switch len(a) { case 4, 8: Assert(Hash(sha256, a + b) == COMMIT); return txn.Fee <= Btoi(a) }; return false
Assert(a == "fee" || a == "fees"); Assert(VerifyEd25519(a + Itob(n) + b, sig, KEY)); return txn.Fee <= n
Assert(a == "fee"); Assert(VerifyEd25519(a + Itob(n) + b, sig, KEY)); return txn.Fee <= n
x := bytes("fee"); if on { x = "fees" }; Assert(VerifyEd25519(x + Itob(n) + b, sig, KEY)); return txn.Fee <= n
i := 4; if on { i = 8 }; Assert(VerifyEd25519(a[:i] + b, sig, KEY)); return txn.Fee <= Btoi(a[:i])
Assert(m == 4 || m == 8); Assert(VerifyEd25519(a[:m] + b, sig, KEY)); return txn.Fee <= Btoi(a[:m])
Assert(VerifyEd25519(AddressBytes(AsAddress(a)) + Itob(n) + b, sig, KEY)); return txn.Fee <= n
`, `
Assert(Hash(sha256, a) == COMMIT); if len(a) == 8 { return txn.Fee <= Btoi(a) }; return txn.Fee == 0
`},
		{"two texts of one key", `
if on { Assert(VerifyEd25519(p[:] + b, sig, KEY)); return txn.Fee <= Btoi(p[:]) }; Assert(VerifyEd25519(q[:] + b, sig, KEY)); return txn.Fee <= Btoi(q[:])
if on { return VerifyEd25519(b, sig, KEY) && txn.Fee == 0 }; Assert(VerifyEd25519(q[:] + b, sig, KEY)); return txn.Fee <= Btoi(q[:])
if on { return VerifyEd25519(txn.Note, sig, KEY) && txn.Fee == 0 }; return VerifyEd25519(Itob(txn.Fee) + b, sig, KEY)
if on { return VerifyEd25519(Itob(txn.Amount), sig, KEY) && txn.Fee == 0 }; return VerifyEd25519(Itob(txn.Fee), sig, KEY)
if on { return VerifyEd25519("fee" + b, sig, KEY) && txn.Fee == 0 }; return VerifyEd25519("fees" + Itob(txn.Fee) + b, sig, KEY)
if on { return VerifyEd25519("hello", sig, KEY) && txn.Fee == 0 }; Assert(VerifyEd25519(p[:] + b, sig, KEY)); return txn.Fee <= Btoi(p[:])
if on { return VerifyEd25519(txn.TxID, sig, KEY) }; Assert(VerifyEd25519(p[:] + b, sig, KEY)); return txn.Fee <= Btoi(p[:])
Assert(VerifyEd25519("key" + AddressBytes(who), c, KEY)); return VerifyEd25519("fee" + Itob(txn.Fee), sig, AddressBytes(who))
if on { return VerifyEd25519(Hash(sha256, b), sig, KEY) && txn.Fee == 0 }; Assert(VerifyEd25519(Hash(sha256, p[:] + b), sig, KEY)); return txn.Fee <= Btoi(p[:])
Assert(c == KEY); if on { return VerifyEd25519(b, sig, c) && txn.Fee == 0 }; Assert(VerifyEd25519(p[:] + b, sig, KEY)); return txn.Fee <= Btoi(p[:])
x := b; for range n { x = x + "y" }; if on { return VerifyEd25519(x, sig, KEY) && txn.Fee == 0 }; Assert(VerifyEd25519(p[:] + b, sig, KEY)); return txn.Fee <= Btoi(p[:])
ScratchPut(3, b); if on { return VerifyEd25519(ScratchGet[bytes](3), sig, KEY) && txn.Fee == 0 }; Assert(VerifyEd25519(p[:] + b, sig, KEY)); return txn.Fee <= Btoi(p[:])
v := 0; if VerifyEd25519(b, c, KEY) { v++ }; if VerifyEd25519(p[:] + b, sig, KEY) { return txn.Fee <= Btoi(p[:]) }; return v == 1 && txn.Fee == 0
if on { return Hash(sha256, b) == COMMIT && txn.Fee == 0 }; Assert(Hash(sha256, p[:] + b) == COMMIT); return txn.Fee <= Btoi(p[:])
if on { return Hash(sha256, b) == c && c == COMMIT && txn.Fee == 0 }; Assert(Hash(sha256, p[:] + b) == COMMIT); return txn.Fee <= Btoi(p[:])
if on { return p[:] + b == FEES && txn.Fee <= Btoi(p[:]) }; return q[:] + b == FEES && txn.Fee <= Btoi(q[:])
if on { return VerifyRSA2048(sha256, b, sig, RSA) && txn.Fee == 0 }; Assert(VerifyRSA2048(sha256, p[:] + b, sig, RSA)); return txn.Fee <= Btoi(p[:])
if on { return VerifyECDSA(Secp256k1, Hash(sha256, b), a, c, KEY, COMMIT) && txn.Fee == 0 }; Assert(VerifyECDSA(Secp256k1, Hash(sha256, p[:] + b), a, c, KEY, COMMIT)); return txn.Fee <= Btoi(p[:])
Assert(VerifyFalcon(FalconDet1024, Hash(sha512_256, p[:] + b), sig, ZeroBytes(1761) + KEY)); return txn.Fee <= Btoi(p[:])
Assert(VerifyFalcon(FalconDet1024, Hash(sha512_256, "T" + p[:] + b), sig, ZeroBytes(1761) + KEY)); return txn.Fee <= Btoi(p[:])
Assert(VerifyEd25519Bare(Hash(sha512_256, a), sig, KEY)); return txn.Fee <= ExtractUint64(a, 0)
`, `
if on { return VerifyEd25519(txn.TxID, sig, KEY) }; return VerifyEd25519(txn.TxID, sig, COMMIT)
Assert(Hash(sha256, a) == COMMIT && Hash(sha256, b) == KEY); return VerifyEd25519(txn.TxID, sig, b)
`},
		{"slices of one text", `
Assert(VerifyEd25519(a, sig, KEY)); if on { return txn.Fee <= Btoi(a[:4]) }; return txn.Fee <= Btoi(a[:8])
Assert(VerifyEd25519(a, sig, KEY)); if on { return txn.Fee <= Btoi(a[:4]) }; return txn.Fee <= Btoi(a)
Assert(VerifyEd25519(a, sig, KEY)); if on { return txn.Fee <= Btoi(a[:4]) }; return txn.Note == a && txn.Fee == 0
Assert(VerifyEd25519(a, sig, KEY)); if on { return txn.Fee <= Btoi(a[4:12]) }; return txn.Fee <= Btoi(a[8:16])
Assert(VerifyEd25519(a, sig, KEY)); if on { return txn.Fee <= ExtractUint32(a, 0) }; return txn.Fee <= ExtractUint64(a, 0)
Assert(VerifyEd25519(a, sig, KEY)); Assert(n == 4 || n == 8); return txn.Fee <= Btoi(a[:n])
Assert(VerifyEd25519(r[:], sig, KEY)); Assert(n == 4 || n == 8); return txn.Fee <= Btoi(r[:n])
Assert(VerifyEd25519(a, sig, KEY)); switch n { case 0, 1, 2: return txn.Fee <= Btoi(a[n:n+8]) }; return false
Assert(VerifyEd25519(a, sig, KEY)); if on { return txn.Fee <= Btoi(a[len(a)-8:]) }; return txn.Fee <= Btoi(a[:8])
Assert(VerifyEd25519(a, sig, KEY)); if on { return txn.Fee <= Btoi(a[0:16][0:4]) }; return txn.Fee <= Btoi(a[0:16][0:8])
Assert(VerifyEd25519(a, sig, KEY)); if on { return txn.Fee <= Btoi(a[0:16][0:4]) }; return txn.Fee <= Btoi(a[:8])
Assert(VerifyEd25519(r[:] + b, sig, KEY)); if on { return txn.Fee <= Btoi(r[:4]) }; return txn.Fee <= Btoi(r[:8])
Assert(VerifyEd25519(txn.Note, sig, KEY)); if on { return txn.Fee <= Btoi(txn.Note[:4]) }; return txn.Fee <= Btoi(txn.Note[:8])
Assert(VerifyEd25519(a, sig, KEY)); if on { t := Decode[Prices](a); return txn.Fee <= t.B }; return txn.Fee <= Btoi(a[:8])
Assert(Hash(sha256, a) == COMMIT); return txn.Fee <= Btoi(a[n:n+8])
`, `
Assert(Hash(sha256, a) == COMMIT); if on { return txn.Fee <= Btoi(a[:4]) }; return txn.Fee <= Btoi(a[:8])
Assert(Hash(sha256, a) == COMMIT); switch n { case 0, 8: return txn.Fee <= Btoi(a[n:n+8]) }; return false
`},
		{"ways that meet", `
MANY; x := n; if m == 1 { x = 5 }; Assert(x == 5); return sum < 100 && txn.Fee <= n
MANY; limit := 5; if n == 3 { limit = m }; return sum < 100 && txn.Fee <= limit
MANY; if n == 3 { Assert(m == 5) }; return sum < 100 && txn.Fee <= m
MANY; if n == 3 { Assert(VerifyEd25519(txn.TxID, sig, KEY)) }; return sum < 100
if on { Assert(VerifyEd25519(txn.TxID, sig, KEY)) }; MANY; return sum < 100
if !on { Assert(VerifyEd25519(txn.TxID, sig, KEY)) }; MANY; return sum < 100
MANY; Assert(VerifyEd25519(a, sig, KEY)); if m == 3 { a = b }; return sum < 100 && txn.Fee <= Btoi(a)
if on { ScratchPut(1, 5) }; for i := range n { Assert(ScratchGet[uint64](1) == 5); ScratchPut(1, i * 1000000) }; return txn.Fee <= ScratchGet[uint64](1)
i := 0; x := bytes(""); for range n { if i == 3 { Assert(x == "5") }; x = Extract(a, i, 8); i = i + 1 }; return txn.Fee <= Btoi(x)
k := KEY; for i := range 100 { if i == m { k = b } }; return VerifyEd25519(txn.TxID, sig, k)
x := a; for i := range 100 { if i == m { x = b } }; Assert(VerifyEd25519(x, sig, KEY)); return txn.Fee <= Btoi(a)
ok := true; for i := range 100 { if i == m { ok = VerifyEd25519(txn.TxID, sig, KEY) } }; return ok
for i := range n { if txn.Fee == i { return true } }; return false
`, `
MANY; Assert(m == 5); return sum < 100 && txn.Fee <= m
ok := false; for i := range 100 { if i == m { ok = VerifyEd25519(txn.TxID, sig, KEY) } }; return ok
for i := range 5 { if txn.Fee == i { return true } }; return false
`},
	} {
		run := func(body string) error {
			many := "sum := 0"
			for i := range 8 { // more states than the compiler keeps apart
				many += fmt.Sprintf("; if n > %d { sum += %d }", i, 1<<i)
			}
			body = strings.Replace(body, "MANY", many, 1)
			head, rest, any := head, strings.TrimSpace(body), false
			if rest, any = strings.CutPrefix(rest, "@any "); any {
				head = strings.Replace(head, "appl allow=rekey", "any", 1)
			}
			_, err := Build("p.go", []byte(head+rest+"\n}\n"))
			return err
		}
		for body := range strings.Lines(strings.TrimSpace(group.refused)) {
			if err := run(body); err == nil || !strings.Contains(err.Error(), "E_FLOW: this can accept without a check of txn.") {
				t.Errorf("%s: got %v\n%s", group.name, err, body)
			}
		}
		for body := range strings.Lines(strings.TrimSpace(group.builds)) {
			if err := run(body); err != nil {
				t.Errorf("%s: %v\n%s", group.name, err, body)
			}
		}
	}
}

// thief is a random signature program that takes its limit from joined values. It
// knows what the author has hashed and what the holder of the key has signed, and
// cuts these texts at other places.
type thief struct {
	*rand.Rand
	checks [][]string // the parts of the data of each check
	sealed []int      // how each of them is checked, see source
	sizes  []string   // the values whose type has a length
	limit  string     // of the fee, or empty
}

// parts are what the data is made of: values of the sender, their lengths and others.
var thiefParts = []string{"a", "a", "b", "b", "c", "n", "n", "fee", "fee", "note", "head a", "len a", "len b", "text"}

func newThief(seed uint64) *thief {
	w := &thief{Rand: rand.New(rand.NewPCG(seed, 9))}
	for range 1 + w.IntN(2) {
		var parts []string
		for range 1 + w.IntN(4)*w.IntN(2) {
			parts = append(parts, thiefParts[w.IntN(len(thiefParts))])
		}
		w.checks, w.sealed = append(w.checks, parts), append(w.sealed, w.IntN(4))
	}
	for _, name := range []string{"a", "b", "c"} {
		if w.IntN(4) == 0 {
			w.sizes = append(w.sizes, name)
		}
	}
	w.limit = []string{"", "", "a", "b", "n", "head a", "len a", "note"}[w.IntN(8)]
	return w
}

func word(n uint64) string { return string(binary.BigEndian.AppendUint64(nil, n)) }

// part is the value of one part. It fails if a value is too short.
func part(name string, v map[string]string) (string, bool) {
	kind, of, two := strings.Cut(name, " ")
	switch {
	case name == "text":
		return "xy", true
	case kind == "len":
		return word(uint64(len(v[of]))), true
	case two:
		return v[of][:min(8, len(v[of]))], len(v[of]) >= 8
	}
	return v[name], true
}

func joinedParts(parts []string, v map[string]string) (data string, ok bool) {
	for _, name := range parts {
		s, ok := part(name, v)
		if !ok {
			return "", false
		}
		data += s
	}
	return data, true
}

// most is the limit of the fee for these values.
func (w *thief) most(v map[string]string) (uint64, bool) {
	s, ok := part(w.limit, v)
	if w.limit == "" || !ok || len(s) > 8 {
		return 0, false
	}
	return binary.BigEndian.Uint64([]byte(strings.Repeat("\x00", 8-len(s)) + s)), true
}

func (w *thief) source(honest map[string]string) string {
	text := map[string]string{"n": "Itob(n)", "fee": "Itob(txn.Fee)", "note": "txn.Note", "head a": "Extract(a, 0, 8)", "len a": "Itob(len(a))", "len b": "Itob(len(b))", "text": `"xy"`}
	of := func(name string) string {
		s := cmp.Or(text[name], name)
		for _, sized := range w.sizes {
			s = strings.Replace(s, "Extract("+sized, "Extract("+sized+"[:]", 1)
			if s == sized {
				s += "[:]"
			}
		}
		return s
	}
	var lines []string
	for i, parts := range w.checks {
		var list []string
		for _, name := range parts {
			list = append(list, of(name))
		}
		data, _ := joinedParts(parts, honest)
		sum := sha512.Sum512_256([]byte(data))
		lines = append(lines, "Assert("+[]string{
			fmt.Sprintf("Hash(sha512_256, %s) == FromHex(\"%x\")", strings.Join(list, " + "), sum),
			fmt.Sprintf("Extract(Hash(sha512_256, %s), 0, 16) == FromHex(\"%x\")", strings.Join(list, " + "), sum[:16]),
			fmt.Sprintf("VerifyEd25519(%s, sig, KEY)", strings.Join(list, " + ")),
			fmt.Sprintf("%s == FromHex(\"%x\")", strings.Join(list, " + "), data),
		}[w.sealed[i]]+")")
	}
	types := "a bytes, b bytes, c bytes"
	for _, name := range w.sizes {
		types = strings.Replace(types, name+" bytes", fmt.Sprintf("%s [%d]byte", name, len(honest[name])), 1)
	}
	w.Shuffle(len(lines), func(i, j int) { lines[i], lines[j] = lines[j], lines[i] })
	if w.limit != "" {
		lines = append(lines, "Assert(txn.Fee <= Btoi("+of(w.limit)+"))")
	}
	return "//tealgo:lsig\npackage p\nconst KEY = FromHex(\"" + strings.Repeat("5c", 32) + "\")\n//tealgo:sign appl allow=rekey\nfunc Approve(" + types + ", sig bytes, n uint64) bool {\n" +
		strings.Join(lines, "\n") + "\nreturn true\n}\n"
}

func (w *thief) honest() map[string]string {
	text := func() string {
		if w.IntN(3) > 0 {
			return word(uint64(w.IntN(1000)))
		}
		return strings.Repeat("z", w.IntN(3)) + word(uint64(w.IntN(1000)))
	}
	return map[string]string{"a": text(), "b": text(), "c": text(), "n": word(uint64(w.IntN(1000))), "fee": word(uint64(w.IntN(1000))), "note": text()}
}

// cut takes a text apart at random places, so that its parts fit in the check.
func (w *thief) cut(parts []string, text string, v map[string]string) {
	open := 0
	for _, name := range parts {
		if len(name) == 1 && name != "n" || name == "note" {
			open++
		}
	}
	rest := len(text)
	for _, name := range parts {
		if len(name) != 1 && name != "note" || name == "n" {
			rest -= map[bool]int{true: 2, false: 8}[name == "text"]
		}
	}
	for _, name := range parts {
		size := 8
		switch {
		case name == "text":
			size = 2
		case len(name) == 1 && name != "n" || name == "note":
			if open--; open == 0 {
				size = max(rest, 0)
			} else {
				size = w.IntN(max(rest, 0) + 1)
			}
			rest -= size
		}
		size = min(size, len(text))
		if !strings.Contains(name, " ") && name != "text" {
			v[name] = text[:size]
		}
		text = text[size:]
	}
}

// Whatever an outsider makes of the texts that the author has hashed and the
// holder has signed: a program that builds takes no fee above their limits.
func TestJoinedAgreements(t *testing.T) {
	builds, limits, stolen, spared := 0, 0, 0, 0
	for seed := range uint64(8000) {
		w := newThief(seed)
		// Two honest payments. The hashes know the first one only.
		honest := []map[string]string{w.honest(), w.honest()}
		signed, known, fees, most := map[string]bool{}, make([][]string, len(w.checks)), []uint64{}, uint64(0)
		good := true
		for i, v := range honest {
			if n, ok := w.most(v); ok {
				most = max(most, n)
			}
			fees = append(fees, binary.BigEndian.Uint64([]byte(v["fee"])))
			for k, parts := range w.checks {
				data, ok := joinedParts(parts, v)
				good = good && ok
				if w.sealed[k] == 2 {
					signed[data] = true
				}
				if w.sealed[k] == 2 || i == 0 {
					known[k] = append(known[k], data)
				}
			}
		}
		for _, name := range w.sizes {
			good = good && len(honest[0][name]) == len(honest[1][name])
		}
		if !good {
			continue
		}
		src := w.source(honest[0])
		_, err := Build("p.go", []byte(src))
		if err != nil && !strings.Contains(err.Error(), "E_FLOW") {
			t.Fatal(err, src)
		}
		a := mustBuild(t, strings.Replace(src, "allow=rekey", "allow=rekey,fee", 1))
		m := listed(t, a.Files["program.teal"])
		m.signed = signed
		theft := ""
		for range 150 {
			v := w.honest()
			for name, s := range honest[w.IntN(2)] {
				if w.IntN(3) > 0 {
					v[name] = s
				}
			}
			for k := range w.Perm(len(w.checks)) {
				w.cut(w.checks[k], known[k][w.IntN(len(known[k]))], v)
			}
			if len(v["n"]) != 8 || len(v["fee"]) != 8 {
				continue
			}
			fee := binary.BigEndian.Uint64([]byte(v["fee"]))
			if n, ok := w.most(v); ok && !slices.ContainsFunc(w.checks, func(parts []string) bool { return slices.Contains(parts, "fee") }) {
				fee = n
			}
			if fee <= most || slices.Contains(fees, fee) {
				continue
			}
			m.fields = map[string]any{"TypeEnum": uint64(6), "Fee": fee, "Note": v["note"]}
			if _, ok := m.call(v["a"], v["b"], v["c"], strings.Repeat("s", 64), v["n"]); ok {
				theft = fmt.Sprintf("a fee of %d for %q", fee, v)
			}
		}
		switch {
		case err == nil && theft != "":
			t.Errorf("seed %d: %s\n%s", seed, theft, src)
		case err == nil:
			builds++
			if w.limit != "" {
				limits++
			}
		case theft != "":
			stolen++
		default:
			spared++
		}
	}
	t.Log(builds, "build,", limits, "of them with a limit of the sender,", stolen, "are refused and lose money,", spared, "are refused and lost none here")
	if builds < 1000 || limits < 800 || stolen < 2000 {
		t.Error("the programs say too little")
	}
}

// way is one of two ways through a program: the parts of the text that it checks,
// and the part that is its limit of the fee.
type way struct {
	parts []string
	kind  int // of the check, see source
	limit string
	size  int // of a, if it has a test of that
}

// The parts of a text, and what each is in the source. A number after a name is
// the place where a slice starts, the next one where it ends.
var wayParts = []string{"n", "n", "p", "q", "a", "a", "b", "note", "tag fee", "tag fees", "tag x", "a 0 4", "a 0 8", "a 4 12", "a 8", "b 0 8"}

func (w *thief) way() way {
	y := way{kind: w.IntN(4)}
	for range 1 + w.IntN(3) {
		y.parts = append(y.parts, wayParts[w.IntN(len(wayParts))])
	}
	if w.IntN(3) == 0 {
		y.parts = append([]string{wayParts[8+w.IntN(3)]}, y.parts...)
	}
	limit := y.parts[w.IntN(len(y.parts))]
	switch {
	case w.IntN(5) == 0 || strings.HasPrefix(limit, "tag"):
		limit = ""
	case limit == "a" && w.IntN(2) == 0 || limit == "b" && w.IntN(2) == 0:
		limit += []string{" 0 4", " 0 8", " 4 12", " 8", " 8 16"}[w.IntN(5)]
	}
	if y.limit = limit; w.IntN(5) == 0 {
		y.size = []int{4, 8, 12}[w.IntN(3)]
	}
	return y
}

// sliceOf returns the name of a part and the places of a slice. The end is -1 for all.
func sliceOf(part string) (name string, from, to int) {
	fields := append(strings.Fields(part), "0", "-1")
	from, _ = strconv.Atoi(fields[1])
	if to = -1; len(fields) > 4 {
		to, _ = strconv.Atoi(fields[2])
	}
	return fields[0], from, to
}

func wayPart(part string, v map[string]string) (string, bool) {
	if tag, ok := strings.CutPrefix(part, "tag "); ok {
		return tag, true
	}
	name, from, to := sliceOf(part)
	if to < 0 {
		to = max(from, len(v[name]))
	}
	if to > len(v[name]) {
		return "", false
	}
	return v[name][from:to], true
}

func (y way) text(v map[string]string) (text string, ok bool) {
	for _, part := range y.parts {
		s, ok := wayPart(part, v)
		if !ok {
			return "", false
		}
		text += s
	}
	return text, y.size == 0 || len(v["a"]) == y.size
}

func (y way) most(v map[string]string) (uint64, bool) {
	s, ok := "\x07", true
	if y.limit != "" {
		s, ok = wayPart(y.limit, v)
	}
	if !ok || len(s) > 8 {
		return 0, false
	}
	return binary.BigEndian.Uint64([]byte(strings.Repeat("\x00", 8-len(s)) + s)), true
}

func (y way) source(sum string) string {
	of := func(part string) string {
		if tag, ok := strings.CutPrefix(part, "tag "); ok {
			return strconv.Quote(tag)
		}
		name, from, to := sliceOf(part)
		switch {
		case name == "n":
			return "Itob(n)"
		case name == "p" || name == "q":
			return name + "[:]"
		case name == "note":
			return "txn.Note"
		case to >= 0:
			return fmt.Sprintf("%s[%d:%d]", name, from, to)
		case from > 0:
			return fmt.Sprintf("%s[%d:]", name, from)
		}
		return name
	}
	var list []string
	for _, part := range y.parts {
		list = append(list, of(part))
	}
	text := strings.Join(list, " + ")
	check := []string{"VerifyEd25519(" + text + ", sig, KEY)", "VerifyEd25519(Hash(sha512_256, " + text + "), sig, KEY)",
		"Hash(sha512_256, " + text + ") == " + sum, "Extract(Hash(sha512_256, " + text + "), 4, 20) == Extract(" + sum + ", 4, 20)"}[y.kind]
	limit := "7"
	if y.limit != "" {
		limit = "Btoi(" + of(y.limit) + ")"
	}
	if y.size > 0 {
		check += fmt.Sprintf(")\nAssert(len(a) == %d", y.size)
	}
	return "Assert(" + check + ")\nreturn txn.Fee <= " + limit + "\n"
}

// fill gives the values of the parts of y the bytes of text, with borders at random.
func (w *thief) fill(y way, text string, v map[string]string) {
	size := func(part string) int {
		if tag, ok := strings.CutPrefix(part, "tag "); ok {
			return len(tag)
		}
		name, from, to := sliceOf(part)
		if to >= 0 {
			return to - from
		}
		return map[string]int{"n": 8, "p": 4, "q": 8}[name]
	}
	rest, open := len(text), 0
	for _, part := range y.parts {
		if n := size(part); n > 0 {
			rest -= n
		} else {
			open++
		}
	}
	for _, part := range y.parts {
		n := size(part)
		if n == 0 {
			if open--; open == 0 {
				n = max(rest, 0)
			} else if n = w.IntN(max(rest, 0) + 1); w.IntN(2) == 0 {
				n = min(n&^3, max(rest, 0))
			}
			rest -= n
		}
		n = min(n, len(text))
		if name, from, to := sliceOf(part); name != "tag" {
			old := v[name]
			for len(old) < from+n {
				old += "\xff"
			}
			if end := from + n; to >= 0 {
				v[name] = old[:from] + text[:n] + old[end:]
			} else {
				v[name] = old[:from] + text[:n]
			}
		}
		text = text[n:]
	}
}

// A program takes one of two ways, and the sender says which. Each checks a text
// with its own borders, tags and slices under the same key or the same hash. Every
// text that was signed or hashed for one way is tried on the other one. What the
// source reads out of a whole text whose hash it has is agreed on both ways.
func TestTwoReadings(t *testing.T) {
	builds, limits, stolen, spared := 0, 0, 0, 0
	for seed := range uint64(8000) {
		w := &thief{Rand: rand.New(rand.NewPCG(seed, 10))}
		ways := []way{w.way(), w.way()}
		if w.IntN(3) == 0 { // other slices of the same text
			ways[1].parts, ways[1].kind = ways[0].parts, ways[0].kind
			if i := slices.IndexFunc(ways[0].parts, func(s string) bool { return s == "a" || s == "b" }); i >= 0 {
				ways[1].limit = ways[0].parts[i] + []string{" 0 4", " 0 8", " 4 12", " 8", " 8 16"}[w.IntN(5)]
			}
		}
		if w.IntN(2) == 0 {
			ways[1].kind = ways[0].kind
		}
		signed, texts, agreed, sums := map[string]bool{}, [][]string{nil, nil}, uint64(7), []string{`""`, `""`}
		good, one := true, w.IntN(2) == 0
		for i, y := range ways {
			for k := range 2 {
				v := map[string]string{"n": word(uint64(w.IntN(1000))), "p": word(uint64(w.IntN(1000)))[4:], "q": word(uint64(w.IntN(1000)))}
				for _, name := range []string{"a", "b", "note"} {
					v[name] = []string{word(uint64(w.IntN(1000))), word(uint64(w.IntN(1000)))[4:], word(uint64(w.IntN(200))) + "memo of", "\x00\x00\x03\xe8rent"}[w.IntN(4)]
				}
				if y.size > 0 {
					v["a"] = (v["a"] + "\x00\x00\x00\x00\x00\x00\x00\x00")[:y.size]
				}
				text, ok := y.text(v)
				if _, limited := y.most(v); !ok || !limited {
					good = false
					break
				}
				hash := y.kind == 2 || y.kind == 3
				if hash && (k > 0 || i > 0 && one && ways[0].kind == y.kind) {
					continue // the author has hashed one text
				}
				if n, ok := y.most(v); ok {
					agreed = max(agreed, n)
				}
				texts[i] = append(texts[i], text)
				sum := sha512.Sum512_256([]byte(text))
				switch y.kind {
				case 1:
					signed[string(sum[:])] = true
				case 0:
					signed[text] = true
				default:
					sums[i] = fmt.Sprintf("FromHex(\"%x\")", sum)
				}
			}
		}
		if !good {
			continue
		}
		if sums[1] == `""` {
			sums[1] = sums[0]
		}
		for i, y := range ways {
			for k, z := range ways {
				if len(texts[i]) == 1 && y.kind >= 2 && z.kind >= 2 && sums[i] == sums[k] && len(z.parts) == 1 {
					v := map[string]string{}
					w.fill(z, texts[i][0], v)
					if n, ok := z.most(v); ok {
						agreed = max(agreed, n)
					}
				}
			}
		}
		src := "//tealgo:lsig\npackage p\nconst KEY = FromHex(\"" + strings.Repeat("5c", 32) + "\")\n//tealgo:sign appl allow=rekey\nfunc Approve(a, b, sig bytes, on bool, n uint64, p [4]byte, q [8]byte) bool {\nif on {\n" +
			ways[0].source(sums[0]) + "}\n" + ways[1].source(sums[1]) + "}\n"
		_, err := Build("p.go", []byte(src))
		if err != nil && !strings.Contains(err.Error(), "E_FLOW") {
			t.Fatal(err, src)
		}
		m := listed(t, mustBuild(t, strings.Replace(src, "allow=rekey", "allow=rekey,fee", 1)).Files["program.teal"])
		m.signed = signed
		theft := ""
		all := slices.Concat(texts...)
		for range 120 {
			i := w.IntN(2)
			v := map[string]string{"n": word(1 << 60), "p": "\xff\xff\xff\xff", "q": word(1 << 60), "a": "", "b": "", "note": ""}
			for _, name := range []string{"a", "b", "note"} {
				v[name] = strings.Repeat("\xff", 4*w.IntN(5))
			}
			w.fill(ways[i], all[w.IntN(len(all))], v)
			fee, ok := ways[i].most(v)
			if !ok || fee <= agreed || len(v["n"]) != 8 || len(v["p"]) != 4 || len(v["q"]) != 8 {
				continue
			}
			m.fields = map[string]any{"TypeEnum": uint64(6), "Fee": fee, "Note": v["note"]}
			if _, ok := m.call(v["a"], v["b"], strings.Repeat("s", 64), []string{"\x80", "\x00"}[i], v["n"], v["p"], v["q"]); ok {
				theft = fmt.Sprintf("a fee of %d, agreed %d, way %d, for %q", fee, agreed, i, v)
			}
		}
		switch {
		case err == nil && theft != "":
			t.Errorf("seed %d: %s\n%s", seed, theft, src)
		case err == nil:
			builds++
			if ways[0].limit+ways[1].limit != "" {
				limits++
			}
		case theft != "":
			stolen++
		default:
			spared++
		}
	}
	t.Log(builds, "build,", limits, "of them with a limit of the sender,", stolen, "are refused and lose money,", spared, "are refused and lost none here")
	if builds < 900 || limits < 200 || stolen < 500 {
		t.Error("the programs say too little")
	}
}
