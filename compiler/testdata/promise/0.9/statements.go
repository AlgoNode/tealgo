// Package statements uses the everyday forms of Go statements. The test has
// the same functions in Go and compares what they return and log.
//
//tealgo:app extra=1
package statements

type Row struct {
	Amount uint64
	On     bool
	Marks  [3]uint64
}

//tealgo:bare create NoOp
func Create() {}

// at shows how often and when its argument is evaluated.
func at(n uint64) uint64 {
	Log(Itob(n))
	return n
}

// Words applies one operator to two words. The default stands in the middle.
//
//tealgo:method
func Words(op, x, y uint64) uint64 {
	switch op {
	case 0:
		x += y
	case 1:
		x -= y
	case 2:
		x *= y
	case 3:
		x /= y
	case 4:
		x %= y
	default:
		x = x&^y ^ y&^x
	case 5:
		x &= y
	case 6:
		x |= y
	case 7:
		x ^= y
	case 8:
		x <<= y
	case 9:
		x >>= y
	case 10:
		x &^= y
	case 11:
		x++
	case 12:
		x--
	}
	return x
}

// Places changes fields and elements of its own copies. Every index runs once.
//
//tealgo:method
func Places(rows [2]Row, i, j, x uint64) ([2]Row, []uint64) {
	xs := []uint64{1, 2, 3, 4}
	rows[at(i)].Marks[at(j)] += at(x)
	rows[i].Marks[j]--
	rows[1].Amount *= x
	xs[at(i)+at(j)] <<= at(2)
	xs[i]++
	if rows[i].Amount += 5; rows[i].Amount > x {
		rows[i].On = true
	}
	return rows, xs
}

// Text joins bytes, strings and large integers.
//
//tealgo:method
func Text(a bytes, b string, n uint64) (bytes, string, uint512) {
	a += "-"
	a += a
	b += AsString("+")
	b += b
	m, l := Big(n), Legacy(n)
	m *= m
	m += Big(7)
	m %= Big(1_000)
	l += l
	l /= Legacy(3)
	m += BigBytes(Magnitude(l))
	return a, b, Narrow[uint512](m)
}

func digit(n uint64) (uint64, bool) { return n % 10, n > 9 }

// Grade takes the first case that holds and evaluates no later one.
//
//tealgo:method
func Grade(x, y uint64) uint64 {
	if d, more := digit(x); more && d == y {
		return 100 + d
	} else if y == 77 {
		return 7
	} else if rest := x / 10; rest > 50 {
		x -= rest
	} else {
		x += rest
	}
	switch {
	case at(x) > 90, at(y) == 3:
		return 1
	default:
		y = 9
	case at(x) > at(50):
		if y > 5 {
			break
		}
		return 2
	case x == 0:
		y = 4
	}
	switch last := x % 8; last {
	case 0, 2, 4:
		y += 10
	case 6:
		if y > 9 {
			break
		}
		y += 20
	case 7, 1:
		return 1_000 + y
	}
	switch at(x) {
	}
	return y
}

// Kind has cases with several values, of numbers and of bytes.
//
//tealgo:method
func Kind(x uint64, role bytes) (y uint64) {
	switch x {
	case 1, 70, 300:
		y = 5
	case 0, 9:
		Trap()
	default:
		y = 7
	case 8, 1 << 40, 18446744073709551615:
		return 100
	}
	Log("admin" + "guard")
	switch role {
	case "admin", "guard":
		y += 10
	case "", "adm":
		y += 20
	}
	for i := range 6 {
		switch i {
		case 1, 5:
			continue
		case 2, 4:
			y *= 3
		}
	}
	return y
}

func below(x, limit uint64) (uint64, bool) {
	Log(Itob(x) + Itob(limit))
	return limit - x%limit, x < limit
}

func short(note bytes) (bytes, bool) { return note + "!", len(note) < 3 }

// Steps declares the names of an if in each else if again, with other types.
//
//tealgo:method
func Steps(x, y uint64, note bytes) (bytes, uint64) {
	if v, ok := below(x, 5); ok {
		return "a", v
	} else if v, ok := below(y, v+2); ok {
		return "b", v
	} else if v, ok := short(note); ok {
		return v, 1
	} else if x == y {
		return v + "=", uint64(len(v))
	} else if v, w := len(v), v; v > 7 {
		if u := v + 1; u > 12 {
			return w, u
		} else if u := u * 2; u > 20 {
			return w + "?", u
		} else {
			w += "c"
			return w, u + 100
		}
	} else {
		Assert(!ok)
		return w, v
	}
}

// Primes counts the primes below n and stops behind one of them.
//
//tealgo:method
func Primes(n, stop uint64) (uint64, uint64) {
	Assert(n <= 24)
	found, last := 0, 0
next:
	for i := range n {
		if i < 2 {
			continue
		}
		for j := range i {
			switch {
			case j < 2:
				continue
			case j*j > i:
				break // of the switch: the loop goes on
			case i%j == 0:
				continue next
			}
		}
		found++
		if last = i; i >= stop {
			break next
		}
	}
	return found, last
}

// Maze leaves loops and a switch by name, forwards and backwards.
//
//tealgo:method
func Maze(x, y uint64) uint64 {
	trace := 1
	Assert(x < 8 && y < 8)
outer:
	for x < 8 {
		x++
	inner:
		for i := 0; i < y+2; i++ {
			trace = (trace*7 + i) % 1_000_003
		pick:
			switch (trace + i) % 6 {
			case 0:
				break
			case 1:
				continue
			case 2, 3:
				for j := range 3 {
					trace += j
					if trace%5 == 0 {
						break pick
					}
					if trace%7 == 0 {
						continue inner
					}
					if trace%11 == 0 {
						continue outer
					}
				}
				trace ^= 1
			case 4:
				if trace%4 == 1 {
					break inner
				}
			default:
				if trace%9 == 2 {
					break outer
				}
			}
			trace += 3
		}
		trace += x
	}
	return trace
}

// Lend only adds its budget to the group.
//
//tealgo:method
func Lend() {}

//tealgo:bare call OptIn
func Join() {}

//tealgo:clear
func Clear() bool {
	n := 0
out:
	for i := range 3 {
		for {
			if n++; n > 5 {
				break out
			}
			if n%2 == i {
				continue out
			}
		}
	}
	return n == 6
}
