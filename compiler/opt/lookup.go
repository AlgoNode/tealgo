package opt

import (
	"slices"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// Lookup says how a program may find the case for its first argument.
type Lookup struct {
	Label int  // units that match takes for each label. A cheaper lookup needs some
	Force bool // take the cheaper lookup wherever it saves units
	Clear int  // bytes of the clear program, which shares the pages
}

// The most bytes that one unit is worth, on average over the cases of a match.
const (
	auto   = 2
	forced = 8
)

func (l Lookup) price() int {
	if l.Force {
		return forced
	}
	return auto
}

// pages counts the program pages with an approval program of n bytes.
func (l Lookup) pages(n int) int { return (n + l.Clear + avm.PageBytes - 1) / avm.PageBytes }

// plan chooses a bucket by a bit of the selector, or by the rest of one of its
// bytes. The buckets hold numbers of cases.
type plan struct {
	at      int // position of the bit or byte
	by      int // divisor of the byte, or zero for a bit
	buckets [][]int
	bytes   int // estimate for the added code
	saved   int // units, for all cases together
}

func (p *plan) bucket(selector string) int {
	if p.by == 0 {
		return int(selector[p.at/8]>>(7-p.at%8)) & 1
	}
	return int(selector[p.at]) % p.by
}

// search is a match on the first argument.
type search struct {
	block *ir.Block
	traps bool // a miss fails and does nothing else
}

func (s search) miss() *ir.Block { return s.block.To[len(s.block.Cases)] }

// searches lists the matches of an entry on the first argument, alone or with
// more bytes behind it.
func searches(f *ir.Func) []search {
	var all []search
	def := definitions(f)
	for _, b := range f.Blocks {
		if b.Exit != ir.Match {
			continue
		}
		d := def[b.Args[0]]
		if d != nil && d.Op == "concat" {
			d = def[d.Args[0]]
		}
		if d != nil && d.Op == "txna" && slices.Equal(d.Imm, []string{"ApplicationArgs", "0"}) {
			s := search{block: b}
			s.traps = len(s.miss().Code) == 0 && s.miss().Exit == ir.Trap && s.miss().Log == ""
			all = append(all, s)
		}
	}
	return all
}

// plan tries every bit and byte with every divisor. It returns the plan that is
// worth the most at a price in bytes for each unit, or nil.
func (s search) plan(l Lookup, price int) *plan {
	n, size, wide := len(s.block.Cases), 4, 0
	for _, c := range s.block.Cases {
		size, wide = min(size, len(c.Data)), max(wide, len(c.Data))
	}
	if !s.traps && size != wide {
		return nil // one test of the length would not do
	}
	var best *plan
	try := func(p *plan) {
		p.buckets = make([][]int, max(2, p.by))
		for i, c := range s.block.Cases {
			at := p.bucket(c.Data)
			p.buckets[at] = append(p.buckets[at], i)
		}
		if s.weigh(p, l.Label) && (l.Force || p.bytes <= price*p.saved/n) &&
			(best == nil || price*p.saved-n*p.bytes > price*best.saved-n*best.bytes) {
			best = p
		}
	}
	for at := range 8 * size {
		try(&plan{at: at})
	}
	for at := range size {
		for by := 3; by <= min(2*n, avm.MaxLabels); by++ {
			try(&plan{at: at, by: by})
		}
	}
	return best
}

// weigh compares the instructions of a plan with those of one match. It
// reports whether some case gets cheaper and none dearer.
func (s search) weigh(p *plan, label int) bool {
	units := 2 + 2 + 1 // store, load, position, read, jump
	p.bytes = 2 + 2 + 1 + 1 + 1 + 2
	if !s.traps { // load, length, constant, comparison, jump
		p.bytes, units = p.bytes+8, units+5
	}
	if p.by > 0 {
		p.bytes, units = p.bytes+3+2*len(p.buckets), units+2
	}
	one := 2 + label*len(s.block.Cases) // constants and match
	for _, bucket := range p.buckets {
		k, cost := len(bucket), 0
		switch k {
		case 0:
			continue
		case 1: // load, constant, comparison, jump
			p.bytes, cost = p.bytes+3, units+4
		default: // load, constants, match, miss
			p.bytes, cost = p.bytes+7, units+3+label*k
		}
		if cost > one {
			return false
		}
		p.saved += k * (one - cost)
	}
	p.bytes -= 5 // the one match
	return p.saved > 0
}

// lookup gives the matches on the first argument buckets with smaller matches,
// where a plan is worth its price. It returns the units saved, on average over
// the cases of each match. The proof does not know the plan. It computes from
// the finished code where each case goes.
func lookup(f *ir.Func, l Lookup, price int) (saved float64) {
	for _, s := range searches(f) {
		p := s.plan(l, price)
		if p == nil {
			continue
		}
		saved += float64(p.saved) / float64(len(s.block.Cases))
		s.split(f, p)
	}
	return saved
}

func (s search) split(f *ir.Func, p *plan) {
	b, subject, miss := s.block, s.block.Args[0], s.miss()
	in := func(x ir.Instr, t ir.Type) *ir.Value {
		x.Span, x.Note, x.Res = b.Span, b.Note, []*ir.Value{{Type: t}}
		if s.traps {
			x.Span = miss.Span // reading a short argument fails like a miss
		}
		b.Code = append(b.Code, &x)
		return x.Res[0]
	}
	number := func(n int) *ir.Value {
		return in(ir.Instr{Op: ir.OpConst, Const: ir.Const{Type: ir.Uint, Word: uint64(n)}}, ir.Uint)
	}
	to, cases, size := b.To, b.Cases, len(b.Cases[0].Data)
	if !s.traps { // an argument of another length misses before a byte is read
		long := in(ir.Instr{Op: "len", Args: []*ir.Value{subject}}, ir.Uint)
		same := in(ir.Instr{Op: "==", Args: []*ir.Value{long, number(size)}}, ir.Bool)
		next := &ir.Block{Span: b.Span, Note: b.Note}
		b.Exit, b.Args, b.Cases, b.To = ir.Branch, []*ir.Value{same}, nil, []*ir.Block{next, miss}
		f.Blocks = append(f.Blocks, next)
		b = next
	}
	read := "getbyte"
	if p.by == 0 {
		read = "getbit"
	}
	text := ""
	if s.traps {
		text = miss.Text // of a panic
	}
	way := in(ir.Instr{Op: read, Args: []*ir.Value{subject, number(p.at)}, Message: text}, ir.Uint)
	if p.by > 0 {
		way = in(ir.Instr{Op: "%", Args: []*ir.Value{way, number(p.by)}, Message: text}, ir.Uint)
	}
	b.Exit, b.Args, b.Cases, b.To = ir.Match, []*ir.Value{way}, nil, nil
	for i, bucket := range p.buckets {
		x := &ir.Block{Exit: ir.Match, Args: []*ir.Value{subject}, Span: b.Span, Note: b.Note}
		for _, k := range bucket {
			x.Cases, x.To = append(x.Cases, cases[k]), append(x.To, to[k])
		}
		if x.To = append(x.To, miss); len(bucket) == 0 {
			x = miss
		} else {
			f.Blocks = append(f.Blocks, x)
		}
		b.To, b.Cases = append(b.To, x), append(b.Cases, ir.Const{Type: ir.Uint, Word: uint64(i)})
	}
	b.To = append(b.To, miss)
	if p.by == 0 {
		b.Exit, b.Cases, b.To = ir.Branch, nil, []*ir.Block{b.To[1], b.To[0]}
	}
}
