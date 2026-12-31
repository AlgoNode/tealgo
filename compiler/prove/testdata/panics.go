//tealgo:app
package panics

const late = "late"

//tealgo:method
func Both(x uint64) {
	if x == 0 {
		panic("zero")
	}
	panic("more")
}

//tealgo:method
func Either(x uint64) {
	if x != 5 {
		panic("not five")
	} else {
		panic("five")
	}
}

//tealgo:method
func Guarded(x uint64, y uint64) uint64 {
	if x > y {
		panic("order")
	}
	if y == 7 {
		panic(late)
	}
	return y - x
}

//tealgo:method
func Chosen(x uint64) {
	switch x {
	case 1:
		panic("one")
	case 2:
		Log("two")
	case 3:
		panic("three")
	default:
		panic("other")
	}
}

//tealgo:method
func Last(x uint64) {
	if x < 9 {
		Trap()
	}
	panic("last")
}

//tealgo:clear
func Clear() bool { return true }
