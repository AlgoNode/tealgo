// Package later uses the forms of Go that were added last to TealGo 0.9. Everything in
// it means the same in Go, so the tests run this text as Go, once with every
// pair of small numbers, and compare the logs. A failed call is a panic.
//
//tealgo:app extra=3
package later

type Num uint64

type Leg struct {
	N, M uint64
}

//tealgo:create name=set_up
func Create() {}

//tealgo:method
func Lend() {}

// seen shows when and how often its argument is evaluated.
func seen(n uint64) uint64 {
	Log(Itob(n))
	return n
}

func note(n uint64) { Log(Itob(n)) }

func (p *Leg) Grow() { p.N = p.N*2 + 1 }

func leg(n uint64) Leg { return Leg{seen(n), n + 1} }

// Receivers without a name.
func (Num) Unit() uint64            { return 7 }
func (_ Num) Twice(n uint64) uint64 { return 2 * n }
func (Leg) Sum(_, b uint64) uint64  { return b + 1 }
func (*Leg) Idle()                  { Log("idle") }
func (_ *Leg) Give(n uint64) uint64 { return n + 3 }

//tealgo:method
func Receivers(i, j uint64) {
	Log(Itob(Num(seen(i)).Unit() + Num(i).Twice(seen(j)) + leg(i).Sum(seen(j), 5)))
	p := Leg{i, j}
	p.Idle()
	p.N = p.Give(p.M)
	rows := [3]Leg{}
	rows[seen(i)].Idle()
	rows[i].M = rows[j].Give(seen(9))
	Log(Itob(p.N))
	Log(Itob(p.M))
	Log(Itob(rows[i].M))
}

//tealgo:method
func First(i, j uint64) {
	if note(11); i > 1 {
		Log("one")
	} else if note(12); j == 2 {
		Log("two")
	} else if x := i + j; x > 3 {
		Log("three")
	} else if p := leg(x); p.N == 0 {
		Log("four")
	}
	p := Leg{i, j}
	switch p.Grow(); p.N {
	case 1, 2:
		Log("small")
	default:
		Log("large")
	}
	switch note(13); {
	case i < j:
		Log("less")
	}
}

//tealgo:method
func Ranges(i, j uint64) {
	xs := []uint64{i, j, 3}
	for _, _ = range xs {
		note(i)
	}
	for _, _ = range [2]uint64{seen(i), seen(j)} {
		note(j)
	}
	for _, _ = range bytes("abc") {
		if j > 2 {
			break
		}
		note(1)
	}
}

const closed = "clo" + "sed"

//tealgo:method
func Reasons(i, j uint64) {
	Assert(seen(i) != 2, "the account "+"is "+closed)
	if j == 3 {
		panic("the round " + closed)
	}
	note(j)
}

//tealgo:method
func Bounds(i, j uint64) {
	n := uint64(0)
	for range 0x3 {
		note(n + i)
		n++
	}
	for range 0b10 {
		note(j)
	}
	for k := uint64(0); k < 0o2; k++ {
		note(k)
	}
	for k := range uint64(0x1) {
		note(k + j)
	}
	for k := range uint64(2) {
		note(k + j)
	}
}

//tealgo:method
func Slices(i, j uint64) {
	s := string([]byte("ab")) + string(bytes("cd"))
	Log([]byte(s))
	b := []byte(s)
	Log(b[i : i+1])
	x, y := uint64(b[seen(j)]), uint64([]byte(s)[i])
	Log(Itob(x*1000 + y))
	for _, c := range []byte(s)[1:] {
		note(uint64(c))
	}
	note(uint64(len([]byte(s)) + len(([]byte)("ab"))))
}

const few Num = 3
const some uint8 = 2

func count[T uint64 | Num](n T) (all T) {
	for i := range n {
		all += i
	}
	return
}

