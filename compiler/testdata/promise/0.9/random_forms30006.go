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

func f0() (bool) {
v0 := pick(pick[bool](!false, (uint256(255) <= id(uint256(115792089237316195423570985008687907853269984665640564039457584007913129639_935))), pick(id(true), false, true)), append([]uint64{total, 128, 0x7}, ^total.Must()), []uint64{seats.GetOr((Narrow[uint64](id(uint128(1))) % 3), second), (id(18446744073709551615) & total.Must()), id(Label("xyzw")).Size()})
_ = v0
note.Set(need((note + "ab"), ((uint256(128) >= id(uint256('È'))) || true)))
var (
v1 string = (pick[string](false, string(`abc`), string(word)) + string(""))
v2 = id((Label("xyzw") + Label("a\x00")))
v3 uint64
)
_, _, _ = v1, v2, v3
return false
}

func f1(v0 Pair) (Row) {
v0 = (Pair{A: count(need([]uint64{id((^261 % 16 + 16))}, (id(true) || true))), B: (pick(true, "xyzw", id("\x00")) + "wxyz")[1:3], C: !id(false)})
for v1 := range 3 {
_ = v1
var v2 [3]uint64 = [size]uint64{1: last(append(append([]uint64{v1, second, 200}, v1), min(v1, large)))}
_ = v2
var v3 Pair
_ = v3
v4 := min(min(((id(uint256(115792089237316195423570985008687907853269984665640564039457584007913129639935)) | 57896044618658097711785492504343953926634992332820282019728792003956564819968) - (id(uint256(0)) >> 1)), (id(uint256(115792089237316195423570985008687907853269984665640564039457584007913129639935)) & id(uint256(0)))), max((id(uint256(0b1001000010100111001111110000010101111100000100010000010101101111111100011111110001110010010001100100111000000100011010110011111110001100101111000001100000001001110111011000100110000000100001011010000111000100011101011000001000101111001001111011111111000110)) &^ uint256(1)), (id(uint256(^268 % 41 + 41)) << (v1 % 200))))
_ = v4
}
Emit(Paid{Narrow[uint64]((uint128(340282366920938463463374607431768211455) % 1000)), (63 >= 9223372036854775808)})
return id((Row{P: v0, W: uint256(0x6d470f844eff5ee503579ed2484020e8fad8eadf872a3569ef7719f036410a0d)}))
}

func f2[T comparable](v0 uint128, v1 uint40, v2 T) (uint64) {
v1, v3 := min((id(uint40(^200 % 91 + 91)) & id(uint40(^244 % 54 + 54))), max(uint40(1099511627775), id(uint40(0b1101110110001100011110100101001100110010)))), id(last(append([]uint64{(^24 % 27 + 27)}, 7)))
_ = v3
{
v4 := id[uint64](3)
for v4 > 0 && f0() {
v4--
_ = (((id(Amount(^181 % 21 + 21)) &^ Amount(v3)) >> 32) * (pick(f0(), id(Amount(7)), id(Amount(63))) >> 32))
seats[0] = (max(1, v4) / (v3 | 1))
}
}
v5 := (Tag{A: v3, C: true})
_ = v5
Log(Encode((Pair{A: v3, C: pick(false, id(true), false)})))
return (^total & ^v3)
}

func f3(v0 uint8) () {
Log(Encode((odd(Amount(0)) << (need('È', (id(true) || true)) % 64))))
if f0() {
v1, v2 := Pop(id([]uint64{id(7)}))
_, _ = v1, v2
seats[1] = id(0)
v2 %= 5
}
var v3 bytes = (Join([]bytes{(id("b") + note.Must()), Itob(total)}, ("b" + "xyzw")) + note.Must())
_ = v3
Log(need(v3, (((Pair{B: note.Must(), C: true}) != (Pair{total.Must(), v3, id(true)})) || true)))
}

//tealgo:method
func Run(v0 uint64, v1 uint64, v2 bool) (uint64, bool) {
total, note = 0, ""
delete(seats, 0)
delete(seats, 1)
delete(seats, 2)
_ = ((^id(uint40(0o200)) >> 20) * (pick(id(v2), ^uint40(uint40(7)), uint40(^125 % 14 + 14)) >> 20))
Emit(Paid{(v1 >> (v1 % 64)), HasPrefix(id(string("a")), string("a"))})
if (v0 > 18446744073709551000) {
Trap()
}
v2, v3 := HasPrefix(note, id("xyzw")), id(string("ab"))
_ = v3
return total, true
}

//tealgo:clear
func Clear() bool { return true }
