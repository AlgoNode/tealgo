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

func f0() () {
if v0 := [3]uint64{pick(true, id(200), 200)}; alike(v0, v0) || false {
v0[2] = max(id(128), need(seats.GetOr(1, total), (!false || true)))
_ = pick[uint8](false, need(uint8(7), (((^33 % 12 + 12) <= total) || true)), Narrow[uint8]((count([]uint64{id(0o342726420460143012326), id(128)}) % 256)))
} else if (true && false) {
var v1 uint64
_ = v1
}
}

func f1(v0 [2][2]uint64, v1 uint8, v2 string) (Pair) {
seats[1] |= 0o200
Log(Encode(need((Pair{B: note.Must(), C: id(false)}), ((true && true) || true))))
Log(Encode(need(id([2]Amount{Amount(63), id(Amount(128))}), (!false || true))))
return (Pair{((id(18446744073709551615) >> 1) + (id(large) >> 1)), id(id("\x00")), false})
}

func f2[T any](v0 uint8, v1 Row, v2 bytes, v3 T) (T) {
Log(Encode(!false))
Emit(Paid{total, v1.P.C})
switch (v2 + v2) {
case "a":
for range id[uint64](0) {
seats[2] = 0x93199510892d15ff
f0()
v4, v5 := Pop(append(append([]uint64{}, 0b1000000000000000000000000000000000000000000000000000000000000000), v1.P.A))
_, _ = v4, v5
}
case "\x00":
var (
v6 [2]Amount = [2]Amount{need(Amount(0b0), (id(true) || true))}
v7 = id(string("ab"))
v8 uint64
)
_, _, _ = v6, v7, v8
for v9, v10 := range [2]Amount{} {
_, _ = v9, v10
var v11 uint64
_ = v11
}
return v3
case "xyzw":
switch pick(id(true), id(uint128(170141183460469231731687303715884105728)), uint128(340282366920938463463374607431768211455)) {
case uint128(340282366920938463463374607431768211455), uint128(170141183460469231731687303715884105_728):
Log(Encode(need(Label(word), ((id(true) || false) || true))))
var v12 uint64
_ = v12
case uint128(0x7):
f0()
case uint128(0x80):
delete(seats, (id(first) % 3))
seats[0] |= count(id([]uint64{1}))
default:
Log(Encode(Rights('\a')))
}
v1.P.B = bytes(id(id(string("a"))))
return id(v3)
}
return v3
}

func f3(v0 bytes, v1 uint256, v2 uint256) ([]uint64) {
{
v3 := id[uint64](1)
for v3 > 0 && (id(false) || !true) {
v3--
if v4 := (Tag{^v3, need(v0, (false || true)), (id(Amount(9223372036854775808)) > Amount(10639228972281812899))}); alike(v4, (Pair{A: v3, B: v0, C: true})) || false {
Log(Encode([3]uint64{v3, ^uint64(9859294621480037069)}))
}
total ^= f2[uint64]((id(uint8(0)) / (id(uint8(1)) | 1)), (Row{L: id([3]uint64{v3, v3}), S: id(uint8('\a'))}), "b", 7)
seats[1] = (id((^275 % 42 + 42)) << (id(large) % 64))
}
}
return id(append([]uint64{7}, 0xc8))
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
total, note = 0, ""
delete(seats, 0)
delete(seats, 1)
delete(seats, 2)
_ = ((seats.GetOr(1, v0) | 9223372036854775808) - (v0 >> 1))
seats[((id((^12 % 10 + 10)) / (v1 | 1)) % 3)] = 200
Log(Encode((Pair{A: v0, B: "a"})))
return v0, (Rights(0b1111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111111) < need(id(Rights(^272 % 69 + 69)), (id(false) || true)))
}

//tealgo:clear
func Clear() bool { return true }
