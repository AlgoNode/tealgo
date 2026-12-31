// Package everyday uses the forms of everyday Go that came last: arithmetic on
// every width, == by value, short literals, loops over bytes and assignments to
// several elements. The test does the same with Go.
//
//tealgo:app extra=3
package everyday

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Lend() {}

// seen shows how often and when its argument is evaluated.
func seen(n uint64) uint64 {
	Log(Itob(n))
	return n
}

func seen8(n uint8) uint8 {
	Log(Encode(n))
	return n
}

//tealgo:method
func Math8(op uint64, x, y uint8, by uint64) uint8 {
	switch op {
	case 0:
		return x + y
	case 1:
		return x - y
	case 2:
		return x * y
	case 3:
		return x / y
	case 4:
		return x % y
	case 5:
		return x & y
	case 6:
		return x | y
	case 7:
		return x ^ y
	case 8:
		return x &^ y
	case 9:
		return ^x
	case 10:
		return x << by
	case 11:
		return x >> by
	case 12:
		x += y
	case 13:
		x -= y
	case 14:
		x *= y
	case 15:
		x++
	case 16:
		x--
	case 17:
		x <<= 3
	case 18:
		x >>= 3
	case 19:
		x = x%16*15 + 15 - x/17
	default:
		x = 200 - x + (1+2*3)*y
	}
	return x
}

//tealgo:method
func Math32(op uint64, x, y uint32, by uint64) uint32 {
	switch op {
	case 0:
		return x + y
	case 1:
		return x - y
	case 2:
		return x * y
	case 3:
		return x / y
	case 4:
		return x % y
	case 5:
		return x & y
	case 6:
		return x | y
	case 7:
		return x ^ y
	case 8:
		return x &^ y
	case 9:
		return ^x
	case 10:
		return x << by
	case 11:
		return x >> by
	case 12:
		x += y
	case 13:
		x -= y
	case 14:
		x *= y
	case 15:
		x++
	case 16:
		x--
	case 17:
		x <<= 3
	case 18:
		x >>= 3
	case 19:
		x = x%16*15 + 15 - x/17
	default:
		x = 200 - x + (1+2*3)*y
	}
	return x
}

//tealgo:method
func Math56(op uint64, x, y uint56, by uint64) uint56 {
	switch op {
	case 0:
		return x + y
	case 1:
		return x - y
	case 2:
		return x * y
	case 3:
		return x / y
	case 4:
		return x % y
	case 5:
		return x & y
	case 6:
		return x | y
	case 7:
		return x ^ y
	case 8:
		return x &^ y
	case 9:
		return ^x
	case 10:
		return x << by
	case 11:
		return x >> by
	case 12:
		x += y
	case 13:
		x -= y
	case 14:
		x *= y
	case 15:
		x++
	case 16:
		x--
	case 17:
		x <<= 3
	case 18:
		x >>= 3
	case 19:
		x = x%16*15 + 15 - x/17
	default:
		x = 200 - x + (1+2*3)*y
	}
	return x
}

//tealgo:method
func Math64(op uint64, x, y uint64, by uint64) uint64 {
	switch op {
	case 0:
		return x + y
	case 1:
		return x - y
	case 2:
		return x * y
	case 3:
		return x / y
	case 4:
		return x % y
	case 5:
		return x & y
	case 6:
		return x | y
	case 7:
		return x ^ y
	case 8:
		return x &^ y
	case 9:
		return ^x
	case 10:
		return x << by
	case 11:
		return x >> by
	case 12:
		x += y
	case 13:
		x -= y
	case 14:
		x *= y
	case 15:
		x++
	case 16:
		x--
	case 17:
		x <<= 3
	case 18:
		x >>= 3
	case 19:
		x = x%16*15 + 15 - x/17
	default:
		x = 200 - x + (1+2*3)*y
	}
	return x
}

//tealgo:method
func Math128(op uint64, x, y uint128, by uint64) uint128 {
	switch op {
	case 0:
		return x + y
	case 1:
		return x - y
	case 2:
		return x * y
	case 3:
		return x / y
	case 4:
		return x % y
	case 5:
		return x & y
	case 6:
		return x | y
	case 7:
		return x ^ y
	case 8:
		return x &^ y
	case 9:
		return ^x
	case 10:
		return x << by
	case 11:
		return x >> by
	case 12:
		x += y
	case 13:
		x -= y
	case 14:
		x *= y
	case 15:
		x++
	case 16:
		x--
	case 17:
		x <<= 3
	case 18:
		x >>= 3
	case 19:
		x = x%16*15 + 15 - x/17
	default:
		x = 200 - x + (1+2*3)*y
	}
	return x
}

