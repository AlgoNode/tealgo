//go:build goavm_m0

package logic

import "testing"

func TestM1Loops(t *testing.T) {
	fixture(t, "loops", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(0, 0, 0, 0, ""))
		one := func(n uint64) string { return ret(t, "uint64", n) }
		for skip := range uint64(12) {
			for stop := range uint64(12) {
				total := uint64(0)
				for i := range min(stop, 10) {
					if i != skip {
						total += i
					}
				}
				if skip == stop && skip < 10 { // the skip comes first
					for i := stop; i < 10; i++ {
						if i != skip {
							total += i
						}
					}
				}
				sameLogs(t, w.ends(c, "approve", "", w.app(1, method("sum(uint64,uint64)uint64"), word(skip), word(stop))), one(total))
			}
		}
		for limit := range uint64(14) {
			seen := min(limit, 12)
			last := uint64(99)
			if seen > 0 {
				last = seen - 1
			}
			r := w.ends(c, "approve", "", w.app(1, method("grid(uint64)(uint64,uint64)"), word(limit)))
			sameLogs(t, r, ret(t, "(uint64,uint64)", []any{seen + 1 + 2 + 5, last}))
		}
		for i, letter := range []string{"a", "b", "c", "d", "e", "f"} {
			want := uint64(i)
			if letter == "c" || letter == "f" {
				want = 100
			}
			sameLogs(t, w.ends(c, "approve", "", w.app(1, method("find(byte[])uint64"), encode(t, "string", letter))), one(want))
		}
		sameLogs(t, w.ends(c, "approve", "", w.app(1, method("once()uint64"))), one(0))
		sameLogs(t, w.ends(c, "approve", "", w.app(1, method("nested()uint64"))), one(1248))
	})
}
