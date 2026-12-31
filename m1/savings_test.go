//go:build goavm_m0

package logic

import (
	"maps"
	"math/bits"
	"math/rand"
	"testing"

	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
)

type goal struct {
	Amount uint64
	Open   bool
	Marks  [3]uint64
}

// savingsModel has the functions of testdata/savings.go on maps of Go, with the same
// statements where Go has them.
type savingsModel struct {
	paused, total uint64
	levels        map[uint8]uint64
	credits       map[basics.Address]uint64 // of the accounts that opted in
	marks         map[basics.Address]map[uint64]uint64
	balances      map[basics.Address]uint64
	goals         map[uint64]goal
	best          *goal
	logs          []string
}

func (m *savingsModel) clone() *savingsModel {
	c := *m
	c.levels, c.credits, c.balances, c.goals = maps.Clone(m.levels), maps.Clone(m.credits), maps.Clone(m.balances), maps.Clone(m.goals)
	c.marks, c.logs = map[basics.Address]map[uint64]uint64{}, nil
	for a, v := range m.marks {
		c.marks[a] = maps.Clone(v)
	}
	return &c
}

// failed is the panic of a model function: the source operation that fails.
type failed string

// must is a plain read, which fails for a missing key.
func must[K comparable, V any](m map[K]V, k K, site string) V {
	v, ok := m[k]
	if !ok {
		panic(failed(site))
	}
	return v
}

func hold(ok bool, site string) {
	if !ok {
		panic(failed(site))
	}
}

func raised(x, y uint64, site string) uint64 {
	hold(x+y >= x, site)
	return x + y
}

func lowered(x, y uint64, site string) uint64 {
	hold(x >= y, site)
	return x - y
}

func (m *savingsModel) at(n uint64) uint64 {
	m.logs = append(m.logs, string(word(n)))
	return n
}

func (m *savingsModel) deposit(from, who basics.Address, amount uint64) uint64 {
	hold(m.paused == 0, "paused")
	hold(amount != 0, "amount is zero")
	m.balances[who] = raised(m.balances[who], amount, "balances.GetOr(who, 0) + amount")
	m.total = raised(m.total, amount, "total += amount")
	m.credits[from] = must(m.credits, from, "credits") + 1
	m.credits[who] = must(m.credits, who, "credits[who]") + 2
	return m.balances[who]
}

func (m *savingsModel) move(from, to basics.Address, amount uint64) {
	hold(m.paused == 0, "paused")
	m.balances[from] = lowered(must(m.balances, from, "balances[from]"), amount, "balances[from] -= amount")
	if left, ok := m.balances[from]; ok && left == 0 {
		delete(m.balances, from)
	}
	m.balances[to] = raised(m.balances[to], amount, "before + amount")
	m.credits[from] = lowered(must(m.credits, from, "credits"), 1, "credits--")
}

func (m *savingsModel) swap(a, b basics.Address) {
	m.balances[a], m.balances[b] = must(m.balances, b, "balances[b]"), must(m.balances, a, "balances[a]")
}

func (m *savingsModel) climb(i, j, x uint64) (uint64, uint64) {
	first, ok := m.levels[uint8(i)]
	if !ok {
		first = 1
	}
	m.levels[uint8(m.at(i))] = first
	key := uint8(m.at(i))
	over, product := bits.Mul64(m.levels[key], m.at(x))
	hold(over == 0, "levels[Narrow[uint8](at(i))] *= at(x)")
	m.levels[key] = product
	k := j
	k, m.levels[uint8(m.at(j))], m.total = m.at(x), raised(m.levels[uint8(m.at(i))], 1, "levels[Narrow[uint8](at(i))]+1"), raised(m.total, m.at(k), "total+at(k)")
	return k, m.levels[uint8(j)]
}

func (m *savingsModel) note(who basics.Address, k, x uint64) uint64 {
	mine, in := m.marks[who]
	if x == 0 {
		hold(in, "delete(marks[who], k)")
		delete(m.marks[who], k)
		return 0
	}
	hold(in, "marks[who][k] = x")
	mine[k] = x
	m.marks[who][m.at(k)] <<= 1
	return m.marks[who][k]
}

