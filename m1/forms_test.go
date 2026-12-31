//go:build goavm_m0

package logic

import (
	"fmt"
	"math/big"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
)

// climb is the function of forms.go in Go, and whether it ends. Go starts again
// at a small number where the program fails.
func climb(size, from, to uint64) (turns, sum, last uint64, ok bool) {
	switch size {
	case 2:
		from = 0
	case 1, 5, 8:
	default:
		size = 1 << 63
	}
	for i := from; i < to; i += size {
		turns, sum, last = turns+1, sum+i, i
		if i+size < i {
			return turns, sum, last, false
		}
	}
	return turns, sum, last, true
}

// moving is the function of forms.go in Go.
func moving(m *copied, from, to, gap uint64) (uint64, uint64) {
	sum := uint64(0)
	start := from
outer:
	for i := m.at(start); i < m.at(to); i += 3 {
		start += 100
		if i%4 == 1 {
			to--
			continue
		}
		for j := i + gap; j < to; j += 2 {
			sum += j
			if j%7 == 3 {
				continue outer
			}
			if j%11 == 5 {
				break
			}
			if sum > 300 {
				break outer
			}
			if sum == 77 {
				return i, j
			}
		}
		to -= min(to, 1)
	}
	return start, sum
}

// rounds is the function of forms.go in Go.
func rounds(m *copied, total *uint64, n uint64, row [3]uint64, list []uint64) (uint64, uint64, uint64) {
	sum := uint64(0)
	for range m.at(n) {
		n++
		sum += 2
		if sum%7 == 6 {
			continue
		}
		sum++
		if sum > 90 {
			break
		}
	}
	for range 3 {
		sum = sum*2 + 1
	}
	for range row {
		row[0]++
		sum += row[0]
	}
	for range list {
		list = append(list, sum)
		sum += 5
	}
	{
		kept := sum
		sum += kept % 100
	}
	{
		kept := row
		sum += kept[1] ^ kept[2]
		if sum%5 == 0 {
			*total += 1
			return *total, sum, 0
		}
	}
	*total += 2
	return *total, sum, uint64(len(list))
}

// shout is the function of forms.go in Go.
func shout(s string) (string, uint64, uint64) {
	text, digits, high := []byte(s), uint64(0), uint64(0)
	for i := range len(text) {
		c := text[i]
		if 'a' <= c && c <= 'z' {
			text[i] = text[i] - 'a' + 'A'
		} else if c >= '0' && c <= '9' {
			digits++
		} else if c == 'é' || c == '\'' {
			high++
		}
	}
	return string(text) + string("!"), digits, high
}

