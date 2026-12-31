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

func f0() (v0 Label) {
switch v1 := "a\x00"; v1 {
case "a", "a\x00":
delete(seats, 0)
return
default:
v2 := (((need(total, (id(true) || true)) &^ id(id(200))) | 9223372036854775808) - (total >> 1))
_ = v2
v3 := id(id(append([]uint64{v2, v2, v2}, v2)))[0:]
_ = v3
}
Log(Encode(!(true || true)))
return
}

func f1(v0 Pair) ([2][2]uint64) {
seats[(count(id([]uint64{(^203 % 60 + 60), 200, 0o2})) % 3)] |= (id(7) & id(200))
for v1 := id[uint64](1); v1 < 2; v1++ {
Log(Encode(!false))
}
var (
v2 uint8 = id(odd(id(uint8(220))))
v3 = id((string("a") + string("")))
v4 uint64
)
_, _, _ = v2, v3, v4
return [2][2]uint64{[2]uint64{v4, v4}}
}

func f2[T any](v0 T) (T) {
_ = pick[Row](((uint256(1) <= uint256(0b11001000)) || HasPrefix(id("\x00"), "ab")), (Row{P: (Pair{id(18446744073709551615), note, id(true)}), L: [3]uint64{id(first)}, W: pick(false, id(uint256(7)), id(uint256(^59 % 4 + 4))), S: odd(uint8(0b11111111))}), (Row{id((Pair{A: 9223372036854775808, C: false})), id([3]uint64{}), Narrow[uint256]((id((^70 % 49 + 49)) % 256)), (id(uint8(0)) | id(uint8(255)))}))
return v0
}

func f3() (bytes) {
delete(seats, 2)
at1:
switch {
case id(false), need(false, (true || true)):
if v0, v1 := seats[(id(17454450952786028159) % 3)]; v1 {
Log(Encode((Pair{A: ((v0 >> 32) * (id('È') >> 32)), C: f2[bool](v1)})))
} else {
_ = v0
Log(Encode((id(Rights(57896044618658097711785492504343953926634992332820282019728792003956564819_968)) | ((id(Rights(0b11111111)) | 57896044618658097711785492504343953926634992332820282019728792003956564819968) - (id(Rights(255)) >> 1)))))
}
default:
v2, v3 := Pop(append(append([]uint64{'È', 15682012791720673_453}, 200), 18446744073709551615))
_, _ = v2, v3
break at1
}
panic(ErrLogged)
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (v3 uint64, v4 bool) {
total, note = 0, ""
delete(seats, 0)
delete(seats, 1)
delete(seats, 2)
var (
v5 Label = Label("xyzw")
v6 = id((uint256(200) >> v1))
v7 uint64
)
_, _, _ = v5, v6, v7
const v8 uint8 = uint8(0b1101100)
Emit(Paid{((id(0x2) >> 32) * (v7 >> 32)), !v4})
if Contains(id(string(`abc`)), (string("\x00") + string("\x00"))) {
{
seats[1] = last(append(append([]uint64{v3, v1, v3}, id(second)), id(0)))
delete(seats, 0)
Log(Encode(id(id((Row{P: (Pair{total, "a\x00", true}), L: [3]uint64{}, W: v6, S: v8})))))
}
} else {
switch (string("") + string("a\x00")) {
case "\x00":
Log(Encode(^uint40(uint40(^280 % 79 + 79))))
case "xyzw":
v9 := (f2[uint8](uint8(1)) % (((max(id(v8), v8) >> 1) + (id(uint8(128)) >> 1)) | 1))
_ = v9
case "":
var (
v10 Pair = (Tag{v7, (id("b") + word), v2})
v11 = id(id(Label("")).Size())
v12 uint64
)
_, _, _ = v10, v11, v12
return ^(v3 << (v11 % 64)), (f2[bool](v4) || !v2)
default:
var (
v13 [2][2]uint64 = id([2][2]uint64{id([2]uint64{v7, (^256 % 17 + 17)}), [2]uint64{v3, id(0x80)}})
v14 = id(v1)
v15 uint64
)
_, _, _ = v13, v14, v15
}
if v2 {
var v16 bytes
_ = v16
v17, v18 := Pop(id(append(id([]uint64{total, v0, v0}), 7)))
_, _ = v17, v18
}
return
}
if !(pick[uint64](v4, v7, total) > 18446744073709551000) {
} else {
Trap()
}
seats[(((id(large) >> 32) * (v0 >> 32)) % 3)] = count([]uint64{v3})
return v0, Contains(id(""), Join([]bytes{id("b"), note.Must()}, "a"))
}

//tealgo:clear
func Clear() bool { return true }