//tealgo:method
func Math512(op uint64, x, y uint512, by uint64) uint512 {
	switch op {
	case 0:
		return x + y
	case 1:
		return x - y
	case 2:
		return x * y
	case 3:
		return x / y
	case 4:
		return x % y
	case 5:
		return x & y
	case 6:
		return x | y
	case 7:
		return x ^ y
	case 8:
		return x &^ y
	case 9:
		return ^x
	case 10:
		return x << by
	case 11:
		return x >> by
	case 12:
		x += y
	case 13:
		x -= y
	case 14:
		x *= y
	case 15:
		x++
	case 16:
		x--
	case 17:
		x <<= 3
	case 18:
		x >>= 3
	case 19:
		x = x%16*15 + 15 - x/17
	default:
		x = 200 - x + (1+2*3)*y
	}
	return x
}

// Count is a number type with a name.
type Count uint32

type Tally struct {
	Small uint8
	List  [3]uint16
	Wide  uint128
	Named Count
}

var tallies = BoxMap[uint64, Tally]("t")

// Pieces calculates with fields, elements and parts of a box. Every index is
// evaluated once, and a part is read before what stands on the right.
//
//tealgo:method
func Pieces(t Tally, i, n uint64, by uint8) Tally {
	t.Small += seen8(by)
	t.List[seen(i)] *= uint16(by)
	t.List[seen(i+1)%3]++
	t.Wide -= uint128(3)
	t.Named = t.Named*2 + 1
	tallies[n] = t
	tallies.Part(seen(n)).List[seen(i)]--
	tallies.Part(n).Wide += t.Wide
	tallies.Part(n).Named /= 3
	return tallies[n]
}

// Order shows that the left operand comes first, also in front of constants.
//
//tealgo:method
func Order(x, y uint8) (uint8, bool) {
	return seen8(x)/3 + (1+1)*seen8(y)%7, 1+2 < seen8(x) && seen8(y) >= 2*8
}

// Key is an array with a name. Clients see byte[4].
type Key [4]byte

type Leg struct {
	Shares uint16
	Open   bool
}

type Entry struct {
	Key  Key
	Legs [2]Leg
	Text string
	Last bool
}

//tealgo:method
func Compare(p, q Entry, kind string) (uint64, bool, bool) {
	switch kind {
	case "key":
		return 1, p.Key == q.Key, p.Key != Key{1, 2, 3, 4}
	case "legs", "leg":
		return 2, p.Legs == q.Legs, p.Legs[1] != q.Legs[1]
	case "":
		return 3, p.Text == "a", "b" != q.Text
	}
	return 4, p == q, p != q
}

// Rotate writes to several places at once. The indexes come first, then the
// values, then the writes from left to right.
//
//tealgo:method
func Rotate(xs []uint64, e Entry, i, j uint64) ([]uint64, Entry) {
	xs[seen(i)], xs[seen(j)] = seen(xs[j]), xs[i]
	e.Legs[0], e.Legs[1] = e.Legs[1], e.Legs[0]
	e.Key[0], e.Key[i], e.Last = e.Key[i], e.Key[0], e.Legs[0].Open
	table := [...]Leg{{1, true}, {Shares: uint16(e.Key[j])}}
	e.Legs[i%2].Open, e.Legs[j%2].Shares = table[j%2].Open, e.Legs[i%2].Shares
	e.Text += "!"
	e.Key[i%2+2], e.Key[j%2+2] = 5, 6
	j, xs[j] = xs[i], j
	return append(xs, j), e
}

// Digits gives the number that a text shows.
//
//tealgo:method
func Digits(text bytes) (n uint64) {
	for i, c := range text {
		if c == ' ' {
			continue
		}
		Assert(c >= '0' && c <= '9' && (i > 0 || c != '0'), "digits")
		n = n*10 + uint64(c-'0')
	}
	return n
}

// Size is the length of several arrays.
const Size = 4

type Role string
type Owner address
type Flag bool
type Data bytes
type Block = [2*Size + 1]byte

type Pair struct {
	Who Role
	On  Flag
}

type Duo Pair

const Admin Role = "admin"

var roles = BoxMap[Role, Duo]("r")

func (r Role) Long() Flag { return len(r) > Size }

// Names uses types over text, truth, bytes and an address, a second name, and
// constants of a function. Clients see what stands behind the names.
//
//tealgo:method
func Names(r Role, f Flag, d Data, b Block, o Owner, k uint8) (Duo, Data, [Size]uint8, Flag) {
	const (
		first = iota
		second
		last = 2 * Size
	)
	roles[r] = Duo{r + "!", f || r == Admin}
	duo := roles[r]
	for range second + 2 {
		duo.On = !duo.On || k > 200
	}
	var part [Size]uint8 = [Size]byte{b[first], b[last], k}
	part[Size-1] = d[uint64(k%2)]
	if b[second] > k {
		part[second] = b[second] - k
	}
	return duo, d[second:] + Data(Itob(len(d))), part, r.Long() && o != Owner(txn.Sender)
}

//tealgo:clear
func Clear() bool { return true }
