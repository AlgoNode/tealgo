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

func f0() (uint64) {
Emit(Paid{((id(second) >> 1) + (id('\a') >> 1)), false})
if (((id(third) >> 32) * (total >> 32)) > 18446744073709551000) {
failLogged()
}
switch v0 := Amount(7666611451925341938); v0 {
case Amount(^264 % 69 + 69), Amount(12691614269874339712):
if alike(pick(id(true), [3]uint64{total, second}, [3]uint64{7}), [3]uint64{(^3 % 57 + 57)}) {
v1, v2 := Pop(append([]uint64{0x3f, id(9223372036854775808)}, id(11945240817267179291)))
_, _ = v1, v2
}
case Amount(0o200), Amount(0x3f):
v3 := Narrow[uint128]((need(2, (Contains(id(string("a")), id(string("xyzw"))) || true)) % 256))
_ = v3
switch v4 := (string("\x00") + string("abc")); v4 {
case "":
delete(seats, 0)
Log(Encode(^total.Must()))
_ = failWith((v3 <= v3))
case "ab", "\x00":
Emit(Paid{(id(0o1) / (total | 1)), id(false)})
seats[0] = large
check(true)
case "b":
const v5 uint64 = 7
break
case "abc":
seats[(seats.GetOr((id(Label("")).Size() % 3), 0o77) % 3)] = ^(id(128) &^ id(0b1111111111111111111111111111111111111111111111111111111111111111))
}
check(false)
default:
v6 := uint40(200)
_ = v6
seats[2] = need(need(second, (false || true)), (true || true))
}
return ((id(9223372036854775808) & id(large)) ^ ^total.Must())
}

func f1() (Label) {
v0, v1 := Pop(append(append([]uint64{(^198 % 84 + 84), id((^45 % 56 + 56)), 936938170930571_990}, id(128)), ^uint64(63)))
_, _ = v0, v1
return Label("xyzw")
}

func f2[T comparable](v0 Label, v1 bool, v2 []uint64, v3 T) (v4 uint64) {
switch v4 {
case (^209 % 30 + 30), (^40 % 66 + 66):
for v5 := range 1 {
_ = v5
v6, v7 := Pop(append(append([]uint64{200, 200, v4}, 63), v5))
_, _ = v6, v7
var (
v8 uint64 = pick[uint64]((uint256(115792089237316195423570985008687907853269984665640564039457584007913129639935) <= uint256(71232524367422102515555861349116844381862088311802967941831235875318561249651)), id(id(18446744073709551615)), f0())
v9 = id((id(uint128(0o2000000000000000000000000000000000000000000)) &^ id(uint128(^155 % 72 + 72))))
v10 uint64
)
_, _, _ = v8, v9, v10
v11 := second
_ = v11
}
switch v12 := Rights(83827034734944794285362926143012419651348041286759884930130146008000262856704); v12 {
case Rights(0o377), Rights(128):
Emit(Paid{id(v0).Size(), id(v1)})
_ = [3]uint64{id(v4), v4, pick(!v1, ((total | 9223372036854775808) - (v4 >> 1)), max(total, total.Must()))}
case Rights(57896044618658097711785492504343953926634992332820282019728792003956564819968):
seats[0] = ((pick(v1, id(0o0), v4) | 9223372036854775808) - ((v4 & v4) >> 1))
Log(Encode(alike((Tag{0b10000000, note, false}), (Pair{A: v4, C: v1}))))
return id(need(v0, v1)).Size()
case Rights(1):
total.Set(pick[uint64](need(v1, (v1 || true)), v4, need(v4, (v1 || true))))
_ = checkBelow(0o2, (^138 % 24 + 24))
case grant:
v13, v14 := Pop(append(append(id([]uint64{v4}), (^257 % 35 + 35)), v4))
_, _ = v13, v14
return pick(id(v1), need(3298632203252036798, false), need(v14, (v1 || true)))
default:
seats[(f0() % 3)] = v4
}
case large:
if (^v4 > 18446744073709551000) {
_ = need(min(pick(id(true), Rights(0o377), grant), ^id(grant)), (v1 || true))
refuse()
}
note = "\x00"
}
note = bytes((string("\x00") + id(string("xyzw"))))
const v15 uint64 = 128
Emit(Paid{second, v1})
return v15
}

func f3(v0 uint40) () {
if false {
var v1 string = string(Join([]bytes{bytes(string("")), bytes(string("ab"))}, Itob(total)))
_ = v1
}
Log(Encode((Tag{})))
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (v3 uint64, v4 bool) {
total, note = 0, ""
delete(seats, 0)
delete(seats, 1)
delete(seats, 2)
f3(need(id(uint40(128)), (true || true)))
v2 = v2
{
v5 := id[uint64](1)
for v5 > 0 && pick((total >= v3), id(v4), id(false)) {
v5--
const v6 bool = true
}
}
return count(need([]uint64{v0}, (v2 || true))), pick[bool](v2, (uint256(^149 % 88 + 88) <= uint256(128)), need(v2, (v2 || true)))
}

//tealgo:clear
func Clear() bool { return true }
