// Package fixed calculates with numbers that count parts of a whole. scale is
// the number of parts, such as 1_000_000. Products are exact before the one
// rounding. For a type such as ufixed64x6 cross with Scaled and FromScaled.
//
//tealgo:package
package fixed

import "tealgo/math"

// Rounding tells what becomes of a remainder. Nearest takes a tie upwards.
type Rounding uint64

const (
	Floor Rounding = iota
	Ceil
	Nearest
)

var (
	ErrScale    = errors.New("the scale is zero")
	ErrRounding = errors.New("unknown rounding")
)

func MulFloor(a, b, scale uint64) uint64 {
	Assert(scale > 0, ErrScale)
	return MulDiv(a, b, scale)
}

func MulCeil(a, b, scale uint64) uint64 {
	Assert(scale > 0, ErrScale)
	return math.MulDivCeil(a, b, scale)
}

func DivFloor(a, b, scale uint64) uint64 {
	Assert(scale > 0, ErrScale)
	return MulDiv(a, scale, b)
}

func DivCeil(a, b, scale uint64) uint64 {
	Assert(scale > 0, ErrScale)
	return math.MulDivCeil(a, scale, b)
}

// Rescale turns a number of parts of one scale into one of another scale.
func Rescale(x, from, to uint64, round Rounding) uint64 {
	Assert(to > 0, ErrScale)
	switch round {
	case Floor:
		return MulDiv(x, to, from)
	case Ceil:
		return math.MulDivCeil(x, to, from)
	case Nearest:
		return math.MulDivRound(x, to, from)
	}
	panic(ErrRounding)
}
