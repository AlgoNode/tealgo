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

func f0(v0 [2]Amount) () {
for v1, v2 := range [3]uint64{0o200, id(9292596182654048532)} {
_, _ = v1, v2
for v3, v4 := range need([3]uint64{v2, v1, v1}, (true || true)) {
_, _ = v3, v4
Emit(Paid{(v4 % (v1 | 1)), true})
delete(seats, 1)
}
switch v5 := pick(false, string("xyzw"), id(string(`abc`))); v5 {
case "xyzw", "a":
Emit(Paid{^v2, false})
v6, v7 := Pop(append(append([]uint64{v1}, total.Must()), last(append(id([]uint64{v1}), v2))))
_, _ = v6, v7
case "abc":
var v8 [size]uint64 = need([3]uint64{(v2 % (v1 | 1)), last(append(id([]uint64{v2, id(7), v2}), v2))}, (need((false && false), (alike(false, false) || true)) || true))
_ = v8
case "b", "ab":
delete(seats, (count([]uint64{v2}) % 3))
return
default:
Log(Encode(((Narrow[uint256]((id(18446744073709551615) % 256)) >> 1) + (need(uint256(57896044618658097711785492504343953926634992332820282019728792003956564819968), (true || true)) >> 1))))
}
break
}
}

func f1(v0 [2]Amount, v1 Rights, v2 uint128) (uint256) {
v0[id(1)] = pick(!(0o560174620056114453502 < total.Must()), (id(Amount(0xc8)).Next() % (id(Amount(0o0)) | 1)), pick((uint40(128) <= uint40(549755813888)), (id(Amount(0x0)) & id(Amount(0x80))), ^id(Amount(18446744073709551615))))
Log(Encode((Pair{A: (id(2) | id(63)), C: (id(Amount(200)) > Amount(63))})))
return pick(need(false, (id(false) || true)), id(uint256(1)), id(uint256(71937924813919148694222881673526718592520428454551185913761216967577960282066)))
}

func f2[T any](v0 bytes, v1 Amount, v2 []uint64, v3 T) (uint64) {
delete(seats, 1)
var v4 Row
_ = v4
seats[2] = max(total, need(third, (true || true)))
Log(Encode((id(true) || (true && true))))
return (Narrow[uint64](uint128(0o310)) << ((id(third) % (id(0x8000000000000000) | 1)) % 64))
}

func f3(v0 [3]uint64, v1 uint128, v2 bool) (uint256) {
delete(seats, 0)
f0(pick(v2, id([2]Amount{}), [2]Amount{Amount(1)}))
for v3 := range id[uint64](0) {
_ = v3
if v4 := (Join([]bytes{"xyzw", note}, "b") == id("b")); alike(v4, v4) || ((uint8(7) <= uint8(204)) && Contains(id(string("ab")), string(word))) {
f0([2]Amount{Amount(128)})
v5 := pick[Row](v4, (Row{}), (Row{P: need((Tag{total, "\x00", v4}), (v2 || true)), L: [size]uint64{1: first}, W: uint256(0o0)}))
_ = v5
}
_ = need((Pair{(v3 / (v3 | 1)), ("" + "a"), (v1 < uint128(0b1111110001001101111110000001111111101000101101101011100010111011011110101101100100100100011000011100110111001010000001110010001))}), (!need(v2, (v2 || true)) || true))
}
return ^((id(uint256(1)) | 57896044618658097711785492504343953926634992332820282019728792003956564819968) - (id(uint256(^156 % 74 + 74)) >> 1))
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
total, note = 0, ""
delete(seats, 0)
delete(seats, 1)
delete(seats, 2)
v0, v3 := third, id(v1)
_ = v3
if (min(v1, v1) > 18446744073709551000) {
panic("end")
}
switch v4 := max(uint40(0o17777777777777), need(id(uint40(1099511627775)), (v2 || true))); v4 {
case uint40(0o10000000000000):
Log(Encode(((id(uint8(0o0)) & id(uint8(0x7))) >> (id(id(uint8(7))) % 8))))
if ((id(uint8(^247 % 15 + 15)) ^ id(uint8(0b10))) < need(uint8(0x1), (v2 || true))) {
f0([2]Amount{Amount(0x8000000000000000)})
seats[((v1 | v0) % 3)] = id(v3)
var (
v5 bytes = (("\x00" + `abc`) + Itob(0xc8))
v6 = id(Label("abc"))
v7 uint64
)
_, _, _ = v5, v6, v7
return v0, v2
}
case uint40(7), uint40(200):
seats[1] = seats.GetOr(0, ((id(third) >> 32) * (id(large) >> 32)))
Assert(!(last(append([]uint64{}, id(7))) > 18446744073709551000), "guard")
default:
if v8, v9 := seats[(id(first) % 3)]; v9 {
failLogged()
var (
v10 [2][2]uint64 = [2][2]uint64{id([2]uint64{v1}), [2]uint64{v1}}
v11 = id(HasPrefix(id(string("xyzw")), string("a")))
v12 uint64
)
_, _, _ = v10, v11, v12
} else {
_ = v8
v13 := v2
_ = v13
}
var (
v14 uint64 = ((max(v0, v0) >> 32) * ((id(0b10) ^ v0) >> 32))
v15 = id((false && false))
v16 uint64
)
_, _, _ = v14, v15, v16
return f2[uint64]((note + "\x00"), (id(Amount(128)) &^ Amount(9722159254147546733)), []uint64{total.Must(), v14, v1}, (^53 % 90 + 90)), !v15
}
if ((total &^ v0) > 18446744073709551000) {
_ = failWith(id(string("")))
}
Emit(Paid{v3, need(v2, v2)})
return count([]uint64{v0, total}), need((id(Amount(2)) >= Amount(18446744073709551615)), (pick(true, id(true), v2) || true))
}

//tealgo:clear
func Clear() bool { return true }