func (m *savingsModel) save(id, i, amount uint64) (uint64, bool) {
	if _, ok := m.goals[id]; !ok {
		m.goals[id] = goal{Open: true}
	}
	hold(m.goals[id].Open, "goal is closed")
	g := m.goals[id]
	hold(i < 3, "goal.Marks[i]")
	g.Marks[i] = raised(g.Marks[i], amount, "goal.Marks[i] += amount")
	g.Amount = raised(g.Amount, amount, "goal.Amount += amount")
	g.Open = g.Amount < 100
	m.goals[id] = g
	if m.best == nil || m.best.Amount < g.Amount {
		m.best = &g
	}
	return m.best.Marks[i], m.best.Open
}

// kept is all that the ledger has to hold.
func (m *savingsModel) kept(t *testing.T, owner basics.Address) *stored {
	all := &stored{t: t, global: entries{"o": s(string(owner[:])), "p": u(m.paused), "t": u(m.total)}, local: map[basics.Address]entries{}, boxes: map[string]string{}}
	for k, v := range m.levels {
		all.global["l"+string([]byte{k})] = u(v)
	}
	for a, v := range m.credits {
		all.local[a] = entries{"c": u(v)}
		for k, v := range m.marks[a] {
			all.local[a]["m"+string(word(k))] = u(v)
		}
	}
	for a, v := range m.balances {
		all.boxes["b"+string(a[:])] = string(word(v))
	}
	row := func(g goal) string {
		return string(encode(t, "(uint64,bool,uint64[3])", []any{g.Amount, g.Open, []any{g.Marks[0], g.Marks[1], g.Marks[2]}}))
	}
	for id, g := range m.goals {
		all.boxes["g"+string(word(id))] = row(g)
	}
	if m.best != nil {
		all.boxes["best"] = row(*m.best)
	}
	return all
}