//tealgo:method
func Widths(i, j uint64) {
	n := Narrow[uint8](250 + i)
	last := uint8(0)
	for k := range n {
		last = k
	}
	note(uint64(last))
	for k := range Num(seen(j)) {
		note(k.Twice(uint64(k)))
	}
	for k := range few {
		note(k.Twice(i))
	}
	for k := range some {
		note(uint64(k + n))
	}
	for range Narrow[uint16](j) {
		note(i)
	}
	for _, c := range [2]uint32{Narrow[uint32](i), 1} {
		for k := range c {
			note(uint64(k))
		}
	}
	note(count(j) + uint64(count(Num(i))))
}

type Flag bool

func who(n uint64) (a address) {
	if n == 1 {
		return Address("TRCEY5UZGTATGTF5K3U42IMDT467D4EHV7S5MYJBMLMYARYJOZFATORMUM")
	} else if n == 2 {
		return Address("BNFIREKGRXEHCFOEQLTX3PU5SUCMRKDU7WHNBGZA4SXPW42OAHZBP7BPHY")
	}
	return
}

//tealgo:method
func Switches(i, j uint64) {
	switch seen(i) > 1 {
	case false:
		note(1)
	case seen(j) == 2:
		note(2)
	default:
		note(3)
	}
	switch seen(i) {
	default:
		note(4)
	case seen(j), seen(j + 1):
		note(5)
	case 3:
		note(6)
	case i + j, 0:
		note(7)
	}
	switch Flag(j > 1) {
	case i == 2:
		note(8)
	case true:
		note(9)
	}
	switch a := who(i); a {
	case who(j):
		note(10)
	case Zero():
		note(11)
	}
	x := Leg{i, 1}
	switch x.N {
	case x.Give(j):
		note(12)
	case x.N:
		note(13)
	}
	s := string(Itob(i))
	switch {
	case s == "":
		note(14)
	}
	switch s + "a" {
	case string(Itob(j)) + "a":
		note(15)
		if i > 1 {
			break
		}
		note(16)
	case closed + "", "a" + "b", "ab" + "c":
		note(17)
	}
	for range 2 {
		switch j {
		case i:
			continue
		case i * 2, 7:
			return
		}
		note(18)
	}
}

func find(xs [4]uint64, n uint64) (at uint64) {
	for at = 0; at < 4; at++ {
		if xs[at] == n {
			return
		}
	}
	return
}

//tealgo:method
func Outer(i, j uint64) {
	k := i
	for k = 1; k < i; k++ {
		note(k)
	}
	note(k)
	for k = k + 1; k < 9; k += 3 {
		if k == j*2 {
			continue
		} else if k == j*3 {
			break
		}
		note(k)
	}
	note(k)
	for j = 5; j < 3; j++ {
		note(99)
	}
	note(j)
	var n Num
	for n = Num(i); n < 5; n += 2 {
	}
	note(n.Twice(uint64(n)))
	for i = 0; i < 2; i++ {
		for k = i; k < 2; k++ {
			note(10*i + k)
		}
	}
	note(i + find([4]uint64{4, 3, 2, 1}, k))
}

func both(n uint64) (uint64, uint64) { return seen(n), seen(n + 1) }
func mixed(n uint64) (a Num, on bool, l Leg) {
	return Num(n), n > 1, leg(n)
}
func minus(a, b uint64) uint64 {
	Assert(a <= b || a > 6, "order")
	return b*10 - a
}
func three(a Num, on bool, l Leg) uint64 {
	if on {
		return uint64(a) + l.M
	}
	return l.N
}
func either[T Num | uint64](a, b T) T {
	if a > 2 {
		return a
	}
	return b
}
func second[A, B, C any](a A, b B, c C) C        { return c }
func (l Leg) Times(a, b uint64) (uint64, uint64) { return l.N * a, l.M * b }
func (l *Leg) Take() (uint64, uint64)            { l.N++; return l.N, l.M }

