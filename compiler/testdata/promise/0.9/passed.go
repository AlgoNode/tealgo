// Package passed hands transactions of the group to private functions. The
// lengths of its texts and the names of its storage are constant expressions.
//
//tealgo:app global=3,1 local=1,0
package passed

const prefix = "shop:"
const size = len(prefix) + 8
const short = uint8(len(prefix + "ab"))
const long = len(prefix) > 4 && len("") == 0

var total = Global[uint64](prefix + "t")
var last = Global[bytes](FromHex("00ff") + "l")
var kinds = GlobalMap[uint8, uint64](prefix + "k" + "/")
var seen = Local[uint64](bytes("se") + "en")
var paid = BoxMap[address, uint64](prefix)

type Row struct {
	Name [len(prefix)]byte
	N    uint64
}

type Sale struct {
	Price uint64
}

// kept takes every transaction.
func kept(t txn) uint64 {
	Assert(t.RekeyTo == Zero() && t.CloseRemainderTo == Zero(), "rekey or close")
	return t.TypeEnum
}

func amount(p pay, least uint64) uint64 {
	Assert(p.Receiver == app.Address, "receiver")
	Assert(p.Amount >= least, "amount")
	return p.Amount + kept(p)
}

func units(tokens axfer) uint64 { return tokens.AssetAmount*10 + kept(tokens) }

func both[T any](x T, p pay, tokens axfer) (T, uint64) { return x, amount(p, 1) + units(tokens) }

func (s Sale) Fits(p pay) bool { return p.Amount == s.Price }

func (s *Sale) Raise(t txn, by uint64) uint64 {
	s.Price += by + t.Fee
	return s.Price
}

//tealgo:bare create NoOp
func Create() {}

//tealgo:bare call OptIn
func Join() { seen = size }

//tealgo:method
func Buy(p pay) uint64 {
	n := amount(p, 5)
	total = total.GetOr(0) + n
	last = p.Note
	paid[p.Sender] = n
	return total
}

//tealgo:method
func Swap(p pay, tokens axfer) (bool, uint64) {
	on, n := both(true, p, tokens)
	kinds[uint8(4)] = n
	return on, n
}

// Sum calls one function for each transaction before this one.
//
//tealgo:method
func Sum() uint64 {
	n := 0
	for i := range txn.GroupIndex {
		n = n*10 + kept(Group(i))
	}
	return n
}

//tealgo:method
func Price(p pay, any txn, i uint64) (bool, uint64, uint64) {
	s := Sale{Price: 1}
	h := Group(i)
	a := s.Raise(any, s.Raise(h, 2))
	b := s.Raise(Group(s.Raise(p, 1)%2), s.Raise(p, 1))
	return Sale{Price: 7}.Fits(p), a, b
}

//tealgo:readonly
func Sizes(n uint64) (uint64, uint8, bool, Row, uint64) {
	const two = len(prefix + prefix)
	r := Row{N: two}
	r.Name[4] = 9
	switch n {
	case len(prefix):
		n = 1
	case len(prefix) + 1, 20:
		n = 2
	}
	return size, short, long, r, n
}

//tealgo:clear
func Clear() bool { return true }
