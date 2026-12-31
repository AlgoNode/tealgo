// Package forms has types with methods, functions for several types, constants
// of every kind and the loops that count from elsewhere.
//
//tealgo:app extra=3
package forms

import "github.com/AlgoNode/tealgo/compiler/testdata/promise/0.9/shared/deck"

type (
	Tally uint64
	Kind  uint8
	Key   = [4]byte
	Text  string
	Row   [columns]uint16
)

const (
	rows           = 2
	columns        = rows*2 + 1
	Low     Tally  = 1 << 4
	day            = 24 * 60 * 60
	name    string = "forms"
)

const (
	First Kind = iota + 1
	Second
	_
	Fourth
)

type Pocket struct {
	Coins uint64
	Marks [2]Tally
	Open  bool
}

type Purse struct {
	Pockets [rows]Pocket
	Moves   Tally
	Note    string
}

type Amount interface{ uint64 | Tally }

func (c Tally) Double() Tally { return c * 2 }

func (c *Tally) Step(n uint64) Tally {
	*c += Tally(at(n))
	return *c + c.Double()
}

func (p Pocket) Worth(rate uint64) uint64 {
	p.Coins *= rate // of the copy
	return p.Coins + uint64(p.Marks[0].Double()+p.Marks[1])
}

// Take pays out what is there and at most n.
func (p *Pocket) Take(n uint64) (taken uint64, empty bool) {
	if !p.Open {
		return
	}
	taken = min(n, p.Coins)
	p.Coins -= taken
	return taken, p.Coins == 0
}

func (p *Purse) Move(from, to, n uint64) bool {
	taken, empty := p.Pockets[at(from)].Take(n)
	p.Pockets[at(to)].Coins += taken
	_ = p.Moves.Step(taken)
	p.Note += "m"
	return empty
}

func (p *Purse) Reset(note string) { *p = Purse{Moves: p.Moves, Note: note} }

func (r *Row) turn() { r[0], r[columns-1] = r[columns-1], (*r)[0] }

func (k Kind) Next() Kind { return k + 1 }

func (t Text) Loud() string { return string(t) + "!" }

func larger[T Amount](a, b T) T {
	if a > b {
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

func spread[T ~uint64](list [3]T) (low, high T) {
	low, high = list[0], list[0]
	for _, x := range list {
		low, high = min(low, x), max(high, x)
	}
	return low, high
}

// at shows how often and when its argument is evaluated.
func at(n uint64) uint64 {
	Log(Itob(n))
	return n
}

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Play(p Purse, from, to, n uint64) (Purse, bool, uint64) {
	empty := p.Move(from, to, n)
	worth := p.Pockets[at(to)].Worth(3)
	if empty {
		p.Reset("none")
	}
	return p, empty, worth
}

//tealgo:method
func Several(a, b Tally, x, y uint64, list []Key, k Key) (Tally, uint64, uint64, bool, string, uint64, Tally, uint64) {
	place, found := find(list, k)
	text, third := last([3]uint64{x, y, 9}, name)
	low, high := spread([3]Tally{a, b, Low})
	return larger(a, b), larger(x, y), place, found, text, third, high - low, deck.Points([]deck.Card{{Suit: 1, Rank: 5}, {Rank: deck.Ace}})
}

//tealgo:readonly
func Constants(r Row, k Kind, t Text) (Row, Kind, Kind, string, uint64, [3]uint8) {
	const local = 3
	const half uint8 = local * 2
	r.turn()
	named := [...]uint8{2: half, 0: 'a'}
	return r, k.Next(), Fourth, t.Loud(), day, named
}

// Grow changes what its loops count to, and uses the name of a constant again
// behind the block that has it.
//
//tealgo:readonly
func Grow(n uint64) (uint64, uint64, uint64) {
	turns, limit := 0, n
	for i := 0; i < limit; i++ {
		if i%3 == 0 {
			limit++
		}
		turns++
	}
	once := 0
	for range n {
		n++
		once++
	}
	if turns > 3 {
		const step = 2
		turns *= step
	}
	step := once + 1
	return turns, once, step
}

//tealgo:readonly
func Count(first, end, step uint64) (uint64, uint64, uint64) {
	sum, i := 0, uint64(0)
	for i = first; i < end; i++ {
		if i == 7 {
			break
		}
		sum += i
	}
	turns := 0
	for j := 0; j < end; j += 4 {
		if j == step {
			continue
		}
		turns++
	}
	for range Narrow[uint8](step) {
		turns += 100
	}
	return sum, i, turns
}

//tealgo:readonly
func Digits(b bytes) (n uint64) {
	for i, c := range b {
		Assert(c >= '0' && c <= '9' && (i > 0 || c != '0'), "digits")
		n = n*10 + uint64(c-'0')
	}
	return n
}

// Stack grows and shrinks a list, whose text elements have their own lengths.
//
//tealgo:readonly
func Stack(words []string, more string) ([]string, string, uint64) {
	words = append(words, more, "end")
	top := words[len(words)-1]
	words, top = Pop(words)
	words[0] += top
	return words, top, len(words)
}

// Zeros declares variables without a value.
//
//tealgo:readonly
func Zeros() (Purse, []uint64, address, string, uint256, [4]uint32) {
	var (
		p    Purse
		list []uint64
		who  address
	)
	var s string
	var n uint256
	return p, list, who, s, n, [4]uint32{7, 8}
}

//tealgo:readonly
func Equal(p, q Pocket, x, y Key, s, t string) (bool, bool, bool) {
	return p == q, x != y, s == t || s == "forms"
}

//tealgo:readonly
func Leave(n uint64) uint64 {
	if n == 0 {
		panic("zero")
	}
	{
		inner := n * 2
		n += inner
	}
	for {
		if n%2 == 0 {
			return n
		}
		n++
	}
}

// second has two types, and the calls below differ only in the last one.
func second[A, B any](a A, b B) (B, uint64) { return b, len(Encode(b)) }

//tealgo:readonly
func Typed(n uint64, small uint8, text string) (uint8, uint64, string, uint64) {
	a, x := second(n, small)
	b, y := second(n, text)
	return a, x, b, y
}

//tealgo:clear
func Clear() bool {
	c := Tally(1)
	return larger(c.Double(), 1) == 2
}
