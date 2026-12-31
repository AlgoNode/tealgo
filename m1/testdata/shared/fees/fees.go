// Package fees splits amounts. It has no state and no other effects.
//
//tealgo:package
package fees

// Whole is the rate of 100 percent in basis points.
const Whole uint64 = 10_000

// Split is an amount without its fee.
type Split struct {
	Net uint64
	Fee uint64
}

// Of takes a fee off an amount. It rounds the fee up.
func Of(amount, rate uint64) Split {
	Assert(rate <= Whole, "rate above 100 percent")
	fee := MulDiv(amount, rate, Whole)
	if MulWrap(fee, Whole) != MulWrap(amount, rate) {
		fee++
	}
	return Split{Net: amount - fee, Fee: fee}
}
