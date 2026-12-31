// Package deck offers types, constants and functions to a contract.
//
//tealgo:package
package deck

import "tealgo/math"

const Ace uint8 = 14

type Card struct {
	Suit uint8
	Rank uint8
}

func (c Card) red() bool { return c.Suit < 2 }

// Points counts the ranks, those of red cards twice.
func Points(cards []Card) (sum uint64) {
	for _, c := range cards {
		n := uint64(math.Min(c.Rank, Ace))
		if c.red() {
			n *= 2
		}
		sum += n
	}
	return sum
}
