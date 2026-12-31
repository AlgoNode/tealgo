//tealgo:app global=0,1
package late

var ErrLong = errors.New("long")

//tealgo:bare create NoOp
func Create() {}

// Operands of byte math here can have more than 64 bytes. AVM 14 goes on with
// them and AVM 13 stops. Both end the same, because each of them is checked
// later. A sum is checked for its parts, and a stored value for every read.
//
//tealgo:method
func Math(op uint64, x, y bytes) {
	a, b := BigBytes(x), BigBytes(y)
	switch op {
	case 0:
		n := a + b
		Assert(len(x) <= 64 && len(y) <= 64, ErrLong)
		Log(Magnitude(n))
	case 1: // of the same value by another name
		n := a
		rest := product(n, b)
		short(x)
		short(y)
		Log(Magnitude(rest))
	case 2:
		short(x)
		short(y)
		n := a*b + Big(7) + a
		Assert(len(Magnitude(n)) <= 64, "sum")
		Log(Magnitude(n))
	case 3: // short enough without the zeros in front
		short(x)
		short(y)
		Log(Encode(Narrow[uint256](a * b)))
	case 4:
		GPut("k", x)
		n := stored() + b
		short(y)
		Assert(len(Magnitude(stored())) <= 64, "stored")
		Log(Magnitude(n))
	default: // no zeros in front may show or be lost
		n := Big(op) * Big(3)
		Log(Magnitude(Big(op)))
		Log(Magnitude(n))
		Log(Encode(Narrow[uint256](Big(op))))
		Log(Encode(n > Big(op)))
	}
}

func product(a, b biguint) biguint { return a * b }

func short(x bytes) { Assert(len(x) <= 64, ErrLong) }

func stored() biguint {
	n, _ := GRaw("k")
	return BigBytes(CellBytes(n))
}

//tealgo:clear
func Clear() bool { return true }
