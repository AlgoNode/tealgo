//tealgo:app
package loops

const top uint64 = 3

//tealgo:bare create NoOp
func Create() {}

//tealgo:readonly
func Sum(skip, stop uint64) uint64 {
	total := 0
	for i := 0; i < 10; i++ {
		if i == skip {
			continue
		}
		if i == stop {
			break
		}
		total += i
	}
	return total
}

//tealgo:readonly
func Grid(limit uint64) (uint64, uint64) {
	cells, last := 0, 99
	for i := range top {
		for j := range 4 {
			if i*4+j >= limit {
				break
			}
			cells++
			last = i*4 + j
		}
		square := i * i
		square++
		cells += square
	}
	return cells, last
}

// A return leaves from inside, a switch continues the loop around it.
//
//tealgo:readonly
func Find(want bytes) uint64 {
	for i := range 5 {
		switch Extract("abcde", i, 1) {
		case "c":
			continue
		default:
			if Extract("abcde", i, 1) == want {
				return i
			}
		}
		for range 0 {
			Trap()
		}
	}
	return 100
}

//tealgo:readonly
func Once() uint64 {
	for i := range 18_446_744_073_709_551_615 {
		return i
	}
	return 7
}

func spin(n uint64) uint64 {
	out := 1
	for i := range 6 {
		if i < n {
			out *= 2
		}
	}
	return out
}

//tealgo:readonly
func Nested() uint64 {
	out := 0
	for i := range 4 {
		out = out*10 + spin(i)
	}
	return out
}

//tealgo:clear
func Clear() bool {
	for i := range 3 {
		if i == 2 {
			return true
		}
	}
	return false
}
