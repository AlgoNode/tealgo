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

func f0() (Pair, [2]Amount) {
var v0 bool
_ = v0
delete(seats, 0)
var v1 Rights = ((id(Rights(20043034943454928032212098936028568787327923794582383078713542895505985070_433)) >> 128) * (pick(v0, ((id(grant) >> 128) * (id(Rights(0o14053315472274376022126375031703261734530641604610470463112035145175747050251411637050)) >> 128)), id(Rights(255))) >> 128))
_ = v1
switch v1 {
case grant:
var (
v2 uint256 = need(id(uint256(200)), ((third < 7) || true))
v3 = id("ab")
v4 uint64
)
_, _, _ = v2, v3, v4
var (
v5 bytes = need(pick[bytes](v0, v3, "ab"), (HasSuffix(note, "xyzw") || true))
v6 = id(bytes(string("")))
v7 uint64
)
_, _, _ = v5, v6, v7
case Rights(2):
Log(Encode(id([2]Amount{Amount(1), Amount(^48 % 51 + 51)})))
case Rights(0o200):
{
v8 := id[uint64](3)
for {
if v8 == 0 || !need(v0, (need(false, (v0 || true)) || true)) {
break
}
v8--
seats[1] = (failWith(7) >> (v8 % 64))
}
}
default:
total = (need(id(third), (false || true)) &^ max(id(128), 63))
if v9 := HasSuffix(id(string("a")), (string("ab") + string("ab"))); alike(v9, v9) || true {
Log(Encode((Pair{C: (id((Tag{id(1), id("ab"), v9})) != (Tag{A: id(18446744073709551615), B: "xyzw"}))})))
var v10 bytes = (bytes((string("a\x00") + id(string("a\x00")))) + `abc`)
_ = v10
} else {
delete(seats, 0)
}
}
return (Pair{A: id(0xffffffffffffffff), B: need("a", (false || true)), C: false}), [2]Amount{min(id(Amount(0o1)), Amount(63)), Amount(18446744073709551615)}
}

func f1(v0 uint8, v1 bytes) () {
v2, v3 := Pop(append(append([]uint64{id(1)}, total), ((id(0o77) >> 32) * (id(0x3f) >> 32))))
_, _ = v2, v3
v4, v5 := Pop(id(need(v2, (id(true) || true))))
_, _ = v4, v5
var v6 uint64 = Narrow[uint64]((failWith(uint256(7)) % 1000))
_ = v6
for v7 := id[uint64](0); v7 < 4; v7 += 2 {
var (
v8 uint64 = ^min(v6, v3)
v9 = id(^id(Amount(18446744073709551615)))
v10 uint64
)
_, _, _ = v8, v9, v10
v11 := ((Label("b") + (Label("abc") + Label("ab"))) + (Label("\x00") + need(id(Label("a")), (id(true) || true))))
_ = v11
v12, v13 := f0()
_, _ = v12, v13
}
}

func f2[T any](v0 uint64, v1 bool, v2 [2][2]uint64, v3 T) (uint64) {
if id((id(uint256(57896044618658097711785492504343953926634992332820282019728792003956564819968)) < id(uint256(200)))) {
Log(Encode((Tag{A: (v0 % (id(63) | 1)), B: (note.Must() + "wxyz")[id(0):1]})))
seats[2] = (min(v0, v0) << (count([]uint64{}) % 64))
} else if pick[bool](false, v1, v1) {
if ((id(uint8(7)) << (id(uint8(^12 % 19 + 19)) % 8)) >= (id(uint8(128)) | id(uint8(128)))) {
f1(id(uint8(7)), `abc`)
} else if !v1 {
v4, v5 := Pop(append(pick[[]uint64](v1, []uint64{v0, first}, []uint64{63}), v0))
_, _ = v4, v5
Log(Encode(v0))
}
}
v6, v7 := f0()
_, _ = v6, v7
return (count([]uint64{v0}) ^ v0)
}

func f3() (uint128) {
{
if v0 := (max(total.Must(), id(63)) & (id(large) * total.Must())); alike(v0, v0) || !!false {
Emit(Paid{((v0 | 9223372036854775808) - (total.Must() >> 1)), need(false, true)})
const v1 bytes = "b"
panic(ErrNamed)
} else {
total = v0
Log(Encode(need(^v0, ((true || false) || true))))
}
}
return ((need(id(uint128(1)), (true || true)) >> 64) * ((id(uint128(1)) &^ id(uint128(128))) >> 64))
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
total, note = 0, ""
delete(seats, 0)
delete(seats, 1)
delete(seats, 2)
switch {
case id(false), Contains(id("\x00"), "a\x00"):
switch need(uint128(340282366920938463463374607431768211455), (v2 || true)) {
case uint128(^104 % 3 + 3):
seats[2] = f2[uint64](v0, false, [2][2]uint64{}, (id((^25 % 57 + 57)) / (total | 1)))
v3, v4 := f0()
_, _ = v3, v4
case uint128(227499402378718017258209414077573647929):
seats[2] |= (v0 & id(9223372036854775808))
case uint128(340282366920938463463374607431768211_455):
v5, v6 := Pop(append(id([]uint64{9223372036854775808, v0}), pick(false, id((^21 % 22 + 22)), v1)))
_, _ = v5, v6
case uint128(109335842509143172113410480022412190822), uint128(0x90f325b38c4c14754c14988af4edc12b):
v7 := id(id([]uint64{count([]uint64{v1}), v1}))[0:]
_ = v7
Log(Encode(((Label("xyzw") + Label("ab")) + need(Label("b"), (false || true)))))
return id(pick[uint64](v2, id(0xffffffffffffffff), v0)), id((v1 < v1))
default:
Log(Encode(Contains((string("") + string("a\x00")), string("\x00"))))
seats[1] = ^v1
}
if v8 := !v2; alike(v8, false) || ((id(uint40(^20 % 79 + 79)) % id(uint40(0o1))) < Narrow[uint40]((v1 % 256))) {
seats[(max(v0, v0) % 3)] = 7
Log(Encode(^v0))
const v9 uint128 = uint128(7)
}
case need(v2, (false || true)):
v2 = true
}
seats[1] = pick((uint256(115792089237316195423570985008687907853269984665640564039457584007913129639_935) > uint256(128)), id(v1), v0)
if (large > 18446744073709551000) {
var v10 string = string("a")
_ = v10
var v11 string = ((pick(v2, v10, v10) + (v10 + string("xyzw"))) + string(pick[bytes](v2, "ab", note)))
_ = v11
check(true)
}
return 11284558386955336408, HasSuffix(need(id("ab"), (false || true)), pick(v2, "xyzw", note))
}

//tealgo:clear
func Clear() bool { return true }
