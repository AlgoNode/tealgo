//tealgo:app
package logged

var (
	ErrA = errors.Logged("Aa", "text a")
	ErrB = errors.Logged("Bb", "text b")
	ErrC = errors.Logged("Cc", "text c")
	ErrD = errors.Logged("Dd:more", "text d")
	ErrE = errors.Logged("Ee", "text e")
	ErrF = errors.New("text f")
	ErrG = errors.Logged("Gg", "text g")
	ErrH = errors.Logged("Hhhh", "text h")
	ErrI = errors.Logged("Iiii", "text i")
	ErrJ = errors.Logged("Jjjj", "text j")
)

func inside(x uint64) uint64 {
	if x == 3 {
		panic(ErrB)
	}
	return x + 1
}

//tealgo:method
func Check(x uint64, y uint64, on bool) uint64 {
	Assert(x > 1, ErrA)
	Assert(!on, ErrB)
	n := x * inside(y)
	for i := range 3 {
		Assert(n != i, ErrC)
	}
	Assert(n < 90, ErrF)
	Assert(n > 5, ErrG)
	Assert(y < 7, ErrA)
	return n
}

//tealgo:method
func Chosen(x uint64) {
	switch x {
	case 1:
		panic(ErrC)
	case 2:
		Log("plain")
		Trap()
	case 3:
		panic(ErrD)
	case 4:
		Log("four")
	case 5:
		panic(ErrH)
	case 6:
		panic(ErrI)
	case 7:
		panic(ErrJ)
	default:
		panic(ErrE)
	}
}

//tealgo:clear
func Clear() bool { return true }
