//tealgo:app extra=2
package growing

type Tag struct {
	ID uint64
	On bool
}

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Lend() {}

//tealgo:method
func Halve(x uint64) uint64 {
	n := 0
	for x > 1 {
		x /= 2
		n++
	}
	return n
}

// The bound is read again before each turn.
//
//tealgo:method
func Meet(n uint64) (uint64, uint64) {
	laps := 0
	for i := 0; i < n; i++ {
		n--
		if i%3 == 1 {
			continue
		}
		laps += i
	}
	return n, laps
}

// The range is fixed before the first turn.
//
//tealgo:method
func Squares(n uint64) []uint64 {
	xs := []uint64{}
	for i := range n {
		n = 0
		xs = append(xs, i*i)
	}
	return xs
}

//tealgo:method
func Collatz(x, most uint64) uint64 {
	n := 0
	for {
		if x == 1 {
			break
		}
		Assert(n < most, "too long")
		n++
		if x%2 == 0 {
			x /= 2
			continue
		}
		x = 3*x + 1
	}
	return n
}

// The program enforces the bound that the manifest shows.
//
//tealgo:method
func Total(xs []uint64) uint64 {
	Assert(len(xs) <= 10, "ten at most")
	sum := 0
	for _, x := range xs {
		sum += x
	}
	return sum
}

// The loop reads the array as it was before, although it changes the last
// element in each turn.
//
//tealgo:method
func Twice(xs []uint64) []uint64 {
	for i, x := range xs {
		xs[len(xs)-1-i] = 2 * x
		xs = append(xs, x)
	}
	return xs
}

//tealgo:method
func Letters(xs []string) (uint64, bytes) {
	n, all := 0, ""
	for i, text := range xs {
		n += i * len(text)
		all += StringBytes(text)
	}
	return n, all
}

//tealgo:method
func Count(xs []bool) uint64 {
	n := 0
	for i, on := range xs {
		if on {
			n = n + i + 1
		}
	}
	return n
}

// Each byte of ops is one step on the array.
//
//tealgo:method
func Words(ops bytes, xs []uint64) ([]uint64, uint64) {
	sum := 0
	for i := range len(ops) {
		op := ByteAt(ops, i)
		switch op / 64 {
		case 0:
			xs = append(xs, op)
		case 1:
			rest, last := Pop(xs)
			xs = rest
			sum += last
		case 2:
			xs = append(xs, xs...)
		default:
			xs = append(xs, i, sum)
		}
	}
	return xs, sum
}

//tealgo:method
func Flags(ops bytes, xs []bool) ([]bool, uint64) {
	sum := 0
	for i := range len(ops) {
		op := ByteAt(ops, i)
		switch op / 64 {
		case 0:
			xs = append(xs, op%2 == 1)
		case 1:
			rest, last := Pop(xs)
			xs = rest
			if last {
				sum++
			}
		case 2:
			xs = append(xs, xs...)
		default:
			xs = append(xs, true, i%2 == 0)
		}
	}
	return xs, sum
}

//tealgo:method
func Texts(ops bytes, xs []string) ([]string, bytes) {
	sum := ""
	for i := range len(ops) {
		op := ByteAt(ops, i)
		switch op / 64 {
		case 0:
			xs = append(xs, AsString(Extract(ops, 0, op%(i+1))))
		case 1:
			rest, last := Pop(xs)
			xs = rest
			sum += StringBytes(last)
		case 2:
			xs = append(xs, xs...)
		default:
			xs = append(xs, AsString(sum), AsString("b"))
		}
	}
	return xs, sum
}

//tealgo:method
func Tags(ops bytes, xs []Tag) ([]Tag, uint64) {
	sum := 0
	for i := range len(ops) {
		op := ByteAt(ops, i)
		switch op / 64 {
		case 0:
			xs = append(xs, Tag{ID: op, On: i%2 == 0})
		case 1:
			rest, last := Pop(xs)
			xs = rest
			if last.On {
				sum += last.ID
			}
		case 2:
			xs = append(xs, xs...)
		default:
			xs = append(xs, Tag{ID: i, On: true}, Tag{ID: sum, On: false})
		}
	}
	return xs, sum
}

// An array of n numbers. No value holds more than 511.
//
//tealgo:method
func Many(n uint64) (uint64, uint64) {
	xs := []uint64{1, 2, 3, 4}
	for len(xs) < 256 {
		xs = append(xs, xs...)
	}
	rest := xs
	for len(rest) > n-256 {
		smaller, _ := Pop(rest)
		rest = smaller
	}
	xs = append(xs, rest...)
	return len(xs), xs[n-1]
}

// One string of n bytes. The array adds six.
//
//tealgo:method
func Wide(n uint64) uint64 {
	return len(Encode(append([]string{}, AsString(ZeroBytes(n)))))
}

// As many flags as fit, and then more.
//
//tealgo:method
func Full(more uint64) uint64 {
	xs := Decode[[]bool]("\x7f\xe8" + ZeroBytes(4093))
	for range more {
		xs = append(xs, true)
	}
	return len(xs)
}

func say(n uint64) uint64 {
	Log(Itob(n))
	return n
}

func same(xs []uint64) []uint64 {
	Log("array")
	return xs
}

// Operands run from left to right before the array changes.
//
//tealgo:method
func Order(n uint64) uint64 {
	xs := append(same([]uint64{}), say(1), say(n/say(n)))
	for i := 0; i < say(len(xs)); i++ {
		xs, _ = Pop(xs)
	}
	return len(xs)
}

//tealgo:method
func Spin() {
	for {
	}
}

//tealgo:clear
func Clear() bool { return true }
