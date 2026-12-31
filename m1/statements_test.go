//go:build goavm_m0

package logic

import (
	"math/big"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
)

type mark struct {
	Amount uint64
	On     bool
	Marks  [3]uint64
}

// copied has the functions of statements.go, written with the same statements in Go.
type copied struct{ logs []string }

func (m *copied) at(n uint64) uint64 {
	m.logs = append(m.logs, string(word(n)))
	return n
}

func digit(n uint64) (uint64, bool) { return n % 10, n > 9 }

func (m *copied) grade(x, y uint64) uint64 {
	if d, more := digit(x); more && d == y {
		return 100 + d
	} else if y == 77 {
		return 7
	} else if rest := x / 10; rest > 50 {
		x -= rest
	} else {
		x += rest
	}
	switch {
	case m.at(x) > 90, m.at(y) == 3:
		return 1
	default:
		y = 9
	case m.at(x) > m.at(50):
		if y > 5 {
			break
		}
		return 2
	case x == 0:
		y = 4
	}
	switch last := x % 8; last {
	case 0, 2, 4:
		y += 10
	case 6:
		if y > 9 {
			break
		}
		y += 20
	case 7, 1:
		return 1_000 + y
	}
	switch m.at(x) {
	}
	return y
}

func primes(n, stop uint64) (uint64, uint64) {
	found, last := uint64(0), uint64(0)
next:
	for i := range n {
		if i < 2 {
			continue
		}
		for j := range i {
			switch {
			case j < 2:
				continue
			case j*j > i:
				break
			case i%j == 0:
				continue next
			}
		}
		found++
		if last = i; i >= stop {
			break next
		}
	}
	return found, last
}

func maze(x, y uint64) uint64 {
	trace := uint64(1)
outer:
	for x < 8 {
		x++
	inner:
		for i := uint64(0); i < y+2; i++ {
			trace = (trace*7 + i) % 1_000_003
		pick:
			switch (trace + i) % 6 {
			case 0:
				break
			case 1:
				continue
			case 2, 3:
				for j := range uint64(3) {
					trace += j
					if trace%5 == 0 {
						break pick
					}
					if trace%7 == 0 {
						continue inner
					}
					if trace%11 == 0 {
						continue outer
					}
				}
				trace ^= 1
			case 4:
				if trace%4 == 1 {
					break inner
				}
			default:
				if trace%9 == 2 {
					break outer
				}
			}
			trace += 3
		}
		trace += x
	}
	return trace
}

// operate is x op y for the operators of words, and whether the AVM allows it.
func operate(op, x, y uint64) (uint64, bool) {
	wide := func(v *big.Int) (uint64, bool) { return v.Uint64(), v.IsUint64() }
	a, b := new(big.Int).SetUint64(x), new(big.Int).SetUint64(y)
	switch op {
	case 0:
		return wide(a.Add(a, b))
	case 1:
		return wide(a.Sub(a, b))
	case 2:
		return wide(a.Mul(a, b))
	case 3, 4:
		if y == 0 {
			return 0, false
		}
		if op == 3 {
			return x / y, true
		}
		return x % y, true
	case 5:
		return x & y, true
	case 6:
		return x | y, true
	case 7, 13:
		return x ^ y, true
	case 8:
		return x << (y & 63), y < 64
	case 9:
		return x >> (y & 63), y < 64
	case 10:
		return x &^ y, true
	case 11:
		return x + 1, x+1 != 0
	}
	return x - 1, x != 0
}

// kind is the function of statements.go in Go, and whether it ends.
func kind(x uint64, role string) (y uint64, ok bool) {
	switch x {
	case 1, 70, 300:
		y = 5
	case 0, 9:
		return 0, false
	default:
		y = 7
	case 8, 1 << 40, 18446744073709551615:
		return 100, true
	}
	switch role {
	case "admin", "guard":
		y += 10
	case "", "adm":
		y += 20
	}
	for i := range 6 {
		switch i {
		case 1, 5:
			continue
		case 2, 4:
			y *= 3
		}
	}
	return y, true
}

// steps is the function of statements.go in Go.
func steps(m *copied, x, y uint64, text string) (string, uint64) {
	below := func(x, limit uint64) (uint64, bool) {
		m.logs = append(m.logs, string(word(x))+string(word(limit)))
		return limit - x%limit, x < limit
	}
	short := func(text string) (string, bool) { return text + "!", len(text) < 3 }
	if v, ok := below(x, 5); ok {
		return "a", v
	} else if v, ok := below(y, v+2); ok {
		return "b", v
	} else if v, ok := short(text); ok {
		return v, 1
	} else if x == y {
		return v + "=", uint64(len(v))
	} else if v, w := len(v), v; v > 7 {
		if u := v + 1; u > 12 {
			return w, uint64(u)
		} else if u := u * 2; u > 20 {
			return w + "?", uint64(u)
		} else {
			w += "c"
			return w, uint64(u) + 100
		}
	} else {
		if ok {
			panic("not reached")
		}
		return w, uint64(v)
	}
}

