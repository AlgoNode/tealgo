//go:build goavm_m0

package logic

import (
	"math/big"
	"math/rand/v2"
	"os"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
)

type (
	partPoint struct{ X, Y uint64 }
	partRow   struct {
		On     bool
		Rate   uint16
		Points [3]partPoint
		Marks  [2][4]uint64
		Key    [4]uint64
	}
	// partsModel has the functions of testdata/parts.go with the same statements in Go.
	// A box is a pointer, so that Go can assign to a part of it.
	partsModel struct {
		rows map[uint64]*partRow
		grid *[3]partRow
		logs []string
	}
)

const partRowType = "(bool,uint16,(uint64,uint64)[3],uint64[4][2],uint256)"

func (m *partsModel) clone() *partsModel {
	c := &partsModel{rows: map[uint64]*partRow{}}
	for id, r := range m.rows {
		copied := *r
		c.rows[id] = &copied
	}
	if m.grid != nil {
		copied := *m.grid
		c.grid = &copied
	}
	return c
}

func (m *partsModel) at(n uint64) uint64 {
	m.logs = append(m.logs, string(word(n)))
	return n
}

func (m *partsModel) row(id uint64, site string) *partRow {
	hold(m.rows[id] != nil, site)
	return m.rows[id]
}

func (r *partRow) wire(t *testing.T) string {
	points, marks := []any{}, []any{}
	for _, p := range r.Points {
		points = append(points, []any{p.X, p.Y})
	}
	for _, line := range r.Marks {
		marks = append(marks, []any{line[0], line[1], line[2], line[3]})
	}
	key := new(big.Int)
	for _, part := range r.Key {
		key.Or(key.Lsh(key, 64), new(big.Int).SetUint64(part))
	}
	return string(encode(t, partRowType, []any{r.On, r.Rate, points, marks, key}))
}

func (m *partsModel) change(k, i, j, x uint64, key [4]uint64) uint64 {
	const first = "grid.Part()[at(k)]"
	m.at(k)
	m.at(i)
	m.at(j)
	hold(k < 3, first)
	hold(i < 2, first+".Marks[at(i)]")
	hold(j < 4, first+".Marks[at(i)][at(j)]")
	hold(m.grid != nil, first+".Marks[at(i)][at(j)]")
	m.grid[k].Marks[i][j] ^= m.at(x)
	m.grid[k].Marks[i][j] |= 0x55
	m.grid[k].Marks[i][j] &= 0xffff
	m.grid[k].Marks[i][j] &^= x >> 3
	m.grid[k].Marks[i][j] *= j + 1
	m.grid[k].Marks[i][j] <<= i
	m.grid[k].Marks[i][j] >>= j
	m.grid[k].Marks[i][j] /= i + 1
	m.grid[k].Marks[i][j] %= 1_000
	for n := range key {
		m.grid[k].Key[n] ^= key[n]
	}
	m.grid[k].Key[3] |= 1
	return m.grid[k].Marks[i][j]
}

func (m *partsModel) swap(a, b, i, j uint64) {
	const left, right = "grid.Part()[at(a)]", "grid.Part()[at(b)]"
	m.at(a)
	m.at(i)
	m.at(b)
	m.at(j)
	hold(b < 3, "grid.Part()[b]")
	hold(j < 3, "grid.Part()[b].Points[j]")
	hold(m.grid != nil, "grid.Part()[b].Points[j]")
	hold(a < 3, "grid.Part()[a]")
	hold(i < 3, "grid.Part()[a].Points[i]")
	m.grid[a].Points[i], m.grid[b].Points[j] = m.grid[b].Points[j], m.grid[a].Points[i]
}

func (m *partsModel) mixed(id, x uint64) (uint64, uint64) {
	i := id % 3
	row := m.row(id, "rows.Part(id).Points[i].X")
	id, row.Points[i].X, i, m.grid[i].Points[i] = i, m.at(id), m.at(x), partPoint{i, id}
	return id, i
}

