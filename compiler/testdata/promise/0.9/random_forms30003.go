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

func f0() (v0 []uint64) {
{
note = Itob(len("\x00"))
var v1 uint40
_ = v1
{
v2 := id[uint64](1)
for {
if v2 == 0 || !id((true && false)) {
break
}
v2--
Log(Encode(pick(pick[bool](true, false, false), Amount(18446744073709551615), ((id(Amount(6267084458909131464)) | 9223372036854775808) - (id(Amount(200)) >> 1)))))
Log(Encode([2][2]uint64{[2]uint64{}}))
}
}
}
Log(Encode(^id(uint128(0b11111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111))))
note = ((id("b") + "") + ("xyzw" + id("ab")))
return
}

func f1() (bool) {
Log(Encode(uint128(0o177)))
v0 := id((Tag{A: ((uint64((id("a\x00") + "xyz")[2]) >> 32) * (Narrow[uint64](Rights(^29 % 68 + 68)) >> 32)), B: (Join([]bytes{"a", id(`abc`)}, "xyzw") + Itob((^259 % 58 + 58))), C: (((id(uint8(7)) | 128) - (id(uint8('\a')) >> 1)) <= uint8(0x47))}))
_ = v0
Log(Encode(Amount(0x0)))
if v0.C {
var (
v1 [size]uint64 = [3]uint64{}
v2 = id(id(id(0o200)))
v3 uint64
)
_, _, _ = v1, v2, v3
}
return need(v0.C, (true || true))
}

func f2[T any](v0 bytes, v1 T) (T) {
v2 := (v0 + "wxyz")[2:2]
_ = v2
seats[1] |= pick[uint64](true, 128, total)
return v1
}

func f3(v0 [3]uint64) () {
v0[0], v0[0] = v0[0], v0[0]
v1 := [2][2]uint64{[2]uint64{pick(false, total, total)}}
_ = v1
switch ^id(uint128(0xbb657fa8a961838e82de6d67b7f2975b)) {
case uint128(7), uint128(0x80000000000000000000000000000000):
if HasSuffix(need(string(""), (true || true)), id(string(""))) {
var (
v2 Row = f2[Row](need(note, (id(false) || true)), (Row{(Tag{A: total.Must()}), [3]uint64{third}, id(uint256(1)), uint8(0x2c)}))
v3 = id((id(uint40(39)) << (total % 40)))
v4 uint64
)
_, _, _ = v2, v3, v4
break
} else if !true {
var v5 uint256
_ = v5
v6, v7 := Pop(append(append([]uint64{(^182 % 11 + 11), 63, 1}, id(first)), (id(63) ^ id(0o0))))
_, _ = v6, v7
}
break
case uint128(1):
Log(Encode((Pair{len(string("abc")), need("a", (false || true)), id(true)})))
Log(Encode((Pair{A: Narrow[uint64]((Rights(0) % 1000)), B: (note + "wxyz")[2:4]})))
case uint128(128):
Emit(Paid{uint64(id(uint40(7))), (id(uint128(200)) <= uint128(170141183460469231731687303715884105728))})
}
for range id[uint64](2) {
if Contains(f2[bytes]("\x00", "b"), Join([]bytes{id("b"), "\x00"}, `abc`)) {
var (
v8 Amount = ^((id(Amount(2)) >> 1) + (id(Amount(^208 % 26 + 26)) >> 1))
v9 = id(HasSuffix(id("\x00"), id("")))
v10 uint64
)
_, _, _ = v8, v9, v10
seats[((v10 << (v10 % 64)) % 3)] = v10
}
{
Emit(Paid{(^61 % 71 + 71), (true || false)})
}
}
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
total, note = 0, ""
delete(seats, 0)
delete(seats, 1)
delete(seats, 2)
{
_ = (id((id(Label("\x00")) + Label("a"))) + Label("b"))
seats[(v1 % 3)] = Narrow[uint64](((id(Rights(^151 % 45 + 45)) | id(Rights(^12 % 61 + 61))) % 1000))
}
if (((total | 9223372036854775808) - (v1 >> 1)) > 18446744073709551000) {
_ = failWith((Pair{B: "\x00", C: false}))
}
Log(Encode((Pair{A: ^total.Must(), C: v2})))
switch v3 := "\x00"; v3 {
case "xyzw", "a\x00":
var v4 uint128
_ = v4
return max(v0, v1), true
case "\x00", "a":
var (
v5 uint40 = uint40(200)
v6 = id(Label("a")[2:3])
v7 uint64
)
_, _, _ = v5, v6, v7
for v8 := id[uint64](1); v8 < 2; v8 += 2 {
Emit(Paid{(id(large) & id(1)), (v2 || true)})
}
default:
seats[2] = v0
var v9 string
_ = v9
}
return id(f2[uint64]("b", 9223372036854775_808)), (uint256(109003329981096410369129672697914879049416277488961975752375454797394186863861) < (id(uint256(^17 % 73 + 73)) % (id(uint256(0o17777777777777777777777777777777777777777777777777777777777777777777777777777777777777)) | 1)))
}

//tealgo:clear
func Clear() bool { return true }