func TestM1Forms(t *testing.T) {
	name := "forms"
	if m := os.Getenv("M1_MUTANT"); m != "" {
		name = m
	}
	fixture(t, name, func(w *world, c *compiled) {
		create := w.create(1, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
		w.must("fund", w.pay(0, 100_000_000))
		lend := w.app(9, method("lend()void"))
		call := func(site, signature string, want []string, args ...[]byte) {
			t.Helper()
			group := []tx.Transaction{w.app(1, method(signature), args...)}
			for i := range 15 {
				more := lend
				more.Sender = w.addrs[i%8+1]
				more.Note = word(uint64(i))
				group = append(group, more)
			}
			if signature == "keep(uint64,uint256,uint256)uint256" {
				group[0].Boxes = []tx.BoxRef{{Name: append([]byte("m"), args[0]...)}}
			}
			if site != "" {
				w.ends(c, "trap", site, group...)
				return
			}
			sameLogs(t, w.ends(c, "approve", "", group...), want...)
		}
		r := rand.New(rand.NewPCG(177, 178))
		one := big.NewInt(1)
		full := func(bits int) *big.Int { v := new(big.Int).Lsh(one, uint(bits)); return v.Sub(v, one) }
		random := func(bits int) *big.Int {
			b := make([]byte, bits/8)
			for i := range b {
				b[i] = byte(r.Uint32())
			}
			return new(big.Int).SetBytes(b)
		}
		not := func(x *big.Int, bits int) *big.Int { return new(big.Int).Xor(x, full(bits)) }
		wire := func(x *big.Int, bits int) []byte { return x.FillBytes(make([]byte, bits/8)) }

		for _, bits := range []int{72, 120, 128, 136, 256, 512} {
			u := fmt.Sprintf("uint%d", bits)
			results := "(" + u + "," + u + "," + u + "," + u + "," + u + ")"
			edges := []*big.Int{new(big.Int), one, full(bits), new(big.Int).Lsh(one, uint(bits-1)), full(64), full(bits / 2), not(full(64), bits)}
			var pairs [][2]*big.Int
			for _, x := range edges {
				for _, y := range edges {
					pairs = append(pairs, [2]*big.Int{x, y})
				}
			}
			for range 40 {
				pairs = append(pairs, [2]*big.Int{random(bits), random(bits)})
			}
			for _, p := range pairs {
				x, y := p[0], p[1]
				want := []any{new(big.Int).And(x, y), new(big.Int).Or(x, y), new(big.Int).Xor(x, y), new(big.Int).AndNot(x, y), not(x, bits)}
				call("", fmt.Sprintf("bits%d(%s,%s)%s", bits, u, u, results), []string{ret(t, results, want)}, wire(x, bits), wire(y, bits))
			}
		}

		const row = "(uint256,uint512[2])"
		low, high := full(64), new(big.Int).Lsh(one, 255)
		rest := new(big.Int).AndNot(not(low, 256), high)
		for n := range 40 {
			m, bits := random(256), random(256)
			if n%5 == 0 {
				m = full(256)
			}
			wide := [2]*big.Int{random(512), random(512)}
			i := n % 2
			a, b := new(big.Int).And(m, low), new(big.Int).And(m, rest)
			now := new(big.Int).Or(bits, new(big.Int).Xor(a, b))
			now.AndNot(now, big.NewInt(0xff00))
			var next [2]*big.Int
			next[i] = new(big.Int).Xor(wide[i], not(wide[1-i], 512))
			next[1-i] = new(big.Int).And(wide[1-i], full(9))
			first := new(big.Int).AndNot(not(m, 256), low)
			first.Or(first, big.NewInt(6))
			call("", "masks(uint256,"+row+",uint64)(uint256,"+row+",bool)", []string{string(wire(a, 256)), string(wire(b, 256)), string(word(uint64(i))),
				ret(t, "(uint256,"+row+",bool)", []any{first, []any{now, []any{next[0], next[1]}}, m.Bit(0) == 1 && now.Cmp(m) != 0})},
				wire(m, 256), encode(t, row, []any{bits, []any{wide[0], wide[1]}}), word(uint64(i)))
		}
		held := map[uint64]*big.Int{0: new(big.Int), 1: new(big.Int)}
		for n := range uint64(20) {
			on, off := random(256), random(256)
			v := held[n%2]
			v.AndNot(v.Or(v, on), off)
			call("", "keep(uint64,uint256,uint256)uint256", []string{ret(t, "uint256", v)}, word(n%2), wire(on, 256), wire(off, 256))
		}

		const top = ^uint64(0)
		ranges := [][2]uint64{{0, 0}, {0, 1}, {1, 0}, {5, 5}, {0, 8}, {0, 9}, {1, 9}, {1, 10}, {7, 48}, {8, 48}, {9, 48}, {top, 3}, {top, top},
			{top - 9, top}, {top - 8, top}, {top - 7, top}, {top - 4, top}, {top - 1, top}, {0, 1 << 63}, {0, 1<<63 + 1}, {1 << 63, top}, {1<<63 - 1, top}}
		for range 40 {
			from := r.Uint64N(60)
			ranges = append(ranges, [2]uint64{from, from + r.Uint64N(40)})
		}
		sites := map[uint64]string{1: "i++", 2: "i += 2", 5: "i += five", 8: "i += 1 << 3", 0: "i += 9223372036854775808"}
		for _, p := range ranges {
			for _, size := range []uint64{0, 1, 2, 5, 8} { // in this order in every run, for TestOtherRecords
				if gap := p[1] - p[0]; size != 0 && p[0] < p[1] && gap > 100 || size == 2 && p[1] > 100 {
					continue // more turns than a group can pay
				}
				const signature = "climb(uint64,uint64,uint64)(uint64,uint64,uint64)"
				turns, sum, last, ok := climb(size, p[0], p[1])
				site := sites[size]
				if ok {
					site = ""
				}
				call(site, signature, []string{ret(t, "(uint64,uint64,uint64)", []any{turns, sum, last})}, word(size), word(p[0]), word(p[1]))
			}
		}
		// The first of these takes all turns of the bound, which the comparison of
		// every run with the manifest would find too low if one were missing.
		for _, p := range [][2]uint64{{4, 84}, {4, 83}, {11, 84}, {12, 84}, {84, 84}, {top, 0}, {4, 5}} {
			sum := uint64(0)
			for i := p[0]; i < p[1]; i += 8 {
				sum += i * i
			}
			call("", "bounded(uint64,uint64)uint64", []string{ret(t, "uint64", sum)}, word(p[0]), word(p[1]))
		}
		call("Assert(from >= 4)", "bounded(uint64,uint64)uint64", nil, word(3), word(84))
		call("Assert(to <= 84)", "bounded(uint64,uint64)uint64", nil, word(4), word(85))
		for _, x := range []uint64{0, 1, 77, 1_000_003, 1 << 62} {
			v := x
			for i := uint64(3); i < 30; i += 9 {
				v = v*2%1_000_003 + i
			}
			for p := uint64(5); p < 40; p += 7 {
				v += p
			}
			call("", "fixed(uint64)uint64", []string{ret(t, "uint64", v)}, word(x))
		}
		for range 150 {
			from, to, gap := r.Uint64N(30), r.Uint64N(50), r.Uint64N(6)
			m := &copied{}
			a, b := moving(m, from, to, gap)
			call("", "moving(uint64,uint64,uint64)(uint64,uint64)", append(m.logs, ret(t, "(uint64,uint64)", []any{a, b})), word(from), word(to), word(gap))
		}
		total := uint64(0)
		for k := range 60 {
			n, row, list := r.Uint64N(51), [3]uint64{r.Uint64N(99), r.Uint64(), r.Uint64()}, make([]uint64, k%5)
			row[1], row[2] = row[1]>>1, row[2]>>1
			if k < 4 {
				n = uint64(k) * 25 % 51
			}
			var items []any
			for i := range list {
				list[i] = r.Uint64()
				items = append(items, list[i])
			}
			const signature = "rounds(uint64,uint64[3],uint64[])(uint64,uint64,uint64)"
			args := [][]byte{word(n), encode(t, "uint64[3]", []any{row[0], row[1], row[2]}), encode(t, "uint64[]", items)}
			m := &copied{}
			a, b, c := rounds(m, &total, n, row, list)
			call("", signature, append(m.logs, ret(t, "(uint64,uint64,uint64)", []any{a, b, c})), args...)
			if k == 0 {
				args[0] = word(51)
				call("too many turns", signature, nil, args...)
			}
		}
		for _, s := range []string{"", "a", "z", "`{@[/:", "Algo 2026", "it's 9'", "café", "\xe9\xe9\xe8\xff\x00", "0123456789abcdefghijklmnopqrstuvwxyz", "ÀÉé€"} {
			a, b, c := shout(s)
			call("", "shout(string)(string,uint64,uint64)", []string{ret(t, "(string,uint64,uint64)", []any{a, b, c})}, encode(t, "string", s))
		}
		for _, n := range []uint64{0, 9, 10, 99, 100, 1_000_003, 1 << 63, top} {
			call("", "spell(uint64)string", []string{ret(t, "string", "#"+strconv.FormatUint(n, 10))}, word(n))
		}
		// The clear program approves after a break at its third turn.
		join, leave := w.app(3, ""), w.app(3, "")
		join.OnCompletion, leave.OnCompletion = tx.OptInOC, tx.ClearStateOC
		w.ends(c, "approve", "", join)
		w.ends(c, "approve", "", leave)
	})
}
