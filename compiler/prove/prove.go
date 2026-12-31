// Package prove checks that finished code does what its TGIR says. It runs both
// side by side on symbolic values and compares every operation that can fail,
// touches state or decides a path: the same operations, in the same order, on
// the same values, failing at the same place in the source. It knows nothing
// about the passes and shares two things with them: ir.Fold, and the list of
// harmless operations in avm.Pure.
//
// The remaining budget and the depth of the stack are not compared.
package prove

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// event is one step that both sides must take together.
type event struct {
	what string
	args []term
	span avm.Span
	note string      // assertion message
	log  string      // what a failure logs before
	res  []*ir.Value // only their types matter: a bool is zero or one
}

func (e event) same(o event) bool {
	return e.what == o.what && slices.Equal(e.args, o.args) && e.span == o.span && e.note == o.note && e.log == o.log
}

// side continues one side after an event. An operation takes its results, a
// decision takes the number of the way that it goes.
type side func(way int, results []term)

// frame is a position in the TGIR. Past the code of its block, at counts the
// cases of a match that did not apply.
type frame struct {
	block *ir.Block
	at    int
}

// place is a pair of positions.
type place struct {
	frames []frame // callers whose callee has no code of its own
	pc     int
}

func (p place) key() string {
	key := fmt.Sprint(p.pc)
	for _, f := range p.frames {
		key += fmt.Sprintf(" %p.%d", f.block, f.at)
	}
	return key
}

// local names a variable in the cells of a prover.
type local struct {
	fn   *ir.Func
	slot int
}

// state maps everything that either side can read to its value.
type state struct {
	values  map[int]term // by number of the *ir.Value or local
	stack   []term
	scratch map[int]term
	kinds   map[term]avm.Kind // learned by checks
	true    map[term]bool     // nonzero on this path
}

func (s *state) clone() *state {
	return &state{maps.Clone(s.values), slices.Clone(s.stack), maps.Clone(s.scratch), maps.Clone(s.kinds), maps.Clone(s.true)}
}

type prover struct {
	*terms
	code   []avm.Ins
	labels map[string]int
	pools  map[string][]string
	fn     map[*ir.Block]*ir.Func
	names  map[string]*ir.Func // by label
	named  map[string]bool     // scratch slots that the source uses
	wide   map[*ir.Value]bool  // used outside the defining block
	parts  map[part]*ir.Block
	todo   []*ir.Func
	proved map[*ir.Func]bool
	fixed  ir.Fixed

	base   *ir.Func // the function under proof
	places map[string]int
	cells  map[any]int
	seen   map[int]*state
	work   []work

	place
	*state
	id    int  // of the last visited place
	fresh int  // unknowns made since
	ran   int  // instructions since then
	ahead bool // see fails
}

type work struct {
	place
	state *state
}

// pushes tells the kind of the constants that an instruction holds.
var pushes = map[string]avm.Kind{"pushint": avm.Word, "pushints": avm.Word, "intcblock": avm.Word,
	"pushbytes": avm.Bytes, "pushbytess": avm.Bytes, "bytecblock": avm.Bytes}

// Check compares code with entry and every private function that code calls. A
// fixed parameter is one that the code does without. Its function is compared
// with the constant in its place, and every call in entry has to give it.
func Check(entry *ir.Func, code []avm.Ins, fixed ir.Fixed) error {
	p := &prover{terms: &terms{ids: map[string]term{}}, code: code, labels: map[string]int{}, pools: map[string][]string{},
		fn: map[*ir.Block]*ir.Func{}, names: map[string]*ir.Func{}, named: map[string]bool{}, wide: map[*ir.Value]bool{}, parts: map[part]*ir.Block{}, proved: map[*ir.Func]bool{entry: true}, fixed: fixed, todo: []*ir.Func{entry}}
	for i, in := range code {
		if in.Label != "" {
			p.labels[in.Label] = i
		}
		// The program must not reach a constant before its block.
		if in.Op == "intcblock" || in.Op == "bytecblock" {
			if i > 1 || p.pools[in.Op] != nil {
				return fmt.Errorf("%s at instruction %d", in.Op, i)
			}
			p.pools[in.Op] = in.Imm
		}
		switch in.Op {
		case "b", "bz", "bnz", "callsub":
			if len(in.Imm) != 1 {
				return fmt.Errorf("%s with %d targets at instruction %d", in.Op, len(in.Imm), i)
			}
		}
		if kind := pushes[in.Op]; kind != 0 {
			for _, imm := range in.Imm {
				if !plain(kind, imm) {
					return fmt.Errorf("%s of %.80q at instruction %d", in.Op, imm, i)
				}
			}
		}
	}
	p.index(entry)
	for len(p.todo) > 0 {
		f := p.todo[0]
		p.todo = p.todo[1:]
		if err := p.function(f); err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
	}
	return nil
}

