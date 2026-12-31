//tealgo:app
package shrink

// Source that the optimizer rewrites the most, with failures left in place.

//tealgo:bare create NoOp
func Create() {}

// Small case numbers with gaps.
//
//tealgo:method
func Pick(x uint64) uint64 {
	switch x {
	case 4:
		return 40
	case 1:
		return 10
	case 2:
		return 20
	default:
		return 9
	}
}

// Constant positions become immediates, except for an empty slice.
//
//tealgo:method
func Cut(b bytes) {
	Log(Extract(b, 1, 3))
	Log(Extract(b, 1, 0))
	Log(Replace(b, 2, "zz"))
}

// A passed assertion is not repeated, but a later write makes it new.
//
//tealgo:method
func Guard(x, y uint64) {
	low := x
	Assert(low < y, "first")
	Log("first")
	Assert(low < y, "again")
	low *= 2
	Assert(low < y, "doubled")
	if y > 10 {
		Assert(low < y, "inside")
		Log(Itob(low))
	}
}

// Neither a value nor an assertion of one path holds where paths meet.
//
//tealgo:method
func Meet(x, y uint64, on bool) uint64 {
	v := x
	if on {
		v = x + 1
		Assert(x < 100, "on")
	} else {
		Assert(y < 100, "off")
	}
	Assert(x < 100, "x")
	Assert(y < 100, "y")
	Assert(v < y, "joined")
	Log(Itob(v))
	v *= 2
	if y > 10 {
		Assert(v < y, "later")
	}
	return v
}

func clamp(x, top uint64) uint64 {
	if x > top {
		return top
	}
	if x == 0 {
		Assert(top != 7, "clamp")
		return 1
	}
	return x
}

func reset(a, n uint64) uint64 {
	a = n * 2
	return a + n
}

func odd(x uint64) bool { return x%2 != 0 }

// Functions move into their callers.
//
//tealgo:method
func Helpers(x, top uint64) (uint64, bool, bool, bool) {
	Log(Itob(reset(x, top) + reset(top, x)))
	y := clamp(x, top)
	return y, odd(x), odd(y), odd(top - y)
}

// A constant and an operand of each path meet in a loop.
//
//tealgo:method
func Paths(n uint64, on bool) uint64 {
	step := 3
	sum := n
	for i := range 4 {
		if on == (i%2 == 0) {
			sum += step
		} else {
			step *= 2
			sum ^= step
		}
	}
	return sum
}

//tealgo:clear
func Clear() bool { return true }
