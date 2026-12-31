//tealgo:app
package grow

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Halve(x uint64) uint64 {
	n := 0
	for x > 1 {
		x /= 2
		n++
	}
	return n
}

//tealgo:method
func Meet(n uint64) uint64 {
	for i := 0; i < n; i++ {
		n--
	}
	return n
}

//tealgo:method
func Rotate(xs []uint64) []uint64 {
	out := []uint64{}
	for _, x := range xs {
		out = append(out, x)
		_, last := Pop(xs)
		out = append(out, last, 7)
	}
	return out
}

//tealgo:method
func Find(x uint64) uint64 {
	for {
		if x%7 == 3 {
			return x
		}
		if x > 90 {
			break
		}
		x += 2
	}
	return 0
}

//tealgo:clear
func Clear() bool { return true }
