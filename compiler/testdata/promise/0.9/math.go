//tealgo:app
package math

//tealgo:bare create NoOp
func Create() {}

func note(n uint64) uint64 {
	Log(Itob(n))
	return n
}

//tealgo:readonly
func Words(op, a, b, c, d uint64) (uint64, uint64, uint64, uint64) {
	switch op {
	case 0:
		h, l := MulWide(a, b)
		return h, l, 0, 0
	case 1:
		h, l := AddWide(a, b)
		return h, l, 0, 0
	case 2:
		return DivWide(a, b, c), 0, 0, 0
	case 3:
		return DivModWide(a, b, c, d)
	case 4:
		return Pow(a, b), 0, 0, 0
	case 5:
		h, l := PowWide(a, b)
		return h, l, 0, 0
	case 6:
		return Sqrt(a), BitLen(a), 0, 0
	case 7:
		return AddWrap(a, b), SubWrap(a, b), MulWrap(a, b), 0
	case 8:
		return MulDiv(a, b, c), 0, 0, 0
	case 9:
		return GetBit(a, b), SetBit(a, b, c), 0, 0
	case 10:
		return MulDiv(note(a), note(b), note(c)), 0, 0, 0
	default:
		Reject()
	}
}

//tealgo:readonly
func Strings(op uint64, x, y bytes, i, v uint64) bytes {
	switch op {
	case 0:
		return BytesAnd(x, y)
	case 1:
		return BytesOr(x, y)
	case 2:
		return BytesXor(x, y)
	case 3:
		return BytesNot(x)
	case 4:
		return ZeroBytes(i)
	case 5:
		return SetByte(x, i, v)
	case 6:
		return SetBit(x, i, v)
	case 7:
		return Itob(GetBit(x, i))
	default:
		return Itob(BitLen(x))
	}
}

//tealgo:clear
func Clear() bool { return true }