func TestM1Statements(t *testing.T) {
	fixture(t, "statements", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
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
			if site != "" {
				w.ends(c, "trap", site, group...)
				return
			}
			sameLogs(t, w.ends(c, "approve", "", group...), want...)
		}

		sites := []string{"x += y", "x -= y", "x *= y", "x /= y", "x %= y", "", "", "", "x <<= y", "x >>= y", "", "x++", "x--", ""}
		top := ^uint64(0)
		for op, site := range sites {
			for _, p := range [][2]uint64{{0, 0}, {1, 0}, {0, 1}, {77, 5}, {12, 77}, {top, top}, {top, 1}, {1 << 40, 1 << 30}, {5, 63}, {5, 64}} {
				const words = "words(uint64,uint64,uint64)uint64"
				if v, ok := operate(uint64(op), p[0], p[1]); ok {
					call("", words, []string{ret(t, "uint64", v)}, word(uint64(op)), word(p[0]), word(p[1]))
				} else {
					call(site, words, nil, word(uint64(op)), word(p[0]), word(p[1]))
				}
			}
		}

		const row = "(uint64,bool,uint64[3])[2]"
		tuple := func(rows [2]mark) (all []any) {
			for _, r := range rows {
				all = append(all, []any{r.Amount, r.On, []any{r.Marks[0], r.Marks[1], r.Marks[2]}})
			}
			return all
		}
		rows := [2]mark{{5, false, [3]uint64{1, 2, 3}}, {7, true, [3]uint64{40, 50, 60}}}
		for i := range uint64(3) {
			for j := range uint64(4) {
				for _, x := range []uint64{0, 9, 11, top} {
					m, now, xs := &copied{}, rows, [4]uint64{1, 2, 3, 4}
					site := ""
					// The first operation that fails, in the order of the source.
					switch {
					case i > 1:
						site = "rows[at(i)]"
					case j > 2:
						site = "rows[at(i)].Marks[at(j)]"
					case now[i].Marks[j]+x < x:
						site = "rows[at(i)].Marks[at(j)] += at(x)"
					case now[i].Marks[j]+x == 0:
						site = "rows[i].Marks[j]--"
					case x == top:
						site = "rows[1].Amount *= x"
					default:
						now[m.at(i)].Marks[m.at(j)] += m.at(x)
						now[i].Marks[j]--
						now[1].Amount *= x
						xs[m.at(i)+m.at(j)] <<= m.at(2)
						xs[i]++
						if now[i].Amount += 5; now[i].Amount > x {
							now[i].On = true
						}
						m.logs = append(m.logs, ret(t, "("+row+",uint64[])", []any{tuple(now), []any{xs[0], xs[1], xs[2], xs[3]}}))
					}
					call(site, "places("+row+",uint64,uint64,uint64)("+row+",uint64[])", m.logs, encode(t, row, tuple(rows)), word(i), word(j), word(x))
				}
			}
		}

		for _, n := range []uint64{0, 1, 2, 3, 1000, top} {
			v := new(big.Int).SetUint64(n)
			twice := new(big.Int).Mul(v, big.NewInt(2))
			v.Mul(v, v).Add(v, big.NewInt(7)).Mod(v, big.NewInt(1000)).Add(v, twice.Div(twice, big.NewInt(3)))
			call("", "text(byte[],string,uint64)(byte[],string,uint512)", []string{ret(t, "(byte[],string,uint512)", []any{[]byte("a-a-"), "é+é+", v})},
				encode(t, "string", "a"), encode(t, "string", "é"), word(n))
		}

		for _, x := range []uint64{0, 1, 3, 7, 9, 10, 14, 15, 23, 40, 41, 47, 50, 53, 55, 61, 73, 77, 88, 95, 200, 517, 700, 1003} {
			for _, y := range []uint64{0, 3, 5, 6, 7, 10, 77} {
				m := &copied{}
				v := m.grade(x, y)
				call("", "grade(uint64,uint64)uint64", append(m.logs, ret(t, "uint64", v)), word(x), word(y))
			}
		}
		for _, x := range []uint64{0, 1, 2, 8, 9, 10, 69, 70, 71, 299, 300, 301, 1<<40 - 1, 1 << 40, top - 1, top} {
			for _, role := range []string{"", "a", "adm", "admi", "admin", "guard", "guarD", "adminguard"} {
				v, ok := kind(x, role)
				site, logs := "Trap()", []string{"adminguard", ret(t, "uint64", v)}
				if ok {
					site = ""
				}
				if x == 8 || x == 1<<40 || x == top {
					logs = logs[1:]
				}
				call(site, "kind(uint64,byte[])uint64", logs, word(x), encode(t, "string", role))
			}
		}
		for _, x := range []uint64{0, 4, 5, 9, top} {
			for _, y := range []uint64{0, 1, 3, 6, 9, top} {
				for _, text := range []string{"", "ab", "abc", "abcdef", "abcdefg", "abcdefghi", "abcdefghijk", "abcdefghijkl"} {
					m := &copied{}
					a, b := steps(m, x, y, text)
					call("", "steps(uint64,uint64,byte[])(byte[],uint64)", append(m.logs, ret(t, "(byte[],uint64)", []any{[]byte(a), b})), word(x), word(y), encode(t, "string", text))
				}
			}
		}
		for n := range uint64(25) {
			for _, stop := range []uint64{0, 2, 9, 13, 30} {
				found, last := primes(n, stop)
				call("", "primes(uint64,uint64)(uint64,uint64)", []string{ret(t, "(uint64,uint64)", []any{found, last})}, word(n), word(stop))
			}
		}
		for x := range uint64(8) {
			for y := range uint64(8) {
				call("", "maze(uint64,uint64)uint64", []string{ret(t, "uint64", maze(x, y))}, word(x), word(y))
			}
		}
		// The clear program approves after a jump out of its inner loop.
		join, leave := w.app(3, ""), w.app(3, "")
		join.OnCompletion, leave.OnCompletion = tx.OptInOC, tx.ClearStateOC
		w.ends(c, "approve", "", join)
		w.ends(c, "approve", "", leave)
	})
}
