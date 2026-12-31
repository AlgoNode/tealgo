//tealgo:app global=2,0
package declarations

// State is a number type of its own. Clients see uint64.
type State uint64

const (
	Idle State = iota
	Open
	_
	Closed
)

const (
	kib = 1 << (10 * (iota + 1))
	mib
)

const (
	limit       = 5
	name        = "state"
	half  uint8 = (1<<8 - 1) / 2
	top         = ^uint16(0) >> 4
)

type Money uint128

type Job struct {
	State State
	Note  string
	Paid  Money
	Done  bool
	Who   address
	Marks [3]uint16
}

var current = Global[State]("s")
var count = Global[uint64]("n")

//tealgo:bare create NoOp
func Create() {}

//tealgo:readonly
func Constants() (uint64, uint64, uint8, uint16, State) { return kib, mib, half, top, Closed }

//tealgo:method
func Move(to State) (before, after State) {
	before = current.GetOr(Idle)
	switch to {
	case Open:
		if before != Idle {
			panic("not idle")
		}
	case Closed:
		if before != Open {
			panic("not open")
		}
	case Idle:
		return
	default:
		panic("no such state")
	}
	current = to
	count = count.GetOr(0) + 1
	after = to
	return
}

//tealgo:method call NoOp name=job readonly
func DoJob(note string, paid Money) (j Job, marks [4]uint8) {
	if len(note) == 0 {
		return
	}
	var seen, mark uint64
	var (
		limits = [4]uint64{limit}
		done   bool
	)
	for i := range limits {
		seen += limits[i]
	}
	mark = min(seen, uint64(len(note)))
	done = paid > Money(1<<70)
	return Job{State: State(seen), Note: note, Paid: paid, Done: done, Marks: [3]uint16{Narrow[uint16](mark)}}, [4]uint8{1, half}
}

func noted(x uint64) uint64 {
	Log(Itob(x))
	return x
}

//tealgo:readonly
func Least(a, b, c uint64) (uint64, uint64) {
	return min(noted(a), noted(b), noted(c)), max(noted(c), limit, noted(a))
}

//tealgo:readonly
func Wide(a, b uint256) (small, large uint256) {
	return min(a, b), max(a, b)
}

type Slot struct {
	N  uint64
	On bool
}

// Blank writes to arrays that start as zero.
//
//tealgo:readonly
func Blank(i, x uint64) (a [20]uint64, b [9]bool, c [6]Slot, d [5]uint16, e [1]uint8) {
	a[i] = x
	b[i%9] = x > 5
	c[i%6].N = x
	d = [5]uint16{7, top}
	d[i%5] = 9
	e[i/20] = 1
	return
}

// Close compares numbers without a fixed width and decimals.
//
//tealgo:readonly
func Close(a uint256, b uint64) (bytes, bytes, uint64) {
	p, q := Big(a), Big(b)
	rate := FromScaled[ufixed64x2](b)
	return Magnitude(min(p, q)), Magnitude(max(q, p, p)), Scaled(max(min(rate, 1.5), 0.25))
}

// Zero gives the zero value of each kind of type.
//
//tealgo:readonly
func Zero() {
	var a uint64
	var b bool
	var c bytes
	var d string
	var e address
	var f []uint64
	var g [2]Job
	var h biguint
	var i State
	Log(Itob(a) + Encode(b) + c + Encode(d) + AddressBytes(e) + Encode(f) + Encode(g) + Magnitude(h) + Itob(uint64(i)))
}

//tealgo:clear
func Clear() bool { return true }
