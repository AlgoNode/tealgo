//go:build goavm_m0

package logic

import (
	"encoding/binary"
	"strings"
	"testing"
)

func TestM1Shrink(t *testing.T) {
	fixture(t, "shrink", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(0, 0, 0, 0, ""))
		tuple := func(kind string, v ...any) string { return ret(t, kind, v) }
		// The optimizer turns the cases into a table.
		pick := method("pick(uint64)uint64")
		for x, want := range []uint64{9, 10, 20, 9, 40, 9, 9} {
			sameLogs(t, w.ends(c, "approve", "", w.app(1, pick, word(uint64(x)))), ret(t, "uint64", want))
		}
		sameLogs(t, w.ends(c, "approve", "", w.app(1, pick, word(1<<63))), ret(t, "uint64", uint64(9)))

		cut := method("cut(byte[])void")
		for _, s := range []string{"", "abc", "abcd", "abcde", strings.Repeat("x", 300)} {
			arg := append(binary.BigEndian.AppendUint16(nil, uint16(len(s))), s...)
			if len(s) < 4 {
				w.ends(c, "trap", "Extract(b, 1, 3)", w.app(1, cut, arg))
				continue
			}
			sameLogs(t, w.ends(c, "approve", "", w.app(1, cut, arg)),
				s[1:4], "", s[:2]+"zz"+s[4:])
		}

		guard := method("guard(uint64,uint64)void")
		for _, x := range [][2]uint64{{5, 5}, {3, 5}, {2, 5}, {5, 11}, {6, 11}, {1 << 63, 1<<64 - 1}} {
			call := w.app(1, guard, word(x[0]), word(x[1]))
			switch {
			case x[0] >= x[1]:
				w.ends(c, "trap", "first", call)
			case x[0] >= 1<<63:
				w.ends(c, "trap", "low *= 2", call)
			case 2*x[0] >= x[1]:
				w.ends(c, "trap", "doubled", call)
			case x[1] > 10:
				sameLogs(t, w.ends(c, "approve", "", call), "first", string(word(2*x[0])))
			default:
				sameLogs(t, w.ends(c, "approve", "", call), "first")
			}
		}

		meet := method("meet(uint64,uint64,bool)uint64")
		for _, x := range [][2]uint64{{1, 2}, {1, 3}, {1, 100}, {100, 1}, {100, 100}, {5, 11}, {6, 11}, {4, 11}, {5, 6}, {99, 99}, {48, 98}} {
			for _, on := range []bool{false, true} {
				call := w.app(1, meet, word(x[0]), word(x[1]), encode(t, "bool", on))
				v := x[0]
				if on {
					v++
				}
				switch {
				case on && x[0] >= 100:
					w.ends(c, "trap", "on", call)
				case !on && x[1] >= 100:
					w.ends(c, "trap", "off", call)
				case x[0] >= 100:
					w.ends(c, "trap", "x", call)
				case x[1] >= 100:
					w.ends(c, "trap", "y", call)
				case v >= x[1]:
					w.ends(c, "trap", "joined", call)
				case x[1] > 10 && 2*v >= x[1]:
					w.ends(c, "trap", "later", call)
				default:
					sameLogs(t, w.ends(c, "approve", "", call), string(word(v)), ret(t, "uint64", 2*v))
				}
			}
		}

		helpers := method("helpers(uint64,uint64)(uint64,bool,bool,bool)")
		for _, x := range [][2]uint64{{0, 0}, {0, 7}, {0, 8}, {3, 8}, {8, 8}, {9, 8}, {9, 7}, {1, 0}} {
			y := min(x[0], x[1])
			site := ""
			if x[0] == 0 {
				if y = 1; x[1] == 7 {
					site = "clamp"
				} else if x[1] == 0 {
					site = "top - y"
				}
			}
			call := w.app(1, helpers, word(x[0]), word(x[1]))
			if site != "" {
				w.ends(c, "trap", site, call)
				continue
			}
			sameLogs(t, w.ends(c, "approve", "", call), string(word(3*x[0]+3*x[1])), tuple("(uint64,bool,bool,bool)", y, x[0]%2 != 0, y%2 != 0, (x[1]-y)%2 != 0))
		}

		paths := method("paths(uint64,bool)uint64")
		for _, on := range []bool{false, true} {
			for _, n := range []uint64{0, 1, 77, 1 << 40} {
				step, sum := uint64(3), n
				for i := range 4 {
					if on == (i%2 == 0) {
						sum += step
					} else {
						step *= 2
						sum ^= step
					}
				}
				sameLogs(t, w.ends(c, "approve", "", w.app(1, paths, word(n), encode(t, "bool", on))), ret(t, "uint64", sum))
			}
		}
	})
}
