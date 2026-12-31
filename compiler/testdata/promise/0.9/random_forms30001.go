//tealgo:app global=5,1 extra=3
package forms

type Amount uint64
type Rights uint256
type Label bytes
type Pair struct {
	A uint64
	B bytes
	C bool
}
type Row struct {
	P Pair
	L [3]uint64
	W uint256
	S uint8
}

const (
	first uint64 = iota
	second
	third
	large = 1<<64 - 1
	word  = "ab" + "c"
	grant Rights = 1 << 200
)

var total = Global[uint64]("t")
var spare = Global[uint64]("s")
var note = Global[bytes]("n")
var ErrLogged = errors.Logged("LOW", "the value is low")
var ErrNamed = errors.New("named")

func id[T any](x T) T { return x }
func pick[T any](on bool, a, b T) T {
	if on {
		return a
	}
	return b
}
func need[T any](x T, ok bool) T {
	if !ok {
		panic("need")
	}
	return x
}
func alike[T comparable](a, b T) bool { return a == b }
func fail() { panic("fail") }
func failLogged() { panic(ErrLogged) }
func failLate(n uint64) {
	m := AddWrap(n, 7)
	k := txn.Fee
	_, _ = m, k
	Trap()
}
func failDeep() { fail() }
func failWith[T any](x T) T { panic(ErrNamed) }
func refuse() { Reject() }
func check(ok bool) {
	if !ok {
		panic("check")
	}
}
func checkBelow(n, most uint64) uint64 {
	if n >= most {
		Reject()
	}
	return n
}
func (a Amount) Next() Amount { return a ^ 1 }
func (a *Amount) Flip() uint64 {
	*a ^= 3
	return uint64(*a)
}
func (p Pair) Low() uint64 { return p.A & 0xff }
func (p *Pair) Turn(b bytes) (old bytes) {
	old = p.B
	p.B = b
	p.C = !p.C
	return
}
func (p *Pair) Fail() { panic("pair") }

type Tag = Pair
type Paid struct {
	N  uint64
	Ok bool
}

const size = 3

// Entries for the keys 0 to 2.
var seats = GlobalMap[uint64, uint64]("m")

func odd[T ~uint64 | ~uint8](x T) T { return x | 1 }
func count[T any](xs []T) uint64 { return len(xs) }
func last[T any](xs []T) T { return xs[len(xs)-1] }
func (l Label) Size() uint64 { return len(l) }

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

func f0(v0 Label, v1 uint64, v2 [3]uint64) (uint256) {
Log(Encode(min((id(uint256(7)) / (id(uint256(0o1)) | 1)), (id(uint256(57896044618658097711785492504343953926634992332820282019728792003956564819968)) % (id(uint256(^285 % 28 + 28)) | 1)))))
var (
v3 Row = (Row{P: (Pair{v1, "a\x00", false}), L: need(v2, (false || true)), W: ((id(uint256(128)) >> 128) * (id(uint256(0x7)) >> 128)), S: id(uint8(0o7))})
v4 = id(pick(false, v1, v1))
v5 uint64
)
_, _, _ = v3, v4, v5
v2[1] = last(append(append([]uint64{}, (total % (id(63) | 1))), 7))
return v3.W
}

func f1(v0 uint256, v1 bool, v2 Pair) (uint64, uint256) {
Log(Encode((id(false) && (true || v1))))
var (
v3 []uint64 = append(append([]uint64{}, id(5208420554720891_266)), 1)
v4 = id(count(id([]uint64{})))
v5 uint64
)
_, _, _ = v3, v4, v5
Reject()
}

func f2[T comparable](v0 bytes, v1 T) (T) {
Log(Encode(((Label("a") + Label("ab")) + "wxyz")[id(0):0]))
return v1
}

func f3(v0 []uint64) (bytes) {
switch {
case id(id(false)):
{
Log(Encode(need(^id(uint256(0)), (f2[bool](id("ab"), true) || true))))
break
}
}
if (max(id(0b10000000), 9223372036854775808) > 18446744073709551000) {
refuse()
}
Log(Encode((Pair{(^139 % 7 + 7), (id("a\x00") + ""), false})))
seats[0] |= id(Label("ab")).Size()
return ((note + "wxyz")[id(0):2] + ("\x00" + id("b")))
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
total, note = 0, ""
delete(seats, 0)
delete(seats, 1)
delete(seats, 2)
Log(Encode(need(need(string("xyzw"), (v2 || true)), (id(false) || true))))
if !((id(third) & id((^209 % 87 + 87))) > 18446744073709551000) {
} else {
_ = "\x00"
_ = checkBelow(0b10, 3379391579435142943)
}
seats[0] = (need(total.Must(), (false || true)) &^ v1)
v2, v3 := v2, id(pick(v2, string(""), string("xyzw")))
_ = v3
delete(seats, ((v0 &^ id(2)) % 3))
v3, v4 := v3, id(odd(Amount(1)))
_ = v4
return f2[uint64](word, (v0 & id(large))), !v2
}

//tealgo:clear
func Clear() bool { return true }
