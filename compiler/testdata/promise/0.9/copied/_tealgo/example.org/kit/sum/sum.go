// Package sum adds.
//
//tealgo:package
package sum

import "example.org/kit/half"

const Extra uint64 = 3

func Middle(a, b uint64) uint64 { return half.Of(a + b) }
