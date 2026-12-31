// Package receivers uses methods and generic functions. The test has the same
// ones in Go and compares what they return and log.
//
//tealgo:app extra=2
package receivers

import "tealgo/math"

type Tally uint64

type Grain uint256

const most Grain = 1 << 200

type Pocket struct {
	Coins uint64
	Marks [2]Tally
	Open  bool
}

type Purse struct {
	Total   uint64
	Pockets [3]Pocket
	Moves   Tally
	Note    string
}

type Amount interface{ uint64 | Tally }

var purses = BoxMap[uint64, Purse]("p")

func (c Tally) Double() Tally { return c * 2 }

func (c *Tally) Skip() { *c++ }

func (c *Tally) Step(n uint64) Tally {
	*c += Tally(at(n))
	c.Skip()
	return *c + c.Double()
}

func (p Pocket) Worth(rate uint64) uint64 {
	p.Coins *= rate // of the copy
	return p.Coins + uint64(p.Marks[0].Double()+p.Marks[1])
}

func (p *Pocket) Add(n uint64) {
	p.Coins += n
	p.Marks[n%2].Skip()
}

// Take pays out what is there and at most n.
func (p *Pocket) Take(n uint64) (taken uint64, empty bool) {
	defaultRate := p.Worth(1)
	if !p.Open && n > defaultRate {
		return
	}
	taken = min(n, p.Coins)
	p.Coins -= taken
	return taken, p.Coins == 0
}

func (p *Pocket) Bump() uint64 {
	p.Coins++
	return p.Coins
}

func (p *Pocket) Swap(q Pocket) Pocket {
	old := *p
	*p = q
	p.Open = !p.Open
	return old
}

func (p Purse) Sum() (sum uint64) {
	for i, x := range p.Pockets {
		sum += x.Worth(i + 1)
	}
	return
}

func (p *Purse) Move(from, to, n uint64) bool {
	taken, empty := p.Pockets[at(from)].Take(n)
	if taken == 0 {
		return false
	}
	p.Pockets[at(to)].Add(taken)
	_ = p.Moves.Step(taken % 5)
	p.Total = p.Sum()
	p.Note += AsString("m")
	return empty
}

func (p *Purse) Reset(note string) { *p = Purse{Moves: p.Moves, Note: note} }

func larger[T Amount](a, b T) T {
	if a > b {
		return a
	}
	return b
}

func pick[T any](first bool, a, b T) T {
	if first {
		return a
	}
	return b
}

func find[T comparable](list []T, v T) (place uint64, found bool) {
	for i, x := range list {
		if x == v {
			return i, true
		}
	}
	return
}

func last[A, B any](list [3]A, b B) (B, A) { return b, list[2] }

// spread takes every type over uint64.
func spread[T ~uint64](list [3]T) T {
	low, high := list[0], list[0]
	for _, x := range list {
		low, high = math.Min(low, x), math.Max(high, x)
	}
	return math.AbsDiff(low, high) + math.AbsDiff(high, low)
}

func within[T ~uint64 | ~uint256](x, low, high T) T { return math.Clamp(x, low, high) }

func recoded[T any](v T) T { return Decode[T](Encode(v)) }

//tealgo:bare create NoOp
func Create() {}

// at shows how often and when its argument is evaluated.
func at(n uint64) uint64 {
	Log(Itob(n))
	return n
}

// Play runs a list of steps. Each one depends on what the others left.
//
//tealgo:method
func Play(p Purse, steps [][4]uint64) (Purse, uint64) {
	trace := 1
	rows := p.Pockets
	for _, s := range steps {
		i, j, n := s[1], s[2], s[3]
		switch s[0] {
		case 0:
			if p.Move(i, j, n) {
				trace++
			}
		case 1: // the argument changes the receiver
			rows[at(i)].Add(rows[at(j)].Bump())
			p.Pockets[i].Add(p.Pockets[i].Bump() % 7)
		case 2: // the new value changes the array of the place
			rows[at(i)].Coins = rows[at(j)].Bump() + n
			rows[i].Marks[n%2] = rows[i].Marks[at(1)].Step(n % 9)
		case 3: // the index changes the array
			rows[rows[at(i)].Bump()%3].Open = n%2 == 0
			rows[p.Pockets[j].Bump()%3].Marks[uint64(p.Moves.Step(1))%2].Skip()
		case 4:
			rows[j] = rows[i].Swap(p.Pockets[j])
			p.Pockets[j] = p.Pockets[i].Swap(p.Pockets[i].Swap(rows[j]))
		case 5: // in conditions and loops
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
			p.Reset(pick(n > 10, p.Note, AsString("r")))
			p.Pockets = rows
			p.Pockets[larger(i, 1)] = pick(rows[i].Open, rows[j], p.Pockets[i])
		default:
			q := p.Pockets[i]
			v, w := last(p.Pockets, larger(q.Marks[0], q.Marks[1].Step(n%3)))
			q.Marks[1] = v
			q.Add(larger(n%11, w.Bump()))
			rows[2] = recoded(q)
			place, found := find([]Tally{v, 3, q.Marks[0]}, 3)
			trace += larger(place, 1) + pick(found, 5, 7)
		}
		trace = trace%1_000_003 + p.Sum()%1_000 + larger(rows[0].Coins, rows[1].Coins)%1_000
	}
	return p, trace
}

// Stored changes a copy of a box and writes it back.
//
//tealgo:method
func Stored(id, n uint64) uint64 {
	p := purses.GetOr(id, Purse{Note: AsString("new")})
	p.Pockets[0].Add(n)
	p.Total = p.Pockets[0].Bump()
	purses[id] = p
	return purses[id].Sum()
}

// Left has expressions whose order Go leaves open. A variable is read before
// the calls to its right.
//
//tealgo:method
func Left(p Pocket) (uint64, uint64, uint64, uint64) {
	a := p.Coins*1_000 + p.Bump()
	b := p.Bump()*1_000 + p.Coins
	p.Coins += p.Bump()
	c := p.Coins
	n := p.Marks[0]
	n += n.Step(0)
	return a, b, c, uint64(n)
}

// Own passes number types of the contract to functions of a package.
//
//tealgo:method
func Own(a, b, c Tally, x, y uint64, g Grain) (Tally, uint64, Tally, Grain, uint8) {
	small := math.Max(uint8(3), 7)
	return spread([3]Tally{a, b, c}), spread([3]uint64{uint64(c), y, x}), within(a, 5, b), within(g, 9, most), small
}

// Lend only adds its budget to the group.
//
//tealgo:method
func Lend() {}

//tealgo:bare call OptIn
func Join() {}

//tealgo:clear
func Clear() bool {
	c := Tally(1)
	c.Skip()
	return larger(c, 1) == 2
}
