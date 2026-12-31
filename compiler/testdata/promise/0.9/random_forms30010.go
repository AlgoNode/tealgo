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

func f0(v0 uint40) (v1 uint8) {
if (len(id([]uint64{(^198 % 37 + 37)})) > 18446744073709551000) {
Reject()
}
switch Label("b") {
case "b":
v2 := bytes(((string(word) + string("abc")) + (id(string("b")) + string("a\x00"))))
_ = v2
case "xyzw", "ab":
if ((v0 ^ v0) < (v0 | v0)) {
break
} else if pick(false, false, false) {
Emit(Paid{id((Pair{B: "b", C: false})).Low(), (Amount(0b111) < Amount(200))})
delete(seats, ((id(200) &^ (^106 % 33 + 33)) % 3))
}
case "\x00":
if v3 := (min(id(Rights(^68 % 31 + 31)), grant) > (id(Rights(0x1)) / (id(Rights(57896044618658097711785492504343953926634992332820282019728792003956564819968)) | 1))); alike(v3, v3) || Contains(id(string("\x00")), (id(string("\x00")) + string("abc"))) {
Log(Encode((Tag{A: 200, C: id(id(false))})))
Log(Encode(id((true || v3))))
Reject()
} else {
seats[((total | total) % 3)] = (((id(63) | id(second)) >> 1) + (pick(true, 63, large) >> 1))
seats[2] = 2
v4 := need((id(Label(`abc`)) + (Label("ab") + id(Label("a\x00")))), ((v3 && id(false)) && (id(Rights(0)) <= Rights(^270 % 32 + 32))))
_ = v4
}
}
return
}

func f1() () {
Log(Encode((failWith(uint128(0)) <= (id(uint128(^234 % 46 + 46)) << (id(2) % 128)))))
}

func f2[T comparable](v0 T) (T) {
var (
v1 Rights = ^id(Rights(57896044618658097711785492504343953926634992332820282019728792003956564819_968))
v2 = id((false && false))
v3 uint64
)
_, _, _ = v1, v2, v3
const v4 bytes = "a"
note = pick[bytes](v2, Itob(128), v4)
Emit(Paid{v3, id(true)})
return v0
}

func f3() (string) {
if v0 := bytes((string("\x00") + string("a"))); alike(v0, "a") || (true && id(false)) {
if (need(13227622365157406_067, (false || true)) > 18446744073709551000) {
panic(ErrNamed)
}
v1 := [3]uint64{(id(Label("b")).Size() >> ((id(large) | id(0o1000000000000000000000)) % 64)), count(append([]uint64{total}, second))}
_ = v1
return string(v0)
}
for v2, v3 := range id([]uint64{200, total, total.Must()})[0:] {
_, _ = v2, v3
delete(seats, ((v3 / (v3 | 1)) % 3))
}
if (((total.Must() | 9223372036854775808) - (id(first) >> 1)) > 18446744073709551000) {
refuse()
}
return ((string("a\x00") + string("abc")) + (string(word) + string("xyzw")))
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
total, note = 0, ""
delete(seats, 0)
delete(seats, 1)
delete(seats, 2)
var v3 [2]Amount = [2]Amount{odd(pick(v2, Amount(63), Amount(63))), Amount(128)}
_ = v3
v4 := v3[id(0)].Flip()
_ = v4
var v5 bool
_ = v5
var v6 uint64 = id(v0)
_ = v6
Log(Encode(id(uint256(115792089237316195423570985008687907853269984665640564039457584007913129639935))))
return min((id(0xffffffffffffffff) & v4), (v0 % (v0 | 1))), Contains(("ab" + "wxyz")[1:1], Join([]bytes{note, "a\x00"}, "abc"))
}

//tealgo:clear
func Clear() bool { return true }
