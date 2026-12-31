// Package numbers calculates with integers of every kind of width, with decimal
// numbers and with whole numbers of any width up to 64 bytes.
//
//tealgo:app extra=3
package numbers

const (
	tiny  uint8      = 200
	huge  uint512    = 0x8000000000000000000000000000000000000000000000000000000000000000_0000000000000000000000000000000000000000000000000000000000000001
	floor ufixed64x6 = 0.01
)

type Offer struct {
	Amount uint40
	Price  ufixed64x6
	Until  uint48
	Open   bool
	Rate   ufixed72x9
}

//tealgo:bare create NoOp
func Create() {}

//tealgo:readonly
func Echo(a byte, b uint24, c uint40, d uint56, e uint72, f uint136, g uint256, h uint504, i ufixed8x2, j ufixed128x18) (byte, uint24, uint40, uint56, uint72, uint136, uint256, uint504, ufixed8x2, ufixed128x18) {
	return a, b, c, d, e, f, g, h, i, j
}

//tealgo:readonly
func Trade(o Offer, tokens uint40) (Offer, uint64, bool, bool) {
	Assert(o.Price >= floor && 1_000.0 > o.Price, "price")
	cost := uint64(tokens) * Scaled(o.Price)
	o.Price = FromScaled[ufixed64x6](Scaled(o.Price) + 1)
	o.Rate = FromScaled[ufixed72x9](Scaled(o.Rate) / 2)
	o.Amount -= tokens
	return o, cost, o.Price == 999.999999, o.Rate < 1.5
}

//tealgo:readonly
func Convert(x uint256, y uint32) (uint64, uint128, uint512, uint16, uint256, uint256) {
	return Narrow[uint64](x), Narrow[uint128](x), Narrow[uint512](x), Narrow[uint16](y), Narrow[uint256](y), Narrow[uint256](Big(x) * Big(2))
}

//tealgo:readonly
func Wide(op uint64, x, y uint256, by uint64) uint256 {
	switch op {
	case 0:
		return x + y
	case 1:
		return x - y
	case 2:
		return x * y
	case 3:
		return x / y
	case 4:
		return x % y
	case 5:
		return x & y
	case 6:
		return x | y
	case 7:
		return x ^ y
	case 8:
		return x &^ y
	case 9:
		return ^x
	case 10:
		return x << by
	case 11:
		return x >> by
	case 12:
		return min(x, y, 1000)
	case 13:
		x++
		x += y
		return x
	default:
		return max(x, y)
	}
}

//tealgo:readonly
func Order(x, y uint24, p, q uint256) (bool, bool, bool, bool, bool, bool, bool, bool) {
	return x < y, x <= y, x > y, x != y, p < q, p <= q, p >= q, p == q
}

// Both families of whole numbers share one calculation.
//
//tealgo:readonly
func Whole(op uint64, x, y bytes, old bool) (bytes, bool, bool, bool) {
	Assert(len(x) <= 64 && len(y) <= 64, "AVM 13 takes no more")
	if old {
		a, b := LegacyBytes(x), LegacyBytes(y)
		switch op {
		case 0:
			return Magnitude(LegacyAdd(a, b)), LegacyEq(a, b), LegacyLT(a, b), LegacyLE(a, b)
		case 1:
			return Magnitude(LegacySub(a, b)), a == b, a < b, a <= b
		case 2:
			return Magnitude(LegacyMul(a, b)), a != b, a > b, a >= b
		case 3:
			return Magnitude(LegacyDiv(a, b)), true, false, true
		case 4:
			return Magnitude(LegacyMod(a, b)), true, false, true
		default:
			return Magnitude(LegacySqrt(a) + Legacy(uint64(3))), true, false, true
		}
	}
	a, b := BigBytes(x), BigBytes(y)
	switch op {
	case 0:
		return Magnitude(BigAdd(a, b)), BigEq(a, b), BigLT(a, b), BigLE(a, b)
	case 1:
		return Magnitude(BigSub(a, b)), a == b, a < b, a <= b
	case 2:
		return Magnitude(BigMul(a, b)), a != b, a > b, a >= b
	case 3:
		return Magnitude(BigDiv(a, b)), true, false, true
	case 4:
		return Magnitude(BigMod(a, b)), true, false, true
	default:
		return Magnitude(BigSqrt(a) + Big(uint64(3))), true, false, true
	}
}

// Old multiplies twice. An operand of more than 64 bytes fails, also a product,
// but only at its next use.
//
//tealgo:readonly
func Old(x, y bytes, again bool) bytes {
	product := LegacyBytes(x) * LegacyBytes(y)
	if again {
		product *= Legacy(uint64(1))
	}
	return Magnitude(product)
}

//tealgo:readonly
func Words(a, b, c, d uint64) ([10]uint64, uint64) {
	h, l := MulWide(a, b)
	p, q := AddWide(a, b)
	w, x, y, z := DivModWide(h, l, 0, c)
	u, v := PowWide(c, d)
	return [10]uint64{h, l, p, q, w, x, y, z, u, v}, DivWide(1, a, b)
}

//tealgo:readonly
func Single(a, b, c uint64) ([9]uint64, uint64) {
	return [9]uint64{AddWrap(a, b), SubWrap(a, b), MulWrap(a, b), MulDiv(a, b, c), Pow(c, 3), Sqrt(a), BitLen(b), BitLen(Itob(a) + "\x00"), min(a, b, c)}, max(a, b)
}

//tealgo:readonly
func Literals(x uint8, y uint512) (bool, bool, bool, uint16, uint64) {
	return x < 7, x == tiny, y == huge, 0xff_ff, 0b101 + 0o17
}

//tealgo:clear
func Clear() bool { return true }
