//go:build goavm_m0

package logic

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"

	tx "github.com/algorand/go-algorand/data/transactions"
)

func TestM1Arrays(t *testing.T) {
	fixture(t, "arrays", func(w *world, c *compiled) {
		create := w.create(0, 1, 0, 0, "")
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
		rows := func(ns ...uint64) (out []any) {
			for _, n := range ns {
				out = append(out, []any{n})
			}
			return
		}
		const four = "(uint64)[4]"
		scaled := method("scaled(" + four + ",uint64)(" + four + "," + four + ")")
		a := rows(100, 0, 1<<63, 7)
		sameLogs(t, w.ends(c, "approve", "", w.app(1, scaled, encode(t, four, a), word(150))),
			ret(t, "("+four+","+four+")", []any{a, rows(150, 0, 3<<62, 10)}))
		w.ends(c, "trap", "MulDiv(row.Amount, factor, 100)", w.app(1, scaled, encode(t, four, a), word(250)))

		total := method("total(uint64[])uint64")
		sum := uint64(0)
		var xs []any
		for n := range uint64(20) {
			lend := w.app(2, "")
			sameLogs(t, w.ends(c, "approve", "", w.app(1, total, encode(t, "uint64[]", xs)), lend), ret(t, "uint64", sum))
			xs, sum = append(xs, n*n), sum+n*n
		}

		snapshot := method("snapshot(uint32[3])(uint32[3],uint64,uint64)")
		sameLogs(t, w.ends(c, "approve", "", w.app(1, snapshot, encode(t, "uint32[3]", []any{uint32(5), uint32(6), uint32(1000)}))),
			ret(t, "(uint32[3],uint64,uint64)", []any{[]any{uint32(5), uint32(6), uint32(7)}, uint64(1011), uint64(15)}))

		const grid = "uint8[3][2]"
		order := method("order(" + grid + ",uint64,uint64)" + grid)
		at := []any{[]any{uint8(1), uint8(2), uint8(3)}, []any{uint8(4), uint8(5), uint8(6)}}
		put := func(i, j uint64) tx.Transaction { return w.app(1, order, encode(t, grid, at), word(i), word(j)) }
		sameLogs(t, w.ends(c, "approve", "", put(1, 2)), string(word(1)), string(word(2)), string(word(9)),
			ret(t, grid, []any{[]any{uint8(1), uint8(2), uint8(3)}, []any{uint8(4), uint8(5), uint8(9)}}))
		w.ends(c, "trap", "grid[note(i)]", put(2, 0))
		w.ends(c, "trap", "grid[note(i)][note(j)]", put(0, 3))

		const noted = "(bool,string,bool,byte[],address)"
		owner := []byte(strings.Repeat("o", 32))
		for _, title := range []string{"", "title"} {
			for on := range 2 {
				in := []any{on == 1, title, true, []byte("payload"), owner}
				out := []any{true, "new " + title, true, []byte{}, owner}
				sameLogs(t, w.ends(c, "approve", "", w.app(1, method("keep("+noted+")("+noted+",uint64)"), encode(t, noted, in))),
					ret(t, "("+noted+",uint64)", []any{out, uint64(7)}))
			}
		}

		const five = "(uint16[],byte[][2],bool[9],(uint64)[],bool[])"
		flags := []any{true, true, false, true, true, false, false, true, true}
		sameLogs(t, w.ends(c, "approve", "", w.app(1, method("literals(bool)"+five), []byte{128})),
			ret(t, five, []any{[]any{uint16(1), uint16(0xffff)}, []any{[]byte("ab"), []byte{}}, flags, []any{}, []any{true, true}}))

		// 4 bytes of offsets, two counts and twice n must fit in 4096.
		large := method("large(uint64)uint64")
		sameLogs(t, w.ends(c, "approve", "", w.app(1, large, word(2044))), ret(t, "uint64", uint64(4096)))
		w.ends(c, "trap", "[2]bytes{ZeroBytes(n), ZeroBytes(n)}", w.app(1, large, word(2045)))
	})
}

// The answers must be those of Go's own decoder.
func TestM1UTF8(t *testing.T) {
	fixture(t, "arrays", func(w *world, c *compiled) {
		create := w.create(0, 1, 0, 0, "")
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
		texts := []string{"", "a", "\x7f", "\x80", "\xbf", "zażółć", "日本", "🙂", "a🙂", "🙂\x80"}
		// Every lead with second bytes at the edges of each range.
		for lead := 0xc0; lead < 0x100; lead += 1 {
			for _, second := range []byte{0x00, 0x7f, 0x80, 0x8f, 0x90, 0x9f, 0xa0, 0xbf, 0xc0} {
				for n := range 3 {
					if n > 0 && lead < 0xe0 || n == 0 && lead >= 0xe0 && second != 0x90 {
						continue
					}
					texts = append(texts, string([]byte{byte(lead), second})+strings.Repeat("\x80", n))
				}
			}
			texts = append(texts, string([]byte{byte(lead)}))
		}
		for _, end := range []string{"\x7f", "\xc0"} {
			texts = append(texts, "\xe1\x80"+end, "\xf1\x80\x80"+end, "\xf1\x80"+end+"\x80")
		}
		rng := rand.New(rand.NewSource(8))
		for range 100 {
			r := make([]rune, rng.Intn(6))
			for i := range r {
				r[i] = rune(rng.Intn(0x110000))
			}
			b := []byte(string(r))
			if len(b) > 0 && rng.Intn(2) == 0 {
				b[rng.Intn(len(b))] ^= 1 << rng.Intn(8)
			}
			texts = append(texts, string(b))
		}
		valid := 0
		for _, s := range texts {
			ok := utf8.ValidString(s)
			if ok {
				valid++
			}
			r := w.ends(c, "approve", "", w.app(1, method("utf8(byte[])bool"), encode(t, "string", s)), w.app(2, ""))
			sameLogs(t, r, ret(t, "bool", ok))
		}
		t.Logf("%d of %d texts are valid", valid, len(texts))
	})
}