func (p *prover) index(f *ir.Func) {
	for _, slot := range f.Keep {
		p.named[slot] = true
	}
	if p.fn[f.Blocks[0]] != nil {
		return
	}
	if !f.Entry {
		p.names["f_"+f.Name] = f
	}
	where := map[*ir.Value]*ir.Block{}
	for _, b := range f.Blocks {
		p.fn[b] = f
		for _, v := range b.Params {
			where[v] = b
		}
		for _, in := range b.Code {
			for _, v := range in.Res {
				where[v] = b
			}
		}
	}
	for _, b := range f.Blocks {
		use := func(vs []*ir.Value) {
			for _, v := range vs {
				p.wide[v] = p.wide[v] || where[v] != b
			}
		}
		for _, in := range b.Code {
			use(in.Args)
			switch in.Op {
			case ir.OpCall:
				p.index(in.Callee)
			case "load", "store":
				p.named[in.Imm[0]] = true
			}
		}
		use(b.Args)
	}
}

func (p *prover) function(f *ir.Func) error {
	p.base, p.places, p.seen = f, map[string]int{}, map[int]*state{}
	p.cells = map[any]int{}
	start := work{place{frames: []frame{{f.Blocks[0], 0}}}, &state{map[int]term{}, nil, map[int]term{}, map[term]avm.Kind{}, map[term]bool{}}}
	if !f.Entry {
		at, ok := p.labels["f_"+f.Name]
		if !ok {
			return fmt.Errorf("no code")
		}
		start.pc = at
		for i, v := range f.Params {
			if c, ok := p.fixed[f][i]; ok {
				start.state.values[p.cell(local{f, v.Slot})] = p.constant(v.Type.Kind(), c.String())
				continue
			}
			t := p.unknown(-1, fmt.Sprintf("%s.%d", f.Name, i), v.Type.Kind(), v.Type == ir.Bool)
			start.state.values[p.cell(local{f, v.Slot})] = t
			start.state.stack = append(start.state.stack, t)
		}
	}
	p.work = []work{start}
	for len(p.work) > 0 {
		// The first place of the code goes first, with all states that wait for
		// it. Otherwise the code behind a join runs again for each way to it.
		first := slices.MinFunc(p.work, func(a, b work) int { return cmp.Compare(a.pc, b.pc) }).key()
		var rest []work
		run := false
		for _, w := range p.work {
			if w.key() != first {
				rest = append(rest, w)
				continue
			}
			fresh, err := p.visit(w)
			if err != nil {
				return err
			}
			run = run || fresh
		}
		if p.work = rest; !run {
			continue
		}
		p.ran = 0
		passed := map[string]bool{}
		for done := false; !done; {
			at := p.pc
			var err error
			if done, err = p.step(); err != nil {
				b := p.top()
				return fmt.Errorf("b%d and instruction %d: %w", b.block.ID, p.pc, err)
			}
			// A loop with a known count would run in full. Merge its rounds.
			if !done && p.pc <= at {
				key := p.place.key()
				if done = passed[key]; done {
					p.work = append(p.work, work{p.place, p.state})
				}
				passed[key] = true
			}
		}
	}
	return nil
}

// visit merges a state into what is known at its place. It reports whether the
// place needs another run.
func (p *prover) visit(w work) (bool, error) {
	key := w.key()
	id, ok := p.places[key]
	if !ok {
		id = len(p.places)
		p.places[key] = id
	}
	old := p.seen[id]
	changed := old == nil
	if old == nil {
		p.seen[id] = w.state
	} else {
		merged, more, err := p.merge(id, old, w.state)
		if err != nil {
			return false, err
		}
		p.seen[id], changed = merged, more
	}
	p.place, p.state, p.id, p.fresh = w.place, p.seen[id].clone(), id, 0
	p.frames = slices.Clone(w.frames)
	return changed, nil
}

