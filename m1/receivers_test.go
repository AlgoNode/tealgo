//go:build goavm_m0

package logic

import (
	"math/big"
	"math/rand"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
)

// From here to the test stand the types and functions of receivers.go in Go.
// Only names of the package, integer types and logs differ.

type tallied uint64

type pocket struct {
	Coins uint64
	Marks [2]tallied
	Open  bool
}

type purse struct {
	Total   uint64
	Pockets [3]pocket
	Moves   tallied
	Note    string
}

var noted []string

func noteAt(n uint64) uint64 {
	noted = append(noted, string(word(n)))
	return n
}

func (c tallied) Double() tallied { return c * 2 }

func (c *tallied) Skip() { *c++ }

func (c *tallied) Step(n uint64) tallied {
	*c += tallied(noteAt(n))
	c.Skip()
	return *c + c.Double()
}

func (p pocket) Worth(rate uint64) uint64 {
	p.Coins *= rate
	return p.Coins + uint64(p.Marks[0].Double()+p.Marks[1])
}

func (p *pocket) Add(n uint64) {
	p.Coins += n
	p.Marks[n%2].Skip()
}

func (p *pocket) Take(n uint64) (taken uint64, empty bool) {
	defaultRate := p.Worth(1)
	if !p.Open && n > defaultRate {
		return
	}
	taken = min(n, p.Coins)
	p.Coins -= taken
	return taken, p.Coins == 0
}

func (p *pocket) Bump() uint64 {
	p.Coins++
	return p.Coins
}

func (p *pocket) Swap(q pocket) pocket {
	old := *p
	*p = q
	p.Open = !p.Open
	return old
}

func (p purse) Sum() (sum uint64) {
	for i, x := range p.Pockets {
		sum += x.Worth(uint64(i) + 1)
	}
	return
}

func (p *purse) Move(from, to, n uint64) bool {
	taken, empty := p.Pockets[noteAt(from)].Take(n)
	if taken == 0 {
		return false
	}
	p.Pockets[noteAt(to)].Add(taken)
	_ = p.Moves.Step(taken % 5)
	p.Total = p.Sum()
	p.Note += "m"
	return empty
}

func (p *purse) Reset(note string) { *p = purse{Moves: p.Moves, Note: note} }

type amount interface{ uint64 | tallied }

func largerOf[T amount](a, b T) T {
	if a > b {
		return a
	}
	return b
}

func pickOf[T any](first bool, a, b T) T {
	if first {
		return a
	}
	return b
}

func findOf[T comparable](list []T, v T) (place uint64, found bool) {
	for i, x := range list {
		if x == v {
			return uint64(i), true
		}
	}
	return
}

func lastOf[A, B any](list [3]A, b B) (B, A) { return b, list[2] }

func playGo(p purse, steps [][4]uint64) (purse, uint64) {
	trace := uint64(1)
	rows := p.Pockets
	for _, s := range steps {
		i, j, n := s[1], s[2], s[3]
		switch s[0] {
		case 0:
			if p.Move(i, j, n) {
				trace++
			}
		case 1:
			rows[noteAt(i)].Add(rows[noteAt(j)].Bump())
			p.Pockets[i].Add(p.Pockets[i].Bump() % 7)
		case 2:
			rows[noteAt(i)].Coins = rows[noteAt(j)].Bump() + n
			rows[i].Marks[n%2] = rows[i].Marks[noteAt(1)].Step(n % 9)
		case 3:
			rows[rows[noteAt(i)].Bump()%3].Open = n%2 == 0
			rows[p.Pockets[j].Bump()%3].Marks[uint64(p.Moves.Step(1))%2].Skip()
		case 4:
			rows[j] = rows[i].Swap(p.Pockets[j])
			p.Pockets[j] = p.Pockets[i].Swap(p.Pockets[i].Swap(rows[j]))
		case 5:
			for rows[i].Bump()%4 != 0 && trace < 1_000_000 {
				trace += rows[j].Worth(2)
			}
			switch count, empty := rows[i].Take(n); {
			case empty, rows[j].Bump() == 9:
				trace += count
			case count > 3:
				trace ^= p.Pockets[0].Bump()
			default:
				rows[i].Marks[0].Skip()
			}
		case 6:
			p.Reset(pickOf(n > 10, p.Note, "r"))
			p.Pockets = rows
			p.Pockets[largerOf(i, 1)] = pickOf(rows[i].Open, rows[j], p.Pockets[i])
		default:
			q := p.Pockets[i]
			v, w := lastOf(p.Pockets, largerOf(q.Marks[0], q.Marks[1].Step(n%3)))
			q.Marks[1] = v
			q.Add(largerOf(n%11, w.Bump()))
			rows[2] = q
			place, found := findOf([]tallied{v, 3, q.Marks[0]}, 3)
			trace += largerOf(place, 1) + pickOf[uint64](found, 5, 7)
		}
		trace = trace%1_000_003 + p.Sum()%1_000 + largerOf(rows[0].Coins, rows[1].Coins)%1_000
	}
	return p, trace
}

