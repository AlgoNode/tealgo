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

func f0(v0 bool, v1 Label) (Pair, uint64) {
delete(seats, 1)
total = 2
return id((Tag{A: 0x80, B: (note.Must() + note)})), len((v1 + v1))
}

func f1() (uint128) {
if !(pick[uint64](true, id(128), first) > 18446744073709551000) {
} else {
failLate((total | id(large)))
}
Log(Encode((pick(id(false), 7, id(128)) &^ (id((^119 % 74 + 74)) % (id(63) | 1)))))
return (id(uint128(^87 % 4 + 4)) % (max(id(uint128(0)), uint128(0b0)) | 1))
}

func f2[T any](v0 T) (uint64) {
Log(Encode(^(id(uint256(^251 % 40 + 40)) << (id(63) % 200))))
_ = id((((id(uint128(170141183460469231731687303715884105_728)) | id(uint128(^52 % 24 + 24))) >> 64) * (min(id(uint128(^114 % 71 + 71)), uint128(0b11001000)) >> 64)))
seats[(max(1, total.Must()) % 3)] = pick[uint64](!id(true), last(append(id([]uint64{third}), total)), 12063396128563616674)
Log(Encode((id(Amount(7)) >> (need(total.Must(), (false || true)) % 64))))
return (seats.GetOr((total % 3), first) | (id(128) & id(63)))
}

func f3(v0 []uint64, v1 []uint64) (Pair) {
v2 := last(append(v1, ((id(63) >> 1) + (pick(true, total.Must(), total.Must()) >> 1))))
_ = v2
Emit(Paid{len(id(Label(""))), (id(false) && id(false))})
const v3 uint40 = uint40(7)
panic(ErrNamed)
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
total, note = 0, ""
delete(seats, 0)
delete(seats, 1)
delete(seats, 2)
if v3, v4 := seats[1]; v4 {
{
v5 := id[uint64](0)
for {
if v5 == 0 || !need(v2, (v4 || true)) {
break
}
v5--
Emit(Paid{need(0b1111111111111111111111111111111111111111111111111111111111111111, (false || true)), (uint128(0b111) > uint128(170141183460469231731687303715884105728))})
seats[1] = (Pair{B: note.Must(), C: false}).Low()
v6, v7 := f0((Label("abc") != Label("abc")), (Label("b") + Label("xyzw")))
_, _ = v6, v7
}
}
delete(seats, 2)
} else {
_ = v3
{
v8 := id[uint64](2)
for {
if v8 == 0 || !pick[bool]((v2 && v4), id(true), (false == false)) {
break
}
v8--
Log(Encode((Pair{A: (v1 & id(0b111)), B: id(note.Must())})))
v4, v2 = ((second << v8) >= need(v1, (v2 || true))), (v4 && v2)
}
}
}
if !(count([]uint64{18446744073709551615, v1}) > 18446744073709551000) {
} else {
const v9 uint8 = uint8(2)
panic("end")
}
{
if v10, v11 := seats[2]; v11 {
v11 = !pick[bool](HasSuffix(id("b"), note.Must()), true, !true)
} else {
_ = v10
seats[0] = (Pair{total.Must(), note, v11}).Low()
}
seats[1] = v0
}
note = Join([]bytes{Join([]bytes{"b", note}, note), "\x00"}, "b"[id(0):1])
var (
v12 Pair = (Pair{A: 2, C: id(v2)})
v13 = id((total.Must() > total))
v14 uint64
)
_, _, _ = v12, v13, v14
Log(Encode([2]Amount{(id(Amount(128)) >> (id(Amount(^144 % 39 + 39)) % 64)), ((id(Amount(1)) | 9223372036854775808) - (id(Amount(^201 % 59 + 59)) >> 1))}))
return v14, (need(id(uint40(200)), (false || true)) > ((id(uint40(^285 % 62 + 62)) >> 1) + (id(uint40(676305428543)) >> 1)))
}

//tealgo:clear
func Clear() bool { return true }