// merge keeps what two states agree on. Where they differ, entries that were
// equal in both stay equal to each other: they get a common unknown value.
func (p *prover) merge(id int, old, new *state) (*state, bool, error) {
	if len(old.stack) != len(new.stack) {
		return nil, false, fmt.Errorf("stack height %d joins %d", len(new.stack), len(old.stack))
	}
	out := &state{map[int]term{}, make([]term, len(old.stack)), map[int]term{}, map[term]avm.Kind{}, map[term]bool{}}
	m := merger{p, id, map[[2]term]term{}}
	type entry struct {
		a, b term
		set  func(term)
	}
	var list []entry
	for i, t := range old.stack {
		list = append(list, entry{t, new.stack[i], func(t term) { out.stack[i] = t }})
	}
	for _, x := range []struct{ old, new, out map[int]term }{{old.values, new.values, out.values}, {old.scratch, new.scratch, out.scratch}} {
		for _, k := range slices.Sorted(maps.Keys(x.old)) {
			if n, ok := x.new[k]; ok {
				list = append(list, entry{x.old[k], n, func(t term) { x.out[k] = t }})
			}
		}
	}
	// Unknowns of an earlier merge come first and keep their names. Terms built
	// from others come last and keep their form, each behind its own parts, which
	// have smaller numbers: the source can hold x != 0 where the code has x.
	rank := func(e entry) int {
		if m.stale(e.a) && p.list[e.a].op[0] == '?' {
			return 0
		}
		return 1 + min(len(p.list[e.a].args), 1)
	}
	slices.SortStableFunc(list, func(x, y entry) int {
		if r := rank(x); r != rank(y) || r < 2 {
			return r - rank(y)
		}
		return cmp.Compare(x.a, y.a)
	})
	changed := len(list) != len(old.stack)+len(old.values)+len(old.scratch)
	for _, e := range list {
		t, ok := m.match(e.a, e.b)
		if !ok {
			t = e.a
			flag := p.list[e.a].flag && p.list[e.b].flag
			if rank(e) > 0 || m.taken(t) || p.list[t].flag != flag {
				t = p.unknown(id, fmt.Sprintf("%d/%d", e.a, e.b), avm.Any, flag)
			}
			m.pairs[[2]term{e.a, e.b}] = t
			if k := p.kind(old, e.a); k == p.kind(new, e.b) && k != avm.Any {
				out.kinds[t] = k
			}
		}
		changed = changed || t != e.a
		e.set(t)
	}
	for t, k := range old.kinds {
		if new.kinds[t] == k && !m.stale(t) {
			out.kinds[t] = k
		}
	}
	for _, t := range slices.Sorted(maps.Keys(old.true)) {
		for _, u := range slices.Sorted(maps.Keys(new.true)) {
			if v, ok := m.match(t, u); ok {
				out.true[v] = true
			}
		}
	}
	for t := range old.kinds {
		changed = changed || out.kinds[t] != old.kinds[t]
	}
	for t := range old.true {
		changed = changed || !out.true[t]
	}
	return out, changed, nil
}

// merger finds one term for a value that has two on different paths.
type merger struct {
	*prover
	id    int
	pairs map[[2]term]term
}

// stale reports a value that arose at this place in an earlier round. It is
// not the current one.
func (m merger) stale(t term) bool { return m.list[t].places[m.id] }

func (m merger) taken(t term) bool {
	for _, u := range m.pairs {
		if t == u {
			return true
		}
	}
	return false
}

func (m merger) match(a, b term) (term, bool) {
	if t, ok := m.pairs[[2]term{a, b}]; ok {
		return t, true
	}
	if a == b && !m.stale(a) {
		return a, true
	}
	x, y := m.list[a], m.list[b]
	if x.flag && y.flag {
		if t, ok := m.pairs[[2]term{m.not(a), m.not(b)}]; ok {
			return m.not(t), true
		}
	}
	if x.op != y.op || len(x.args) == 0 || len(x.args) != len(y.args) {
		return 0, false
	}
	orders := [][]term{y.args}
	name, _, _ := strings.Cut(x.op, ".")
	if commutes[name] {
		orders = append(orders, []term{y.args[1], y.args[0]})
	}
	for _, order := range orders {
		args, ok := make([]term, len(x.args)), true
		for i := range args {
			if ok {
				args[i], ok = m.match(x.args[i], order[i])
			}
		}
		if !ok {
			continue
		}
		if commutes[name] {
			slices.Sort(args)
		}
		return m.add(node{op: x.op, args: args, kind: x.kind, flag: x.flag}), true
	}
	return 0, false
}

// cell numbers what the TGIR can read, in order of first use.
func (p *prover) cell(k any) int {
	n, ok := p.cells[k]
	if !ok {
		n = len(p.cells)
		p.cells[k] = n
	}
	return n
}

func (p *prover) kind(s *state, t term) avm.Kind {
	if k := p.list[t].kind; k != avm.Any {
		return k
	}
	if k, ok := s.kinds[t]; ok {
		return k
	}
	if n := p.list[t]; n.op == "select.0" { // the kinds of both values can be learned later
		if k := p.kind(s, n.args[0]); k == p.kind(s, n.args[1]) {
			return k
		}
	}
	return avm.Any
}