func TestM1Receivers(t *testing.T) {
	const pocketType = "(uint64,uint64[2],bool)"
	const purseType = "(uint64," + pocketType + "[3],uint64,string)"
	pocketValue := func(p pocket) any {
		return []any{p.Coins, []any{uint64(p.Marks[0]), uint64(p.Marks[1])}, p.Open}
	}
	purseValue := func(p purse) any {
		return []any{p.Total, []any{pocketValue(p.Pockets[0]), pocketValue(p.Pockets[1]), pocketValue(p.Pockets[2])}, uint64(p.Moves), p.Note}
	}
	fixture(t, "receivers", func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 2
		w.ends(c, "approve", "", create)
		w.ends(c, "approve", "", w.pay(1, 10_000_000))
		lend := w.app(9, method("lend()void"))
		var boxes []tx.BoxRef
		call := func(site, signature string, want []string, args ...[]byte) {
			t.Helper()
			group := []tx.Transaction{w.app(1, method(signature), args...)}
			group[0].Boxes = boxes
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
		play := func(site string, p purse, steps [][4]uint64) {
			t.Helper()
			list := []any{}
			for _, s := range steps {
				list = append(list, []any{s[0], s[1], s[2], s[3]})
			}
			var want []string
			if site == "" {
				noted = nil
				q, trace := playGo(p, steps)
				want = append(noted, ret(t, "("+purseType+",uint64)", []any{purseValue(q), trace}))
			}
			call(site, "play("+purseType+",uint64[4][])("+purseType+",uint64)", want, encode(t, purseType, purseValue(p)), encode(t, "uint64[4][]", list))
		}

		random := rand.New(rand.NewSource(19))
		start := func() (p purse) {
			for i := range p.Pockets {
				p.Pockets[i] = pocket{uint64(random.Intn(12)), [2]tallied{tallied(random.Intn(5)), tallied(random.Intn(5))}, random.Intn(2) == 0}
			}
			p.Moves, p.Note = tallied(random.Intn(9)), "abc"[:random.Intn(4)]
			return p
		}
		// Every step with every pair of places, equal ones too, then mixtures.
		for op := range uint64(8) {
			for i := range uint64(3) {
				for j := range uint64(3) {
					play("", start(), [][4]uint64{{op, i, j, uint64(random.Intn(15))}})
				}
			}
		}
		for range 120 {
			var steps [][4]uint64
			for range 5 {
				steps = append(steps, [4]uint64{uint64(random.Intn(8)), uint64(random.Intn(3)), uint64(random.Intn(3)), uint64(random.Intn(15))})
			}
			play("", start(), steps)
		}
		full := purse{}
		full.Pockets[1].Coins = ^uint64(0)
		play("rows[at(i)]", purse{}, [][4]uint64{{1, 3, 0, 0}})
		play("p.Coins++", full, [][4]uint64{{1, 0, 1, 0}})
		play("p.Coins += n", full, [][4]uint64{{1, 1, 0, 0}})

		for id, n := range []uint64{5, 8, 13} {
			boxes = []tx.BoxRef{{Name: append([]byte("p"), word(uint64(id%2))...)}}
			p := pocket{}
			if id == 2 {
				p.Add(5)
				p.Bump()
			}
			p.Add(n)
			p.Bump()
			call("", "stored(uint64,uint64)uint64", []string{ret(t, "uint64", purse{Pockets: [3]pocket{p}}.Sum())}, word(uint64(id%2)), word(n))
		}
		boxes = nil

		// Go leaves the order open here. TealGo reads from left to right.
		for _, p := range []pocket{{}, {Coins: 7, Marks: [2]tallied{4, 1}}, {Coins: 90, Open: true}} {
			n, m := p.Coins, uint64(p.Marks[0])
			call("", "left("+pocketType+")(uint64,uint64,uint64,uint64)", []string{string(word(0)), ret(t, "(uint64,uint64,uint64,uint64)",
				[]any{n*1_000 + n + 1, (n+2)*1_000 + n + 2, n + 2 + n + 3, m + 3*(m+1)})}, encode(t, pocketType, pocketValue(p)))
		}

		huge := new(big.Int).Lsh(big.NewInt(1), 200)
		numbers := []uint64{0, 4, 5, 6, 100, 1<<62 + 1}
		for _, a := range numbers {
			for _, b := range numbers {
				for i, g := range []*big.Int{new(big.Int), big.NewInt(9), new(big.Int).Sub(huge, big.NewInt(1)), new(big.Int).Add(huge, big.NewInt(1))} {
					c, x, y := numbers[(i+2)%6], a/2, b+uint64(i)
					const own = "own(uint64,uint64,uint64,uint64,uint64,uint256)(uint64,uint64,uint64,uint256,uint8)"
					args := [][]byte{word(a), word(b), word(c), word(x), word(y), encode(t, "uint256", g)}
					if b < 5 {
						call("inverted interval", own, nil, args...)
						continue
					}
					wide := g
					if wide.Cmp(big.NewInt(9)) < 0 {
						wide = big.NewInt(9)
					} else if wide.Cmp(huge) > 0 {
						wide = huge
					}
					call("", own, []string{ret(t, "(uint64,uint64,uint64,uint256,uint8)", []any{2 * (max(a, b, c) - min(a, b, c)), 2 * (max(c, y, x) - min(c, y, x)), min(max(a, 5), b), wide, uint8(7)})}, args...)
				}
			}
		}

		join, leave := w.app(3, ""), w.app(3, "")
		join.OnCompletion, leave.OnCompletion = tx.OptInOC, tx.ClearStateOC
		w.ends(c, "approve", "", join)
		w.ends(c, "approve", "", leave)
	})
}
