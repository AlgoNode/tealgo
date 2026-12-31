// Package pieces cuts, searches and joins what slices.go does not.
//
//tealgo:app extra=1
package pieces

type Pair struct {
	On bool
	N  uint16
}

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

func seen(n uint64) uint64 {
	Log(Itob(n))
	return n
}

// Order logs each operand when it is evaluated.
//
//tealgo:method
func Order(b bytes, i, j uint64) bytes { return Extract(b, seen(0), 9)[seen(i):seen(j)] }

// Fixed has constant bounds on both sides of what one instruction can hold.
//
//tealgo:method
func Fixed(b bytes) {
	Log(b[:0] + b[0:0] + b[4:4] + b[3:])
	Log(b[1:3] + b[:2])
	if len(b) > 200 {
		Log(b[250:257] + b[255:] + b[254:300])
		Log(b[256:] + b[256:260])
		Log(Itob(len(b[1:256])*1000 + len(b[0:256])))
	}
	Log(Group(txn.GroupIndex).ApplicationArgs[1][:2] + txn.ApplicationArgs[1][2:4] + "constant"[2:5])
	end := len(b)
	Log(b[5:end])
	Log(Itob(len(b[:]) + len(b[0:end])))
}

//tealgo:method
func Reversed(b bytes, on bool) bytes {
	if on {
		return b[3:2]
	}
	return b[2:3]
}

//tealgo:method
func Some(xs []uint64, i, j uint64) []uint64 { return xs[i:j] }

//tealgo:method
func Pairs(xs [4]Pair, i uint64) ([]Pair, []Pair, []Pair) { return xs[i:], xs[:i], xs[1:3] }

//tealgo:method
func Key(k [32]byte, i uint64) bytes { return k[i:] + k[2:4] }

// Other joins every other kind of list and calls the shared routines twice.
//
//tealgo:method
func Other(a, b bytes) (bytes, string, bytes, bool) {
	two := Join([2]bytes{a, b}, "--")
	none := Join([]string{}, AsString("x"))
	return two, none, Join([]bytes{a}, b), HasPrefix(a, b) != HasPrefix(b, a) || HasSuffix(a, b) != HasSuffix(b, a) || Contains(a, b) != Contains(b, a)
}

//tealgo:method
func Large(n uint64) uint64 { return len(Join([]bytes{"a", "b", "cd"}, ZeroBytes(n))) }

// wide holds the most texts that a value can have: 1,024 empty ones.
var wide = Box[[1024]bytes]("wide")

//tealgo:method
func Fill() {
	EnsureBudget(40_000, GroupCredit)
	b := ""
	for i := range 1024 {
		b += Itob(2048 + 2*i)[6:]
	}
	BoxPut("wide", b+ZeroBytes(2048))
}

// Ahead gives the calls behind it a budget.
//
//tealgo:method
func Ahead(units uint64) { EnsureBudget(units, GroupCredit) }

//tealgo:method
func Widest(sep bytes) uint64 { return len(Join(wide, sep)) }

// Search looks for a byte at the end of n others.
//
//tealgo:method
func Search(n uint64, last bool) bool {
	b := ZeroBytes(n)
	if last {
		b = "x" + b
	}
	return Contains(b, "x")
}

//tealgo:clear
func Clear() bool { return true }
