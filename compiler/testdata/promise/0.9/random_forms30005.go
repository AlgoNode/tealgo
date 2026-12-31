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

func f0(v0 uint64, v1 []uint64) (Pair) {
Log(Encode(uint256(^96 % 41 + 41)))
return pick[Pair]((false && true), (Tag{A: total, B: "abc", C: true}), need(id((Pair{B: ""})), (id(true) || true)))
}

func f1(v0 uint256) (Pair) {
var v1 bool
_ = v1
v0, v2 := ^(v0 & v0), id(odd(Amount(^137 % 75 + 75)))
_ = v2
return (Pair{})
}

func f2[T comparable](v0 uint64, v1 T) (T) {
if true {
Log(Encode([2][2]uint64{[2]uint64{}}))
return id(v1)
}
Log(Encode(id((total / (v0 | 1)))))
Log(Encode(v0))
return v1
}

func f3(v0 Rights) (v1 Label) {
{
v2 := id[uint64](2)
for {
if v2 == 0 || !id(false) {
break
}
v2--
seats[0] = ((v2 >> (v2 % 64)) | ^id(0o1777777777777777777777))
seats[2] = (v2 / ((total & id(large)) | 1))
{
seats[2] = id(seats.GetOr(2, total))
break
}
}
}
at1:
switch pick[uint40](true, uint40(7), uint40(2)) {
case uint40(549755813888), uint40(1099511627775):
switch id(uint8(200)) {
case uint8(200), uint8(0o200):
Log(Encode(len(Label("\x00"))))
return (pick[Label](false, Label("ab"), v1) + "wxyz")[1:1]
case uint8(^299 % 85 + 85):
Emit(Paid{max(total.Must(), total), f2[bool]((^151 % 17 + 17), true)})
Log(Encode(f2[bool](4546369700609011057, HasSuffix(id(string("a\x00")), string("")))))
return
default:
seats[2] |= seats.GetOr((min(total.Must(), 63) % 3), (^51 % 25 + 25))
const v3 uint64 = 0
}
var v4 uint64
_ = v4
return (Label(note.Must()) + Label("ab"))
default:
switch (note + "abc") {
case "b":
delete(seats, 1)
break at1
case "a":
v5 := (Pair{total, (("xyzw" + "wxyz")[id(1):3] + ("a\x00" + "b")), id(((Pair{A: id(0x3f), C: false}) == (Tag{A: total, C: true})))})
_ = v5
default:
seats[((id(7) % (total | 1)) % 3)] = (id((^261 % 42 + 42)) | pick(id(true), (^297 % 3 + 3), id(first)))
}
break at1
}
Log(Encode((Tag{C: need(false, (false || true))})))
return
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
total, note = 0, ""
delete(seats, 0)
delete(seats, 1)
delete(seats, 2)
{
if !((v1 | v1) > 18446744073709551000) {
} else {
v3 := id(uint128(^89 % 18 + 18))
_ = v3
_ = checkBelow(second, 128)
}
switch v4 := pick(!v2, need(v0, (v2 || true)), id((^33 % 50 + 50))); v4 {
case 0b111:
v5 := v2
_ = v5
case 1, 128:
Log(Encode(need(f2[uint8](0, uint8(34)), (v2 || true))))
v6, v7 := Pop(append(append([]uint64{id(2), v0, v1}, []uint64{}...), last(append([]uint64{63}, id(2)))))
_, _ = v6, v7
default:
v8 := ^uint40(uint40(128))
_ = v8
return need(((id((^122 % 13 + 13)) | 9223372036854775808) - (id(9223372036854775808) >> 1)), ((uint8(128) >= uint8(2)) || true)), ((total <= v0) || pick[bool](v2, v2, v2))
}
for v9, v10 := range id([3]uint64{v0}) {
_, _ = v9, v10
delete(seats, 1)
seats[(f2[uint64](7, v1) % 3)] = v1
seats[1] = total.Must()
}
return id(v0), need(((Pair{A: v1, B: id("")}) != (Pair{v0, note, v2})), (!true || true))
}
}

//tealgo:clear
func Clear() bool { return true }
