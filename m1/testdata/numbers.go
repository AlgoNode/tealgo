//tealgo:app extra=2
package numbers

const (
	tiny uint8   = 200
	huge uint512 = 0x8000000000000000000000000000000000000000000000000000000000000000_0000000000000000000000000000000000000000000000000000000000000001
)

//tealgo:bare create NoOp
func Create() {}

// Every parameter must come back unchanged.
//
//tealgo:readonly
func Echo(a byte, b uint8, c uint16, d uint32, e uint64, f uint128, g uint256, h uint512) (byte, uint8, uint16, uint32, uint64, uint128, uint256, uint512) {
	return a, b, c, d, e, f, g, h
}

// Narrow x to the width selected by op, from a byte string of any length.
//
//tealgo:method call NoOp name=narrow readonly
func DoNarrow(op uint64, x bytes) {
	big := BigBytes(x)
	switch op {
	case 0:
		show(Big(Narrow[byte](big)))
	case 1:
		show(Big(Narrow[uint16](big)))
	case 2:
		show(Big(Narrow[uint32](LegacyBytes(x))))
	case 3:
		show(Big(Narrow[uint64](big)))
	case 4:
		Log(raw128(Narrow[uint128](big)))
	case 5:
		Log(raw256(Narrow[uint256](LegacyBytes(x))))
	case 6:
		Log(raw512(Narrow[uint512](big)))
	default:
		Reject()
	}
}

func show(x biguint) { Log(Magnitude(x)) }

// Fixed values reach their bytes through their widest neighbour.
func raw128(x uint128) bytes { return BytesOr(Magnitude(Big(x)), ZeroBytes(16)) }
func raw256(x uint256) bytes { return BytesOr(Magnitude(Legacy(x)), ZeroBytes(32)) }
func raw512(x uint512) bytes { return BytesOr(Magnitude(Big(x)), ZeroBytes(64)) }

// Convert x through each fixed width up and down.
//
//tealgo:readonly
func Convert(x uint256, y uint32) (uint64, uint128, uint512, uint16, uint256) {
	return Narrow[uint64](x), Narrow[uint128](x), Narrow[uint512](x), Narrow[uint16](y), Narrow[uint256](y)
}

//tealgo:readonly
func Order(x, y uint16, p, q uint256) (bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool, bool) {
	return x == y, x != y, x < y, x <= y, x > y, x >= y, p == q, p != q, p < q, p <= q, p > q, p >= q
}

//tealgo:readonly
func Literals(x uint8, y uint512) (bool, bool, bool, bool, bool) {
	return x < 7, 200 <= x, x == tiny, y == huge, 0x10000000000000000 < y
}

func small(a uint8, b uint256) uint8 {
	a = 9
	a, z := 5, b
	z = 0x1_0000_0000_0000_0000_0000
	if z == b || 3 >= a || (4) >= a {
		return 200
	}
	return tiny
}

// Literals take the type of a parameter, a variable, a result or an operand.
//
//tealgo:readonly
func Placed(b uint256) (uint8, uint256, byte, uint512) {
	c, d := small(3, 18446744073709551616), small(1, b)
	Assert(c == 200 && d == 200)
	return 7, 0xffffffffffffffffffffffffffffffff, 8, huge
}

// Both families share one calculation. Legacy operands stay within 64 bytes.
//
//tealgo:readonly
func Math(op uint64, x, y bytes, old bool) {
	if old {
		a, b := LegacyBytes(x), LegacyBytes(y)
		switch op {
		case 0:
			Log(Magnitude(a + b))
		case 1:
			Log(Magnitude(a - b))
		case 2:
			Log(Magnitude(a * b))
		case 3:
			Log(Magnitude(a / b))
		case 4:
			Log(Magnitude(a % b))
		case 5:
			Log(Magnitude(LegacySqrt(a)))
		case 6:
			bit(a == b)
			bit(a != b)
			bit(a < b)
			bit(a <= b)
			bit(a > b)
			bit(a >= b)
		case 7:
			Log(Magnitude(LegacyMod(LegacyDiv(LegacyMul(LegacyAdd(a, b), b), LegacySub(b, a)), b)))
		default:
			bit(LegacyEq(a, b))
			bit(LegacyLT(a, b))
			bit(LegacyLE(a, b))
		}
		return
	}
	a, b := BigBytes(x), BigBytes(y)
	switch op {
	case 0:
		Log(Magnitude(a + b))
	case 1:
		Log(Magnitude(a - b))
	case 2:
		Log(Magnitude(a * b))
	case 3:
		Log(Magnitude(a / b))
	case 4:
		Log(Magnitude(a % b))
	case 5:
		Log(Magnitude(BigSqrt(a)))
	case 6:
		bit(a == b)
		bit(a != b)
		bit(a < b)
		bit(a <= b)
		bit(a > b)
		bit(a >= b)
	case 7:
		Log(Magnitude(BigMod(BigDiv(BigMul(BigAdd(a, b), b), BigSub(b, a)), b)))
	default:
		bit(BigEq(a, b))
		bit(BigLT(a, b))
		bit(BigLE(a, b))
	}
}

func bit(on bool) {
	if on {
		Log("\x01")
	} else {
		Log("\x00")
	}
}

// The specification's example. The product keeps all 512 bits.
//
//tealgo:readonly
func Scale(a, b, d uint256) uint256 {
	return Narrow[uint256](Big(a) * Big(b) / Big(d))
}

//tealgo:clear
func Clear() bool { return true }
