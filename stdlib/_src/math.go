//tealgo:package
package math

// number has the usual widths, each with the types that a contract declares
// over it.
type number interface {
	~uint64 | ~uint8 | ~uint16 | ~uint32 | ~uint128 | ~uint256 | ~uint512
}

// Min is the built-in min, for two values.
func Min[T number](a, b T) T { return min(a, b) }

// Max is the built-in max, for two values.
func Max[T number](a, b T) T { return max(a, b) }

func Clamp[T number](x, low, high T) T {
	Assert(low <= high, "inverted interval")
	return min(max(x, low), high)
}

func AbsDiff[T ~uint64](a, b T) T {
	if a < b {
		return b - a
	}
	return a - b
}

// Average rounds down without overflowing the sum.
func Average(a, b uint64) uint64 { return (a & b) + ((a ^ b) >> 1) }

func DivCeil(a, d uint64) uint64 {
	q := a / d
	if q*d != a {
		return q + 1
	}
	return q
}

// The difference between the two products is the remainder, strictly
// below d. Comparing the low words is exact, even for a 128-bit product.
func MulDivCeil(a, b, d uint64) uint64 {
	q := MulDiv(a, b, d)
	if MulWrap(q, d) != MulWrap(a, b) {
		return q + 1
	}
	return q
}

// MulDivRound rounds to nearest, breaking ties upwards. Comparing r
// with d-r avoids overflowing 2*r. Subtraction is modulo 2^64.
func MulDivRound(a, b, d uint64) uint64 {
	q := MulDiv(a, b, d)
	r := SubWrap(MulWrap(a, b), MulWrap(q, d))
	if r >= d-r {
		return q + 1
	}
	return q
}

func Pow10(n uint64) uint64 { return Pow(10, n) }
func Log2(n uint64) uint64  { return BitLen(n) - 1 }

func SqrtCeil(n uint64) uint64 {
	r := Sqrt(n)
	if r*r < n {
		return r + 1
	}
	return r
}

// GCD(0,0) is zero. Every two remainders at least halve the
// nonzero divisor. Give the budget estimator a finite upper bound.
func GCD(a, b uint64) uint64 {
	for range 128 {
		if b == 0 {
			return a
		}
		a, b = b, a%b
	}
	return a
}
