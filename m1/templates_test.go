//go:build goavm_m0

package logic

import (
	"bytes"
	"math/big"
	"testing"

	"github.com/algorand/go-algorand/data/basics"
)

// One source built with two sets of values, which m1/run.sh passes with -D.
func TestM1Templates(t *testing.T) {
	low, high := built(t, "tariff-low"), built(t, "tariff-high")
	if low.source != high.source || bytes.Equal(low.pair.approval, high.pair.approval) || bytes.Equal(low.clear, high.clear) {
		t.Fatal("want two contracts from one source")
	}
	for _, tc := range []struct {
		build, key        string
		fee, rounds, tier uint64
		open              bool
		cap               *big.Int
	}{
		{"tariff-low", "low", 5, 3, 0, true, big.NewInt(1)},
		{"tariff-high", "high", 1_000_000, 0, 255, false, new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(1))},
	} {
		fixture(t, tc.build, func(w *world, c *compiled) {
			paid := func(n uint64) map[string]basics.TealValue { return map[string]basics.TealValue{tc.key: u(n)} }
			w.ends(c, "approve", "", w.create(1, 0, 0, 0, ""))
			w.holds(paid(tc.fee))
			sum := uint64(0)
			for i := range tc.rounds {
				sum += tc.fee + i
			}
			sameLogs(t, w.ends(c, "approve", "", w.app(1, method("total()uint64"))), ret(t, "uint64", sum))
			for _, x := range []uint64{0, 5, 7, 1_000_000} {
				want := uint64(3)
				if x == tc.fee {
					want = 1
				} else if x == 7 {
					want = 2
				}
				sameLogs(t, w.ends(c, "approve", "", w.app(1, method("kind(uint64)uint64"), word(x))), ret(t, "uint64", want))
			}
			sameLogs(t, w.ends(c, "approve", "", w.app(1, method("limits()(uint128,uint8)"))), ret(t, "(uint128,uint8)", []any{tc.cap, uint8(tc.tier)}))
			const settle = "settle(uint64)void"
			if !tc.open {
				w.ends(c, "trap", "closed", w.app(1, method(settle), word(tc.fee)))
				w.holds(paid(tc.fee))
				return
			}
			w.ends(c, "trap", "fee", w.app(1, method(settle), word(tc.fee-1)))
			w.ends(c, "approve", "", w.app(1, method(settle), word(tc.fee+1)))
			w.holds(paid(tc.fee + 1))
		})
	}
}
