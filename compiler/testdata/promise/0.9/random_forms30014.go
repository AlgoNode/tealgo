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

func f0() (uint256) {
v0 := (note.Must() + need(bytes(string("")), (HasPrefix(id("a\x00"), note.Must()) || true)))
_ = v0
return min(need(uint256(7), (true || true)), (id(uint256(57896044618658097711785492504343953926634992332820282019728792003956564819968)) << (id(0b10) % 200)))
}

func f1(v0 uint64, v1 uint128, v2 string) (Rights) {
v3, v4 := Pop(append(append([]uint64{0, id(128)}, v0), ^v0))
_, _ = v3, v4
var v5 Label = (Label(Itob(v4)) + Label("abc"))
_ = v5
return Narrow[Rights]((id(Label("a")).Size() % 256))
}

func f2[T comparable](v0 uint64, v1 string, v2 T) (T) {
if v3, v4 := seats[0]; v4 {
var (
v5 Amount = pick(v4, max(Amount(0b111111), id(Amount(0))), id(Amount(7)))
v6 = id(HasSuffix(id("a\x00"), id("b")))
v7 uint64
)
_, _, _ = v5, v6, v7
if need((uint256(^44 % 40 + 40) > id(uint256(^139 % 5 + 5))), (true || true)) {
Log(Encode(((need(uint256(0), (false || true)) >> 128) * (id(id(uint256(115792089237316195423570985008687907853269984665640564039457584007913129639935))) >> 128))))
seats[1] = pick((v5 >= v5), v3, id(Label("xyzw")).Size())
} else {
Log(Encode((Pair{min(v0, id(63)), ("ab" + "wxyz")[2:4], need(v6, (v4 || true))})))
Emit(Paid{((v0 >> 32) * (total >> 32)), true})
var v8 [2]Amount = [2]Amount{pick[Amount](alike((Row{P: id(Pair{}), L: id([3]uint64{}), W: id(uint256(7)), S: uint8(0)}), (Row{W: uint256(^209 % 27 + 27), S: uint8(0)})), odd(v5), min(id(Amount(63)), Amount(128)))}
_ = v8
}
} else {
_ = v3
{
v9 := id[uint64](0)
for v9 > 0 && false {
v9--
Log(Encode(((v4 && false) && (uint256(0b10) <= id(uint256(57896044618658097711785492504343953926634992332820282019728792003956564819968))))))
seats[(id(v9) % 3)] = max(id(v9), v0)
}
}
}
seats[2] = ((pick(true, v0, id(7)) >> 1) + (^id(18446744073709551615) >> 1))
return id(v2)
}

func f3(v0 []uint64) (Pair) {
note = "a"
return pick((uint256(0) > uint256(255)), (Tag{A: 63, C: true}), pick(false, (Pair{63, "a", false}), id((Pair{A: id(9223372036854775808), C: false}))))
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
total, note = 0, ""
delete(seats, 0)
delete(seats, 1)
delete(seats, 2)
seats[1] = (pick(v2, total.Must(), 0) / (pick(id(false), v1, v1) | 1))
Log(Encode(id((id(uint8(7)) & uint8(76)))))
if ((v0 >> (v0 % 64)) > 18446744073709551000) {
panic("end")
}
return pick[uint64](pick(v2, v2, id(false)), (v1 & id(0b10000000)), seats[2]), v2
}

//tealgo:clear
func Clear() bool { return true }
