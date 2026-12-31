package front

import (
	"maps"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file decides whether every approval of a signature program depends on a
// field: with all else unchanged, another value of the field is rejected.
//
// explore follows all paths with symbolic values, through locals, scratch,
// helpers and loops, into a graph whose nodes are the tests on the way. A test
// that is computed from the field can go another way for another value of it, so
// one good way is enough. At any other test all ways must be good. Rejecting is
// good, accepting is not. Reads that no test uses do not appear at all.
//
// Where it cannot follow, it forgets the field and so rejects the program. It
// takes for granted that a test computed from a field can fail, apart from the
// cases in term, limit and learn.
//
// gtxns with exactly the value of txn GroupIndex reads the signed transaction,
// so it is the same term as txn. All other reads by index are of a member that
// can be another one, and so is a read that no path reaches.
//
// The static checks follow the paths of an application the same way, with their
// own fields and other limits, see watch. They forget in the other direction:
// where they cannot follow, they report nothing.

const (
	mostStates = 64      // at one place, before those with the same flags and risky values are merged, and then all
	mostNodes  = 1 << 17 // in one program
)

// term is a symbolic value. Equal terms are the same pointer.
type term struct {
	id    int
	op    string
	args  []*term
	risks uint // the fields that it is computed from, one bit for each risk
	word  *ir.Const
	most  uint64 // no word is larger
	vague bool   // stands for a value that can differ from one time to the next
	hash  *term  // it is this hash or a piece of it, see measure
	width uint64 // the length of that

	open   bool // it depends on something that the sender chooses
	argued bool // it depends on an argument
}

// test is a decision on the way through the program, or has one way to go.
type test struct {
	risks    uint
	exact    uint      // the risks that count only if the way unequal is good
	odd      int       // which way that is
	alone    []uint    // for each way the risks that it settles if it is good, or nil if any good way does, see ends
	settled  uint      // risks that the tests before an accept settle, see agree
	met      uint      // risks that the code before the test settles without one
	pays     uint      // amounts that this code reads
	concerns []concern // what the code before the test relies on
	to       []*test
	accept   *ir.Block
	clear    int      // the way without local state of the caller, from one
	span     avm.Span // of the test
}

// frame is a function that runs or waits for a call. Its values belong to
// *ir.Value and to the slots of locals.
type frame struct {
	fn     *ir.Func
	block  *ir.Block
	at     int
	values map[any]*term
}

// point is an instruction of a block, or its end.
type point struct {
	block *ir.Block
	at    int
}

type route struct {
	frames  []frame // the last one runs
	scratch map[any]*term
	truth   map[any]*term  // outcomes of tests on risky fields, as constants
	facts   map[*term]bool // tests with the answer yes that can settle a value of the sender
	fixed   map[*term]bool // the values that they make known, see judge
	signed  bool           // and whether a known key has signed the transaction
	steered bool           // the sender has chosen between two ways
}

// spot is one place with the states in which paths come there.
type spot struct {
	seen   map[string]*test
	merged map[string]*merged // by the values that must stay apart
}

type merged struct {
	state *route
	node  *test
}

type explorer struct {
	members  bool               // some code may read another group member
	reads    map[*ir.Func]bool  // code that reads a member, itself or in a call
	own      map[*ir.Instr]bool // these reads, true after a path where it is the signed one
	place    *term              // of the signed transaction in the group, once read
	copies   map[any][]any      // where a value, local, scratch slot or result is copied to
	sources  map[any]int        // how many copies come there
	mixed    map[any]bool       // what one of several copies may have given
	entry    *test
	terms    map[string]*term
	places   map[string]*spot
	needed   map[point][]any
	ends     map[*ir.Func]map[*ir.Block]map[any]bool
	harmless map[*ir.Func]bool
	argued   uint            // the risks with a test against something that the sender chooses
	far      bool            // some code may read another member at any place, not at a fixed distance
	paces    map[string]bool // these distances
	repeat   bool            // for openRepeats
	numbers  map[*ir.Block]int
	nodes    int
	todo     []func()

	watch  *watch // of the static checks, nil for a signature program
	states int    // see mostStates
	most   int    // see mostNodes
}

func explore(entry *ir.Func) *explorer { return exploreFor(entry, false) }

// exploreFor also looks for what openRepeats needs, if repeat is set.
func exploreFor(entry *ir.Func, repeat bool) *explorer {
	x := newExplorer(entry, nil, repeat)
	x.follow(&route{frames: []frame{{fn: entry, block: entry.Blocks[0], values: map[any]*term{}}}})
	for _, own := range x.own {
		x.members, x.far = x.members || !own, x.far || !own // no path came to it
	}
	return x
}

func newExplorer(entry *ir.Func, w *watch, repeat bool) *explorer {
	x := &explorer{terms: map[string]*term{}, places: map[string]*spot{}, needed: map[point][]any{},
		ends: map[*ir.Func]map[*ir.Block]map[any]bool{}, harmless: map[*ir.Func]bool{}, numbers: map[*ir.Block]int{}, reads: map[*ir.Func]bool{}, paces: map[string]bool{}, own: map[*ir.Instr]bool{},
		copies: map[any][]any{}, sources: map[any]int{}, mixed: map[any]bool{}, watch: w, repeat: repeat, states: mostStates, most: mostNodes}
	x.survey(entry)
	for to, n := range x.sources {
		if n > 1 {
			x.mix(to)
		}
	}
	return x
}

// follow explores all paths from the place of p.
func (x *explorer) follow(p *route) {
	x.entry = x.visit(p)
	for len(x.todo) > 0 {
		next := x.todo[len(x.todo)-1]
		x.todo = x.todo[:len(x.todo)-1]
		next()
	}
}

// keeper is a local of a function or, below zero, one of its results.
type keeper struct {
	fn   *ir.Func
	slot int
}

// copied records that one value can become another.
func (x *explorer) copied(from, to any) {
	x.copies[from] = append(x.copies[from], to)
	x.sources[to]++
}

func (x *explorer) mix(k any) {
	if !x.mixed[k] {
		x.mixed[k] = true
		for _, to := range x.copies[k] {
			x.mix(to)
		}
	}
}

// trace records the copies of an instruction. Several calls of a function are no
// merge of its parameters, because each path knows its own call.
func (x *explorer) trace(f *ir.Func, in *ir.Instr) {
	switch in.Op {
	case ir.OpGet:
		x.copied(keeper{f, in.Local.Slot}, in.Res[0])
	case ir.OpSet:
		x.copied(in.Args[0], keeper{f, in.Local.Slot})
	case "store":
		x.copied(in.Args[0], in.Imm[0])
	case "load":
		x.copied(in.Imm[0], in.Res[0])
	case ir.OpView, ir.OpCheck:
		x.copied(in.Args[0], in.Res[0])
	case "select":
		x.copied(in.Args[0], in.Res[0])
		x.copied(in.Args[1], in.Res[0])
	case ir.OpCall:
		for i, l := range in.Callee.Params {
			x.copies[in.Args[i]] = append(x.copies[in.Args[i]], keeper{in.Callee, l.Slot})
		}
		for i, v := range in.Res {
			x.copied(keeper{in.Callee, -1 - i}, v)
		}
	}
}

// survey finds the functions whose calls cannot matter: they can return, read
// no risky field and leave scratch alone.
func (x *explorer) survey(f *ir.Func) bool {
	if ok, done := x.harmless[f]; done {
		return ok
	}
	ok := slices.ContainsFunc(f.Blocks, func(b *ir.Block) bool { return b.Exit == ir.Return })
	for _, l := range f.Params {
		x.sources[keeper{f, l.Slot}]++
	}
	for _, b := range f.Blocks {
		switch b.Exit {
		case ir.Jump:
			for i, v := range b.To[0].Params {
				x.copied(b.Args[i], v)
			}
		case ir.Return:
			for i, v := range b.Args {
				x.copied(v, keeper{f, -1 - i})
			}
		}
		for _, in := range b.Code {
			x.trace(f, in)
			if strings.HasPrefix(in.Op, "gtxn") {
				x.own[in], x.reads[f] = false, true
			}
			ok = ok && (!x.repeat || limits(in.Op, in) == 0) && in.Op != "load" && in.Op != "store" && !strings.HasPrefix(in.Op, "arg") && (in.Op != "txn" || risky(in.Imm[0]) == 0 && in.Imm[0] != "TxID")
			if in.Op == ir.OpCall {
				ok = x.survey(in.Callee) && ok
				x.reads[f] = x.reads[f] || x.reads[in.Callee]
			}
		}
	}
	if x.watch != nil {
		ok = x.dull(f)
	}
	x.harmless[f] = ok
	return ok
}

func risky(field string) uint {
	for i, r := range risks {
		if r.field == field {
			return 1 << i
		}
	}
	return 0
}

// live lists what a function still reads from an instruction on, in a fixed
// order.
func (x *explorer) live(f *ir.Func, b *ir.Block, at int) []any {
	name := point{b, at}
	if list, ok := x.needed[name]; ok {
		return list
	}
	before := func(b *ir.Block, at int, live map[any]bool) map[any]bool {
		live = maps.Clone(live)
		if live == nil {
			live = map[any]bool{}
		}
		for _, v := range b.Args {
			live[v] = true
		}
		for i := len(b.Code) - 1; i >= at; i-- {
			in := b.Code[i]
			for _, v := range in.Res {
				delete(live, v)
			}
			for _, v := range in.Args {
				live[v] = true
			}
			switch in.Op {
			case ir.OpSet:
				delete(live, in.Local.Slot)
			case ir.OpGet:
				live[in.Local.Slot] = true
			}
		}
		return live
	}
	if x.ends[f] == nil {
		ends := map[*ir.Block]map[any]bool{}
		for again := true; again; {
			again = false
			for i := len(f.Blocks) - 1; i >= 0; i-- {
				b, all := f.Blocks[i], map[any]bool{}
				for _, to := range b.To {
					maps.Copy(all, before(to, 0, ends[to]))
					for _, p := range to.Params {
						delete(all, p)
					}
				}
				again = again || len(all) != len(ends[b])
				ends[b] = all
			}
		}
		x.ends[f] = ends
	}
	order := func(k any) int {
		if v, ok := k.(*ir.Value); ok {
			return v.ID
		}
		return -1 - k.(int)
	}
	list := slices.SortedFunc(maps.Keys(before(b, at, x.ends[f][b])), func(a, b any) int { return order(a) - order(b) })
	x.needed[name] = list
	return list
}

func (p *route) clone() *route {
	c := &route{slices.Clone(p.frames), maps.Clone(p.scratch), maps.Clone(p.truth), p.facts, p.fixed, p.signed, p.steered} // nothing changes facts and fixed in place
	for i, f := range c.frames {
		c.frames[i].values = maps.Clone(f.values)
	}
	return c
}

// number gives each block its own.
func (x *explorer) number(b *ir.Block) int {
	n, ok := x.numbers[b]
	if !ok {
		n = len(x.numbers)
		x.numbers[b] = n
	}
	return n
}

// nameOf tells the keys of values, scratch and truth apart.
func nameOf(k any) string {
	switch k := k.(type) {
	case int: // a slot of a local
		return strconv.Itoa(k)
	case *ir.Value:
		return "v" + strconv.Itoa(k.ID)
	case *term:
		return "t" + strconv.Itoa(k.id)
	}
	return "s" + k.(string)
}

// visit returns the test that follows at the place of p.
func (x *explorer) visit(p *route) *test {
	var where, state, apart []byte
	add := func(to *[]byte, numbers ...int) {
		for _, n := range numbers {
			*to = append(strconv.AppendInt(*to, int64(n), 36), ' ')
		}
	}
	for i, f := range p.frames {
		add(&where, x.number(f.block), f.at)
		kept := map[any]*term{}
		for _, k := range x.live(f.fn, f.block, f.at) {
			if t := f.values[k]; t != nil { // the results of a call are missing
				kept[k] = t
				add(&state, t.id)
				if t.risks != 0 || t.word != nil && t.word.Type == ir.Bool {
					apart = append(append(apart, nameOf(k)...), ' ')
					add(&apart, i, t.id)
				}
			}
		}
		p.frames[i].values = kept
	}
	for _, m := range []map[any]*term{p.scratch, p.truth} {
		var ids []string
		for k, t := range m {
			ids = append(ids, nameOf(k)+"="+strconv.Itoa(t.id))
		}
		slices.Sort(ids)
		state = append(state, strings.Join(ids, " ")...)
		state = append(state, ';')
	}
	var fixed []int
	for t := range p.facts {
		fixed = append(fixed, t.id)
	}
	slices.Sort(fixed)
	add(&state, fixed...)
	if p.steered {
		state = append(state, '!')
	}
	at := x.places[string(where)]
	if at == nil {
		at = &spot{map[string]*test{}, map[string]*merged{}}
		x.places[string(where)] = at
	}
	if n := at.seen[string(state)]; n != nil {
		return n
	}
	x.nodes++
	n := &test{}
	if x.nodes > x.most && x.watch != nil {
		x.watch.lost = true
		return n
	}
	if x.nodes > x.most {
		n.accept = p.frames[0].block // too large to tell
		x.members, x.far = x.members || len(x.own) > 0, x.far || len(x.own) > 0
		return n
	}
	if len(at.seen) < x.states {
		at.seen[string(state)] = n
	} else {
		if len(at.merged) >= x.states && at.merged[string(apart)] == nil {
			apart = nil
		}
		if m := at.merged[string(apart)]; m == nil {
			at.merged[string(apart)] = &merged{p.clone(), n}
		} else if x.merge(m.state, p, string(where)+";"+string(apart)) {
			m.node = n
			p = m.state.clone()
		} else {
			return m.node
		}
	}
	x.todo = append(x.todo, func() { x.run(p, n) })
	return n
}

// merge adds the values of p to those of m and tells whether m changed. What
// differs keeps only the fields that both are computed from.
func (x *explorer) merge(m, p *route, where string) bool {
	changed := false
	join := func(name string, a, b map[any]*term, drop bool) {
		for k, t := range a {
			o := b[k]
			switch {
			case o == t:
			case o == nil || drop:
				delete(a, k)
				changed = true
			case x.watch == nil:
				if both := x.joined(where+name+nameOf(k), m, p, t, o); both != t {
					a[k], changed = both, true
				}
			case t.op == "any" && t.risks == o.risks:
			case t.op == "any" && o.risks&^t.risks == 0:
			default:
				a[k] = x.make("any", where+name+nameOf(k), t.risks|o.risks, true)
				changed = true
			}
		}
	}
	for i, f := range m.frames {
		join(" "+strconv.Itoa(i)+" ", f.values, p.frames[i].values, false)
	}
	join("scratch ", m.scratch, p.scratch, false)
	join("", m.truth, p.truth, true)
	if p.steered && !m.steered {
		m.steered, changed = true, true
	}
	kept := maps.Clone(m.facts)
	maps.DeleteFunc(kept, func(t *term, _ bool) bool { return !p.facts[t] })
	if len(kept) < len(m.facts) {
		m.prove(kept)
		changed = true
	}
	return changed
}

// make returns the term of an operation. The name tells all that it depends on.
func (x *explorer) make(op, name string, risks uint, vague bool, args ...*term) *term {
	key := append(make([]byte, 0, 64), op...)
	key = strconv.AppendUint(append(append(append(key, ' '), name...), ' '), uint64(risks), 36)
	for _, a := range args {
		key = strconv.AppendInt(append(key, ' '), int64(a.id), 36)
	}
	if vague && x.watch != nil { // what a write may have changed is another value
		key = append(key, '~')
	}
	t := x.terms[string(key)]
	if t == nil {
		t = &term{id: len(x.terms), op: op, args: args, risks: risks, most: math.MaxUint64, vague: vague, open: given(op), argued: op == "any" || strings.HasPrefix(op, "arg") || strings.HasPrefix(op, "load")}
		for _, a := range args {
			t.open, t.argued = t.open || a.open, t.argued || a.argued
		}
		x.terms[string(key)] = t
	}
	return t
}

func (x *explorer) constant(c ir.Const) *term {
	t := x.make(ir.OpConst, string(c.Type)+" "+strconv.FormatUint(c.Word, 10)+" "+c.Data, 0, false)
	t.word, t.most = &c, c.Word
	return t
}

func (x *explorer) flag(on bool) *term {
	c := ir.Const{Type: ir.Bool}
	if on {
		c.Word = 1
	}
	return x.constant(c)
}

// is tells whether t is the number n, as a word or as bytes.
func (t *term) is(n uint64) bool {
	switch {
	case t.word == nil:
		return false
	case t.word.Type.Kind() == avm.Word:
		return t.word.Word == n
	}
	v := new(big.Int).SetBytes([]byte(t.word.Data))
	return v.IsUint64() && v.Uint64() == n
}

func (x *explorer) not(t *term) *term {
	if t.word != nil {
		return x.flag(t.word.Word == 0)
	}
	if t.op == "not" {
		return t.args[0]
	}
	n := x.make("not", "", t.risks, t.vague, t)
	n.most = 1
	return n
}

// limit returns a comparison in the only forms that learn has to know: less
// than, equal, and their opposites. It settles those that hold for all words.
func (x *explorer) limit(op string, a, b *term) *term {
	big := ""
	if op[0] == 'b' {
		big, op = "b", op[1:]
	}
	switch op {
	case ">":
		return x.limit(big+"<", b, a)
	case ">=":
		return x.not(x.limit(big+"<", a, b))
	case "<=":
		return x.not(x.limit(big+"<", b, a))
	case "!=":
		return x.not(x.limit(big+"==", a, b))
	}
	if x.watch == nil && op == "==" {
		for _, s := range [][2]*term{{a, b}, {b, a}} { // a flag is the test itself
			if s[0].most == 1 && s[1].word != nil && s[1].is(1) {
				return s[0]
			} else if s[0].most == 1 && s[1].word != nil && s[1].is(0) {
				return x.not(s[0])
			}
		}
	}
	risks := a.risks | b.risks
	switch {
	case x.watch != nil && op+big == "==" && a.word != nil && b.word != nil:
		return x.flag(a == b || a.word.Word == b.word.Word && a.word.Data == b.word.Data)
	case op == "<" && (b.is(0) || big == "" && a.word != nil && a.word.Word >= b.most):
		return x.flag(false)
	case op == "<" && big == "" && b.word != nil && a.most < b.word.Word:
		return x.flag(true)
	case a == b:
		risks = 0 // compares a value with itself
	case op == "==" && x.watch != nil:
		risks |= x.watch.same(a, b)
		fallthrough
	case op == "==" && a.id > b.id:
		if a.id > b.id {
			a, b = b, a
		}
	case op == "<" && x.watch != nil:
		risks = x.watch.ordered(a) | x.watch.ordered(b)
	}
	if x.repeat {
		e := ends(&term{op: big + op, args: []*term{a, b}})
		risks |= e[0] | e[1]
	}
	t := x.make(big+op, "", risks, a.vague || b.vague, a, b)
	t.most = 1
	return t
}

// term evaluates an operation. A result keeps the fields of its operands,
// except where the operation has the same result for all of their values.
func (x *explorer) term(in *ir.Instr, args []*term, i int) *term {
	op := in.Op
	if strings.HasPrefix(op, "gtxn") {
		// Only the very value of txn GroupIndex counts as the own place. A
		// computed one is another term, and one of several copies is mixed.
		if op == "gtxns" && args[0] == x.place && !x.mixed[in.Args[0]] {
			op, args, x.own[in] = "txn", nil, true
		} else {
			x.members = true
			if d := x.pace(op, args); d != "" {
				x.own[in], x.paces[d] = true, true
			} else {
				x.far = true
			}
		}
	}
	if own, ok := map[string]string{"gtxnsa": "txna", "gtxnsas": "txnas"}[op]; ok && x.watch != nil && args[0] == x.place {
		op, args = own, args[1:]
	}
	switch op {
	case ir.OpConst:
		return x.constant(in.Const)
	case ir.OpView, ir.OpCheck:
		return args[0]
	case "!":
		if args[0].most == 1 {
			return x.not(args[0])
		}
	}
	var words []uint64
	union, vague := uint(0), op == ir.OpCall || x.watch == nil && strings.HasPrefix(op, "load") || op == "global" && in.Imm[0] == "OpcodeBudget"
	for _, a := range args {
		union, vague = union|a.risks, vague || a.vague
		if a.word != nil && a.word.Type.Kind() == avm.Word {
			words = append(words, a.word.Word)
		}
	}
	if x.watch != nil {
		if c, ok := x.watch.known(op, in); ok {
			return x.constant(c)
		}
		more, varies := x.watch.source(op, in, args)
		union, vague = union|more, vague || varies
	}
	if len(words) == len(args) {
		if n, ok := ir.Fold(op, words); ok {
			return x.constant(ir.Const{Type: in.Res[0].Type, Word: n})
		}
	}
	either := func(n uint64) bool { return args[0].is(n) || args[1].is(n) }
	switch op {
	case "==", "!=", "<", ">", "<=", ">=", "b==", "b!=", "b<", "b>", "b<=", "b>=":
		return x.limit(op, args[0], args[1])
	case "txn":
		if x.watch == nil {
			if union = risky(in.Imm[0]); in.Imm[0] == "TxID" {
				union = everything
				if x.repeat {
					union |= repeats
				}
			}
		}
	case "len":
		if union = 0; x.watch == nil && args[0].width > 0 { // the fields have fixed lengths
			return x.constant(ir.Const{Type: in.Res[0].Type, Word: args[0].width})
		}
	case "select":
		if args[0] == args[1] {
			return args[0]
		}
		if c := args[2].word; c != nil {
			return args[min(c.Word, 1)]
		}
		if x.watch == nil {
			union = args[2].risks | args[0].risks&args[1].risks
		}
	case "-", "^", "b-", "b^":
		if args[0] == args[1] {
			union = 0
		}
	case "/", "%", "b/", "b%":
		if args[0] == args[1] || args[0].is(0) || strings.HasSuffix(op, "%") && args[1].is(1) {
			union = 0
		}
	case "*", "&", "b*", "b&":
		if either(0) {
			union = 0
		}
	case "|", "&&", "||":
		if op == "&&" && either(0) || op == "||" && either(1) || op == "|" && either(math.MaxUint64) {
			union = 0
		}
	case "shl", "shr", "exp":
		if args[0].is(0) || op == "exp" && (args[0].is(1) || args[1].is(0)) {
			union = 0
		}
	case "substring3":
		if args[1] == args[2] {
			union = 0
		}
	case "extract3":
		if args[2].is(0) {
			union = 0
		}
	case "substring":
		if in.Imm[0] == in.Imm[1] {
			union = 0
		}
	}
	name := strings.Join(in.Imm, " ")
	if op == ir.OpCall {
		name = in.Callee.Name
	}
	if x.watch == nil {
		if x.pace(op, args) != "" {
			union = paced
		} else if given(op) && op != "txn" {
			union = 0
		}
		if x.repeat {
			union |= limits(op, in)
		}
	}
	t := x.make(op, name+" "+strconv.Itoa(i), union, vague, args...)
	t.measure(in)
	switch bits, _ := in.Res[i].Type.Number(); {
	case op == "txn" && in.Imm[0] == "GroupIndex":
		t.most, x.place = 15, t
	case x.watch == nil && op == "txn" && in.Imm[0] == "Sender": // the account that the program is for
		t.open = false
	case x.watch == nil && op == "global":
		t.open = grouped[in.Imm[0]]
	case x.watch != nil && x.watch.reads[in]:
		x.watch.direct[t] = true
		x.watch.given[t] = strings.HasPrefix(in.Op, "txna") && in.Imm[0] == "ApplicationArgs"
	case in.Res[i].Type == ir.Bool:
		t.most = 1
	case bits > 0 && bits < 64:
		t.most = 1<<bits - 1
	}
	return t
}

// learn returns p after a test on t, or nil if the test cannot go that way.
func (x *explorer) learn(p *route, t *term, on bool) *route {
	if t.op == "not" {
		t, on = t.args[0], !on
	}
	if t.word != nil {
		if (t.word.Word != 0) != on {
			return nil
		}
		return p
	}
	if old := p.truth[t]; old != nil {
		if old != x.flag(on) {
			return nil
		}
		return p
	}
	p = p.clone()
	if t.risks != 0 && !t.vague {
		if p.truth == nil {
			p.truth = map[any]*term{}
		}
		p.truth[t] = x.flag(on)
	}
	if on && t.open && !t.vague && x.watch == nil {
		facts := maps.Clone(p.facts)
		if facts == nil {
			facts = map[*term]bool{}
		}
		var add func(t *term)
		add = func(t *term) {
			if t.op == "&&" {
				add(t.args[0])
				add(t.args[1])
			} else if secured[t.op] != nil || t.op == "==" {
				facts[t] = true
			}
		}
		if add(t); len(facts) > len(p.facts) {
			p.prove(facts)
		}
	}
	return p
}

// pace returns the distance from the own place, if that is where op reads another
// member of the group.
func (x *explorer) pace(op string, args []*term) string {
	if !strings.HasPrefix(op, "gtxns") || x.place == nil || len(args[0].args) != 2 {
		return ""
	}
	at := args[0]
	for i, a := range at.args {
		if n := at.args[1-i].word; a == x.place && n != nil && n.Word > 0 && (at.op == "+" || at.op == "-" && i == 0) {
			return at.op + strconv.FormatUint(n.Word, 10)
		}
	}
	return ""
}

// run follows p from the node n to the next places.
func (x *explorer) run(p *route, n *test) {
	// counts notes the risks that a test on t settles. Yes and no are its ways.
	counts := func(n *test, p *route, t *term, yes, no int) {
		if n.risks = t.risks; x.watch != nil || t.risks == 0 {
			return
		}
		ways := p.judge().counts(t)
		n.risks = ways[0] | ways[1]
		if x.argued |= t.risks &^ n.risks; ways[0] != ways[1] {
			n.alone = make([]uint, 2)
			n.alone[no], n.alone[yes] = ways[0], ways[1]
		}
	}
	// ways adds the tests behind a decision. Impossible ones have no path.
	ways := func(t *term, count func(), paths ...*route) {
		open, steers := 0, x.watch == nil && t != nil && t.open && !slices.Contains(paths, nil)
		for _, p := range paths {
			if p != nil {
				open++
				p.steered = p.steered || steers
				n.to = append(n.to, x.visit(p))
			}
		}
		if open == len(paths) {
			if count != nil {
				count()
			}
			x.watch.weigh(n, t, 0, 1)
		}
	}
	top := &p.frames[len(p.frames)-1]
	b := top.block
	get := func(k any) *term {
		if t := top.values[k]; t != nil {
			return t
		}
		return x.make("any", "", 0, true)
	}
	value := func(vs []*ir.Value) (ts []*term) {
		for _, v := range vs {
			ts = append(ts, get(v))
		}
		return ts
	}
	for ; top.at < len(b.Code); top.at++ {
		in := b.Code[top.at]
		args := value(in.Args)
		if x.watch != nil {
			if t := x.watch.look(x, p, n, in, args); t != nil { // it can fail, and that depends on t
				after := &test{}
				n.risks, n.to = t.risks, []*test{{}, after}
				n = after
			}
		}
		switch in.Op {
		case ir.OpGet:
			top.values[in.Res[0]] = get(in.Local.Slot)
			continue
		case ir.OpSet:
			top.values[in.Local.Slot] = args[0]
			continue
		case "store":
			if p.scratch == nil {
				p.scratch = map[any]*term{}
			}
			p.scratch[in.Imm[0]] = args[0]
			continue
		case "load":
			if t := p.scratch[in.Imm[0]]; t != nil {
				top.values[in.Res[0]] = t
				continue
			}
		case "assert":
			yes, no := x.learn(p, args[0], true), x.learn(p, args[0], false)
			if yes == nil {
				return // always fails
			}
			if no == nil {
				continue
			}
			after := &test{}
			counts(n, p, args[0], 1, 0)
			n.to = []*test{{}, after}
			if x.watch != nil {
				n.span = p.shown(in)
			}
			x.watch.weigh(n, args[0], 1, 0)
			n, p = after, yes
			top = &p.frames[len(p.frames)-1]
			continue
		case ir.OpCall:
			plain := x.harmless[in.Callee] && (x.watch != nil || len(in.Res) == 0 && !slices.ContainsFunc(args, func(t *term) bool {
				return t.risks != 0 || t.open || t.word != nil && t.word.Type == ir.Bool
			}))
			if plain {
				x.members, x.far = x.members || x.reads[in.Callee], x.far || x.reads[in.Callee]
				break
			}
			top.at++
			callee := frame{fn: in.Callee, block: in.Callee.Blocks[0], values: map[any]*term{}}
			for i, l := range in.Callee.Params {
				callee.values[l.Slot] = args[i]
			}
			p.frames = append(p.frames, callee)
			ways(nil, nil, p, nil)
			return
		}
		for i, v := range in.Res {
			top.values[v] = x.term(in, args, i)
		}
	}
	jump := func(p *route, to *ir.Block) *route {
		if p != nil {
			f := &p.frames[len(p.frames)-1]
			f.block, f.at = to, 0
		}
		return p
	}
	args := value(b.Args)
	switch b.Exit {
	case ir.Jump:
		for i, v := range b.To[0].Params {
			top.values[v] = args[i]
		}
		ways(nil, nil, jump(p, b.To[0]), nil)
	case ir.Branch:
		if x.watch != nil {
			n.span = b.Span
			if key := args[0].stored(); b.Loop.End > 0 && key != "" {
				x.watch.add(n, concern{rule: storedLoop, span: b.Loop, needs: nothing, key: key})
			}
		}
		yes, no := x.learn(p.clone(), args[0], true), x.learn(p.clone(), args[0], false)
		ways(args[0], func() { counts(n, p, args[0], 0, 1) }, jump(yes, b.To[0]), jump(no, b.To[1]))
	case ir.Match:
		var paths []*route
		var tests []*term // of the paths, without the last one if no case is left
		start := p
		for i, c := range b.Cases {
			same := x.limit("==", args[0], x.constant(c))
			if w := args[0].word; w != nil {
				same = x.flag(w.Word == c.Word && w.Data == c.Data)
			}
			if yes := x.learn(p, same, true); yes != nil {
				paths, tests = append(paths, jump(yes.clone(), b.To[i])), append(tests, same)
			}
			if p = x.learn(p, same, false); p == nil {
				break
			}
		}
		if p != nil {
			paths = append(paths, jump(p.clone(), b.To[len(b.Cases)]))
		}
		ways(args[0], func() {
			if n.risks = args[0].risks; x.watch == nil {
				of := start.judge().counts(args[0])
				n.risks = of[0] & of[1]
				x.argued |= args[0].risks &^ n.risks
			}
		}, paths...)
	case ir.Return:
		if len(p.frames) == 1 { // a function that is followed by itself
			n.accept, n.settled = b, p.settled()
			return
		}
		p.frames = p.frames[:len(p.frames)-1]
		caller := &p.frames[len(p.frames)-1]
		for i, v := range caller.block.Code[caller.at-1].Res {
			caller.values[v] = args[i]
		}
		ways(nil, nil, p, nil)
	case ir.Finish:
		yes, no := x.learn(p, args[0], true), x.learn(p, args[0], false)
		if yes != nil {
			n.to = append(n.to, &test{accept: b, settled: yes.settled()})
		}
		if yes != nil && no != nil {
			counts(n, p, args[0], 0, 1)
			n.to = append(n.to, &test{})
			x.watch.weigh(n, args[0], 0, 1)
		}
	}
}

// loose returns the blocks that can accept whatever the field of a risk is.
func (x *explorer) loose(risk uint) []*ir.Block {
	var all []*test
	before := map[*test][]*test{}
	seen := map[*test]bool{x.entry: true}
	for todo := []*test{x.entry}; len(todo) > 0; {
		n := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		all = append(all, n)
		for _, to := range n.to {
			before[to] = append(before[to], n)
			if !seen[to] {
				seen[to] = true
				todo = append(todo, to)
			}
		}
	}
	// spread returns the tests that can lead to one of from. Those in good do not,
	// and those in stop have to be in from themselves.
	spread := func(from []*test, good map[*test]bool, stop func(*test) bool) map[*test]bool {
		bad := map[*test]bool{}
		for len(from) > 0 {
			n := from[len(from)-1]
			from = from[:len(from)-1]
			if bad[n] || good[n] {
				continue
			}
			bad[n] = true
			for _, to := range before[n] {
				if !stop(to) {
					from = append(from, to)
				}
			}
		}
		return bad
	}
	// First the tests that refuse some value of the field. A test on it is none
	// until one of its ways is known to lead to a rejection, so a loop of such tests
	// proves nothing. A loop of others runs out of budget. An approval of an agreed
	// value refuses nothing: the other way can take all others.
	refuses := map[*test]bool{}
	for again := true; again; {
		again = false
		var from []*test
		for _, n := range all {
			if n.accept != nil || n.risks&risk != 0 && !refuses[n] {
				from = append(from, n)
			}
		}
		bad := spread(from, refuses, func(n *test) bool { return n.risks&risk != 0 })
		for _, n := range all {
			if n.risks&risk != 0 && !refuses[n] {
				for i, to := range n.to {
					if !bad[to] && (n.alone == nil || n.alone[i]&risk != 0) {
						refuses[n], again = true, true
					}
				}
			}
		}
	}
	// Then what leads to an approval without an agreement, past none of these.
	var accepting []*test
	for _, n := range all {
		if n.accept != nil && n.settled&risk == 0 {
			accepting = append(accepting, n)
		}
	}
	bad := spread(accepting, refuses, func(*test) bool { return false })
	var blocks []*ir.Block
	seen = map[*test]bool{}
	for todo := []*test{x.entry}; len(todo) > 0; {
		n := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if !bad[n] || seen[n] {
			continue
		}
		seen[n] = true
		if n.accept != nil {
			blocks = append(blocks, n.accept)
		}
		todo = append(todo, n.to...)
	}
	return blocks
}