func TestM1Parts(t *testing.T) {
	name := "parts"
	if m := os.Getenv("M1_MUTANT"); m != "" {
		name = m
	}
	fixture(t, name, func(w *world, c *compiled) {
		count := func(n uint64) string { return event(t, "Count", "(uint64)", n) }
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		sameLogs(t, w.ends(c, "approve", "", create), count(0))
		w.must("fund", w.pay(0, 100_000_000))
		m := &partsModel{rows: map[uint64]*partRow{}}
		ids := []uint64{0, 1, 5, 7} // the last one never has a box
		refs := []tx.BoxRef{{Name: []byte("grid")}}
		for _, id := range ids {
			refs = append(refs, tx.BoxRef{Name: append([]byte("r"), word(id)...)})
		}
		for _, ref := range refs {
			w.boxes = append(w.boxes, string(ref.Name))
		}
		same := func() {
			t.Helper()
			all := &stored{t: t, global: entries{}, boxes: map[string]string{}}
			for id, r := range m.rows {
				all.boxes["r"+string(word(id))] = r.wire(t)
			}
			if m.grid != nil {
				all.boxes["grid"] = m.grid[0].wire(t) + m.grid[1].wire(t) + m.grid[2].wire(t)
			}
			all.same(w)
		}
		seen := map[string]int{}
		step := func(signature string, run func(m *partsModel) string, args ...[]byte) {
			t.Helper()
			call := w.app(1, method(signature), args...)
			call.Boxes = refs
			group := []tx.Transaction{call}
			for i := range 3 {
				more := w.app(2+i, method("open(uint64)(bool,bool)"), word(0))
				more.Boxes = refs
				group = append(group, more)
			}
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
				if name != "parts" {
					return // a broken copy also changes the text of the place, which would prove nothing
				}
				w.ends(c, "trap", site, group...)
				return
			}
			if result != "" {
				next.logs = append(next.logs, result)
			}
			sameLogs(t, w.ends(c, "approve", "", group...), next.logs...)
			m = next
			same()
		}
		open := func(id uint64) {
			step("open(uint64)(bool,bool)", func(m *partsModel) string {
				made, first := m.rows[id] == nil, m.grid == nil
				if made {
					m.rows[id] = &partRow{}
				}
				if first {
					m.grid = &[3]partRow{}
				}
				return ret(t, "(bool,bool)", []any{made, first})
			}, word(id))
		}
		open(0) // the other calls of each group open the same boxes
		open(1)
		open(5)
		open(5)

		r := rand.New(rand.NewPCG(187, 189))
		pick := func(list ...uint64) uint64 { return list[r.IntN(len(list))] }
		for range 700 {
			id, i, j := pick(0, 0, 1, 1, 5, 5, 7), pick(0, 0, 1, 1, 2, 2, 3), pick(0, 1, 2, 3, 4)
			x, y := pick(0, 1, 2, 9, 77, 1<<40, ^uint64(0)), r.Uint64()
			switch r.IntN(9) {
			case 0, 1:
				step("add(uint64,uint64,uint64)uint64", func(m *partsModel) string {
					const part = "rows.Part(at(id)).Points[at(i)]"
					m.at(id)
					m.at(i)
					hold(i < 3, part)
					row := m.row(id, part+".X")
					m.at(x)
					row.Points[i].X = raised(row.Points[i].X, x, part+".X += at(x)")
					row.Points[i].Y++
					return ret(t, "uint64", row.Points[i].X)
				}, word(id), word(i), word(x))
			case 2:
				step("lower(uint64,uint64,uint64)uint64", func(m *partsModel) string {
					const part = "rows.Part(at(id)).Points[at(i)]"
					m.at(id)
					m.at(i)
					hold(i < 3, part)
					row := m.row(id, part+".X")
					m.at(x)
					row.Points[i].X = lowered(row.Points[i].X, x, part+".X -= at(x)")
					row.Points[i].Y = lowered(row.Points[i].Y, 1, "rows.Part(id).Points[i].Y--")
					return ret(t, "uint64", row.Points[i].X)
				}, word(id), word(i), word(x))
			case 3:
				key := [4]uint64{r.Uint64(), 0, r.Uint64(), y}
				step("change(uint64,uint64,uint64,uint64,uint256)uint64", func(m *partsModel) string {
					return ret(t, "uint64", m.change(i, id, j, x, key))
				}, word(i), word(id), word(j), word(x), append(append(append(word(key[0]), word(key[1])...), word(key[2])...), word(key[3])...))
			case 4:
				step("late(uint64,uint64)uint64", func(m *partsModel) string {
					row := m.row(id, "rows.Part(id).Points[0].X")
					old := row.Points[0].X
					raised(old, x, "rows.Part(id).Points[0].X += x")
					hold(x+1 > x, "x + 1")
					row.Points[0].X = raised(old, x+1, "rows.Part(id).Points[0].X += bump(id, x)")
					return ret(t, "uint64", row.Points[0].X)
				}, word(id), word(x))
			case 5:
				on, by := x%2 == 1, y%30_000
				step("rate(uint64,bool,uint64)uint16", func(m *partsModel) string {
					row := m.row(id, "rows.Part(id).Rate")
					hold(uint64(row.Rate)+by < 1<<16, "Narrow[uint16](uint64(rows.Part(id).Rate)+by)")
					row.On, row.Rate = on, uint16(uint64(row.Rate)+by)
					return ret(t, "uint16", row.Rate)
				}, word(id), encode(t, "bool", on), word(by))
			case 6:
				a, b, j := i, pick(0, 1, 2, 2, 3), pick(0, 1, 1, 2, 3)
				step("swap(uint64,uint64,uint64,uint64)void", func(m *partsModel) string {
					m.swap(a, b, i, j)
					return ""
				}, word(a), word(b), word(i), word(j))
			case 7:
				step("mixed(uint64,uint64)(uint64,uint64)", func(m *partsModel) string {
					if m.rows[id] == nil { // the values come before any write
						hold(false, "id, rows.Part(id).Points[i].X, i, grid.Part()[i].Points[i] = i, at(id), at(x), Point{i, id}")
					}
					a, b := m.mixed(id, x)
					return ret(t, "(uint64,uint64)", []any{a, b})
				}, word(id), word(x))
			case 8:
				step("list(uint64,uint64,uint64)(uint64,uint64)", func(m *partsModel) string {
					hold(m.rows[id] != nil, "rows.Part(id).Points[1] = Point{at(x), at(y)}")
					m.rows[id].Points[1] = partPoint{m.at(x), m.at(y)}
					p := m.rows[id].Points[1]
					m.logs = append(m.logs, event(t, "Moved", "(address,(uint64,uint64),uint64)", w.addrs[1], []any{p.Y, p.X}, p.X), count(p.Y))
					return ret(t, "(uint64,uint64)", []any{p.X, p.Y})
				}, word(id), word(x), word(y))
			}
		}
		if len(seen) < 15 {
			t.Fatal(len(seen), "kinds of endings", seen)
		}
	})
}