//tealgo:method
func Results(i, j uint64) {
	note(minus(both(i)))
	note(three(mixed(j)))
	note(either(both(j)))
	note(either[uint64]((both(i))))
	note(second(mixed(i)).M)
	p := Leg{i, j + 9}
	note(minus(p.Times(both(j))))
	note(minus(p.Take()))
	note(p.N)
	if minus(both(i)) > 15 {
		note(minus(minusTwo(both(j))))
	}
}
func minusTwo(a, b uint64) (uint64, uint64) { return b - a, a + b }

//tealgo:method
func Places(i, j uint64) {
	a := [5]uint64{3: seen(i), 1: seen(j), seen(7)}
	for _, x := range a {
		note(x)
	}
	b := [...]Leg{2: leg(i), 0: {j, 8}}
	for _, l := range b {
		note(l.N + l.M)
	}
	c := []string{1: string(Itob(j)), 0: "a", 3: closed}
	for _, s := range c {
		Log(bytes(s))
	}
	d := [3]bool{2: i > j, 0: j > i, 1: i == j}
	for _, on := range d {
		if on {
			note(1)
		} else {
			note(0)
		}
	}
	const last = 2
	note([3]uint64{last: i, 0: j}[seen(j)])
}

type Gate bool

const (
	wide       = 1<<100 > 1<<99
	small      = small8 <= 3 && !(small8 == 4)
	same       = "a"+"b" == "ab"
	other      = closed != "x" || wide
	shut  Gate = !wide || 2 > 3
	gated      = shut || true
	both1      = gated == shut
)

const small8 uint8 = 3

//tealgo:method
func Truths(i, j uint64) {
	const near = iota == 0
	for k, on := range [...]bool{wide, small, same, other, bool(shut), bool(gated), both1, near, i > j == wide} {
		if on {
			note(uint64(k))
		}
	}
	if small && i > 1 {
		note(100)
	}
	switch i > j {
	case wide:
		note(101)
	case both1:
		note(102)
	}
}

func least[T Num | uint8](a, b T) T { return min(a, b) }

//tealgo:method
func Nests(i, j uint64) {
	low, n := Narrow[uint8](i&255), Num(j)
	note(uint64(min(1+2, min(1, 2), low)))
	note(uint64(max(low, min(300, max(2, 1+1)))))
	note(uint64(min(max(1, 3), n)))
	note(uint64(low/2 + min(1, 2)))
	note(uint64(max(4, 5) + n))
	note(uint64(least(max(1, 2), low)))
	var k Num = max(2, min(7, 9))
	if n > min(2, 3) {
		note(uint64(k + n))
	}
	note(min(1, max(2, 3), i))
	note(least(k, min(5, 6)).Twice(1))
}

func ends[T any](xs []T) (T, T, uint64)   { return xs[0], xs[len(xs)-1], uint64(len(xs)) }
func couple[T any](x, y T) []T            { return []T{x, y, x} }
func apart[T any](x T) []T                { return []T{4: x, 1: x} }
func nest[T any](x T) [][]T               { return [][]T{{x}, {}, []T{x, x}} }
func inner[T any](xs [][]T, i uint64) []T { return xs[i] }
func middle[T any](xs []T) []T            { return xs[1:3] }
func sliced[T any](xs [4]T) []T           { return xs[:] }
func amount[T uint64 | byte](xs []T) (n uint64) {
	var none []T
	for i, x := range xs {
		n += uint64(x) * uint64(i+1)
	}
	return n + uint64(len(none)) + uint64(len([]T{}))
}

//tealgo:method
func Lists(i, j uint64) {
	data := Itob(i*256 + j)
	first, last, n := ends(data)
	note(uint64(first))
	note(uint64(last))
	note(n)
	Log(couple(data[6], last))
	Log(couple[byte](7, 'a'))
	Log(apart(last))
	Log(inner(nest(last), i))
	Log(middle(data[4:]))
	Log(sliced([4]byte{1, last, 3}))
	note(amount(data))
	note(amount([]uint8{Narrow[uint8](i), 9}))
	for _, x := range couple(i, j) {
		note(x)
	}
	Log(middle(couple(last, data[6])))
}

//tealgo:clear
func Clear() bool { return true }
