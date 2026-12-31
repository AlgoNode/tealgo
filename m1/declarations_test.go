//go:build goavm_m0

package logic

import (
	"math/big"
	"strings"
	"testing"
)

func TestM1Declarations(t *testing.T) {
	fixture(t, "declarations", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(2, 0, 0, 0, ""))
		sameLogs(t, w.ends(c, "approve", "", w.app(1, method("constants()(uint64,uint64,uint8,uint16,uint64)"))),
			ret(t, "(uint64,uint64,uint8,uint16,uint64)", []any{uint64(1024), uint64(1048576), uint8(127), uint16(4095), uint64(3)}))

		// Idle is 0, Open 1, nothing 2, Closed 3.
		state := uint64(0)
		for _, to := range []uint64{0, 3, 2, 1, 1, 0, 4, 3, 1, 3, 1<<64 - 1, 0} {
			site, after := "", uint64(0)
			switch {
			case to == 1 && state != 0:
				site = "not idle"
			case to == 3 && state != 1:
				site = "not open"
			case to == 2 || to > 3:
				site = "no such state"
			case to != 0:
				after = to
			}
			group := w.app(1, method("move(uint64)(uint64,uint64)"), word(to))
			if site != "" {
				w.ends(c, "trap", site, group)
				continue
			}
			sameLogs(t, w.ends(c, "approve", "", group), ret(t, "(uint64,uint64)", []any{state, after}))
			if after != 0 {
				state = after
			}
		}

		const row = "(uint64,string,uint128,bool,address,uint16[3])"
		none := make([]byte, 32)
		big70 := new(big.Int).Lsh(big.NewInt(1), 70)
		for _, note := range []string{"", "a", "four", "fifth", "longer than five"} {
			for _, paid := range []*big.Int{new(big.Int), big70, new(big.Int).Add(big70, big.NewInt(1))} {
				job, marks := []any{uint64(0), "", new(big.Int), false, none, []any{uint16(0), uint16(0), uint16(0)}}, []any{uint8(0), uint8(0), uint8(0), uint8(0)}
				if note != "" {
					job = []any{uint64(5), note, paid, paid.Cmp(big70) > 0, none, []any{uint16(min(len(note), 5)), uint16(0), uint16(0)}}
					marks = []any{uint8(1), uint8(127), uint8(0), uint8(0)}
				}
				r := w.ends(c, "approve", "", w.app(1, method("job(string,uint128)("+row+",uint8[4])"), encode(t, "string", note), encode(t, "uint128", paid)))
				sameLogs(t, r, ret(t, "("+row+",uint8[4])", []any{job, marks}))
			}
		}

		numbers := []uint64{0, 4, 5, 6, 1 << 63, 1<<64 - 1}
		for _, x := range numbers {
			for _, y := range numbers {
				for _, z := range numbers {
					r := w.ends(c, "approve", "", w.app(1, method("least(uint64,uint64,uint64)(uint64,uint64)"), word(x), word(y), word(z)))
					sameLogs(t, r, string(word(x)), string(word(y)), string(word(z)), string(word(z)), string(word(x)),
						ret(t, "(uint64,uint64)", []any{min(x, y, z), max(z, 5, x)}))
				}
				a, b := new(big.Int).Lsh(new(big.Int).SetUint64(x), 190), new(big.Int).SetUint64(y)
				small, large := a, b
				if b.Cmp(a) < 0 {
					small, large = b, a
				}
				r := w.ends(c, "approve", "", w.app(1, method("wide(uint256,uint256)(uint256,uint256)"), encode(t, "uint256", a), encode(t, "uint256", b)))
				sameLogs(t, r, ret(t, "(uint256,uint256)", []any{small, large}))
			}
		}

		for i := range uint64(22) {
			x := i * 3
			var a [20]any
			var b [9]any
			var c6 [6]any
			d, e := []any{uint16(7), uint16(4095), uint16(0), uint16(0), uint16(0)}, []any{uint8(1)}
			for k := range a {
				a[k] = uint64(0)
			}
			for k := range b {
				b[k] = false
			}
			for k := range c6 {
				c6[k] = []any{uint64(0), false}
			}
			group := w.app(1, method("blank(uint64,uint64)(uint64[20],bool[9],(uint64,bool)[6],uint16[5],uint8[1])"), word(i), word(x))
			if i > 19 {
				w.ends(c, "trap", "a[i]", group)
				continue
			}
			a[i], b[i%9], c6[i%6], d[i%5] = x, x > 5, []any{x, false}, uint16(9)
			sameLogs(t, w.ends(c, "approve", "", group), ret(t, "(uint64[20],bool[9],(uint64,bool)[6],uint16[5],uint8[1])", []any{a[:], b[:], c6[:], d, e}))
		}
		for _, x := range []uint64{0, 1, 24, 25, 26, 149, 150, 151, 1 << 40} {
			for _, a := range []*big.Int{new(big.Int), big.NewInt(25), big.NewInt(1 << 40), new(big.Int).Lsh(big.NewInt(3), 200)} {
				small, large := a, new(big.Int).SetUint64(x)
				if large.Cmp(small) < 0 {
					small, large = large, small
				}
				r := w.ends(c, "approve", "", w.app(1, method("close(uint256,uint64)(byte[],byte[],uint64)"), encode(t, "uint256", a), word(x)))
				sameLogs(t, r, ret(t, "(byte[],byte[],uint64)", []any{small.Bytes(), large.Bytes(), max(min(x, 150), 25)}))
			}
		}

		empty := []any{uint64(0), "", new(big.Int), false, none, []any{uint16(0), uint16(0), uint16(0)}}
		sameLogs(t, w.ends(c, "approve", "", w.app(1, method("zero()void"))),
			strings.Repeat("\x00", 8+1+2+32+2)+string(encode(t, row+"[2]", []any{empty, empty}))+strings.Repeat("\x00", 8))
	})
}