func TestM1Savings(t *testing.T) {
	fixture(t, "savings", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(9, 1, 5, 0, ""))
		w.must("fund", w.pay(0, 100_000_000))
		m := &savingsModel{levels: map[uint8]uint64{}, credits: map[basics.Address]uint64{}, marks: map[basics.Address]map[uint64]uint64{}, balances: map[basics.Address]uint64{}, goals: map[uint64]goal{}}
		var purses, goals []tx.BoxRef
		for _, a := range w.addrs[2:6] {
			purses = append(purses, tx.BoxRef{Name: append([]byte("b"), a[:]...)})
		}
		for id := range uint64(3) {
			goals = append(goals, tx.BoxRef{Name: append([]byte("g"), word(id)...)})
		}
		goals = append(goals, tx.BoxRef{Name: []byte("best")})
		for _, ref := range append(purses, goals...) {
			w.boxes = append(w.boxes, string(ref.Name))
		}

		rng := rand.New(rand.NewSource(149))
		pick := func(list ...uint64) uint64 { return list[rng.Intn(len(list))] }
		seen := map[string]int{}
		step := func(call tx.Transaction, run func(m *savingsModel) string) {
			t.Helper()
			next, site, result := m.clone(), "", ""
			func() {
				defer func() {
					if why := recover(); why != nil {
						site = string(why.(failed))
					}
				}()
				result = run(next)
			}()
			if seen[site]++; site != "" {
				w.ends(c, "trap", site, call)
				return
			}
			r := w.ends(c, "approve", "", call)
			if result != "" {
				next.logs = append(next.logs, result)
			}
			sameLogs(t, r, next.logs...)
			m = next
			m.kept(t, w.addrs[0]).same(w)
		}
		for range 1500 {
			// The last of these accounts never opts in.
			from, to, other := 2+rng.Intn(4), 2+rng.Intn(4), 2+rng.Intn(4)
			sender, who, third := w.addrs[from], w.addrs[to], w.addrs[other]
			call := func(sig string, args ...[]byte) tx.Transaction {
				a := w.app(from, method(sig), args...)
				a.Accounts, a.Boxes = []basics.Address{who}, purses
				return a
			}
			amount := pick(0, 1, 2, 7, 40, 99, 1<<40, top)
			switch kind := rng.Intn(22); kind {
			case 0, 1:
				a := w.app(from, "")
				if _, in := m.credits[sender]; !in {
					if from == 5 {
						continue
					}
					a.OnCompletion = tx.OptInOC
					m.credits[sender], m.marks[sender] = 0, map[uint64]uint64{}
					w.ends(c, "approve", "", a)
				} else if kind == 0 { // the clear program
					a.OnCompletion = tx.ClearStateOC
					outcome := "approve"
					if m.paused != 0 || m.total < m.credits[sender] {
						outcome = discarded
					} else {
						m.total -= m.credits[sender]
					}
					seen["clear "+outcome]++
					delete(m.credits, sender)
					delete(m.marks, sender)
					w.ends(c, outcome, "", a)
				}
				m.kept(t, w.addrs[0]).same(w)
			case 2:
				on, by := pick(0, 0, 1), rng.Intn(3)
				step(w.app(by, method("pause(uint64)void"), word(on)), func(m *savingsModel) string {
					hold(by == 0, "only the owner")
					m.paused = on
					return ""
				})
			case 3, 4, 5, 6:
				step(call("deposit(address,uint64)uint64", who[:], word(amount)), func(m *savingsModel) string {
					return ret(t, "uint64", m.deposit(sender, who, amount))
				})
			case 7, 8, 9:
				if have := m.balances[sender]; rng.Intn(2) == 0 {
					amount = have
				}
				step(call("move(address,uint64)void", who[:], word(amount)), func(m *savingsModel) string {
					m.move(sender, who, amount)
					return ""
				})
			case 10, 11:
				step(call("swap(address,address)void", who[:], third[:]), func(m *savingsModel) string {
					m.swap(who, third)
					return ""
				})
			case 12, 13:
				k := pick(0, 1, 2, 3)
				step(call("look(address,uint64)(uint64,bool,uint64,bool,uint64)", who[:], word(k)), func(m *savingsModel) string {
					have, ok := m.balances[who]
					hold(m.marks[who] != nil, "marks[who][k]")
					mark, marked := m.marks[who][k]
					return ret(t, "(uint64,bool,uint64,bool,uint64)", []any{have, ok, mark, marked, m.total})
				})
			case 14, 15:
				i, j, x := pick(0, 1, 2, 255), pick(0, 1, 2, 255), pick(0, 1, 2, 3, 1<<40)
				step(call("climb(uint64,uint64,uint64)(uint64,uint64)", word(i), word(j), word(x)), func(m *savingsModel) string {
					k, level := m.climb(i, j, x)
					return ret(t, "(uint64,uint64)", []any{k, level})
				})
			case 16, 17:
				k, x := pick(0, 1, 2, 3), pick(0, 0, 1, 5, top)
				step(call("note(address,uint64,uint64)uint64", who[:], word(k), word(x)), func(m *savingsModel) string {
					return ret(t, "uint64", m.note(who, k, x))
				})
			default:
				id, i := pick(0, 1, 2), pick(0, 0, 1, 1, 2, 2, 3)
				amount := pick(0, 1, 2, 7, 40, 99, top)
				a := w.app(from, method("save(uint64,uint64,uint64)(uint64,bool)"), word(id), word(i), word(amount))
				a.Boxes = goals
				if rng.Intn(4) == 0 {
					a.ApplicationArgs = [][]byte{unhex(method("drop(uint64)uint64")), word(id)}
					step(a, func(m *savingsModel) string {
						g, ok := m.goals[id]
						hold(ok, "no such goal")
						delete(m.goals, id)
						m.best = nil
						return ret(t, "uint64", g.Amount)
					})
					continue
				}
				step(a, func(m *savingsModel) string {
					mark, open := m.save(id, i, amount)
					return ret(t, "(uint64,bool)", []any{mark, open})
				})
			}
		}
		// All of these failures and both ends of the clear program happened. The
		// sum in move hardly can, because total is about all balances.
		for _, site := range []string{"", "paused", "amount is zero", "goal is closed", "no such goal", "only the owner", "clear approve", "clear " + discarded,
			"balances.GetOr(who, 0) + amount", "total += amount", "credits", "credits[who]", "balances[from]", "balances[from] -= amount",
			"credits--", "balances[a]", "balances[b]", "levels[Narrow[uint8](at(i))] *= at(x)", "delete(marks[who], k)", "marks[who][k] = x", "marks[who][k]",
			"goal.Marks[i]", "goal.Marks[i] += amount", "goal.Amount += amount"} {
			if seen[site] == 0 {
				t.Errorf("never happened: %q", site)
			}
		}
	})
}
