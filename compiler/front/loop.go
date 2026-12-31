package front

import (
	"bytes"
	"go/ast"
	"go/token"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// loop holds the targets of break and continue. A switch has no next one.
type loop struct {
	next, end *ir.Block
	at        avm.Span // of the statement
}

func (b *body) jump(s *ast.BranchStmt) {
	l := b.around(s)
	if s.Tok == token.BREAK {
		b.leave(ir.Jump, nil, l.end)
	} else {
		b.leave(ir.Jump, nil, l.next)
	}
}

// binding declares a fresh immutable loop variable.
func (b *body) binding(e ast.Expr, t ir.Type) *ir.Local {
	id, ok := e.(*ast.Ident)
	if !ok {
		b.fail(e.Pos(), "E_SYNTAX", "expected a name")
	}
	if id.Name == "_" {
		b.fail(id.Pos(), "E_NAME", "a loop needs a named binding")
	} else if _, known := b.find(id.Name); known || reserved(id.Name) || b.taken[b.sym(id)] {
		b.fail(id.Pos(), "E_NAME", "%s conflicts with another name%s", id.Name, b.clash(id))
	}
	l := &ir.Local{Name: id.Name, Type: t, Slot: b.slots}
	b.bind(id.Name, l)
	b.scopes[len(b.scopes)-1][id.Name] = variable{local: l, level: len(b.scopes) - 1, fixed: true}
	return l
}

func (b *body) ranges(s *ast.RangeStmt) {
	id, named := s.X.(*ast.Ident)
	lit, literal := s.X.(*ast.BasicLit)
	if named {
		c, constant := b.consts[b.sym(id)]
		_, local := b.find(id.Name)
		literal = constant && !local && (c.Type != ir.Bytes && c.Type != ir.String)
	} else if literal {
		literal = lit.Kind != token.STRING
	}
	key, value := s.Key, s.Value // nil without a name
	if isBlank(key) && isBlank(value) {
		value = nil
	}
	if value == nil && isBlank(key) {
		key = nil
	}
	integer := func() {
		if s.Value != nil {
			b.fail(s.Pos(), "E_TYPE", "an integer range has one binding")
		}
	}
	if literal {
		integer()
		b.counted(key, s.X, s.Body, true)
		return
	}
	b.push()
	defer b.pop()
	var l *layout
	var all, n, v *ir.Local
	turns, t := uint64(1), ir.Uint
	ok := b.guard(func() {
		b.noMap(s.X, "a program cannot list its entries: keep the keys in an array")
		xs := b.expr(s.X)
		count := xs
		if b.split[xs.Type] && !wide(xs.Type) {
			b.fail(s.X.Pos(), "E_TYPE", "cannot range over %s: the types of its constraint are over different types", shown(xs.Type))
		}
		if l = b.layout(xs.Type); short(xs.Type) {
			integer()
			t, turns = xs.Type, most(xs.Type)
		} else if base(xs.Type) == ir.Bytes && !b.spelled(s.X) {
			// The bytes are the elements, as those of an array of bytes behind its length.
			l = &layout{list: true, of: "byte"}
			count, turns = b.one("len", ir.Uint, xs), avm.MaxValue
		} else if l == nil || !l.list {
			what := shown(xs.Type)
			if b.spelled(s.X) {
				what = "a text"
			}
			b.fail(s.X.Pos(), "E_TYPE", "cannot range over %s%s", what, unlisted(xs.Type))
		} else if turns = l.n; l.n == 0 {
			count, turns = b.count(l, xs), l.most(b.unit)
		}
		if value != nil {
			all = b.hidden(xs.Type)
			b.set(all, xs)
		}
		if short(xs.Type) || l.n == 0 {
			n = b.hidden(t)
			b.set(n, count)
		}
	})
	if b.cur == nil {
		b.start(&ir.Block{})
	}
	i := b.index(key, key == nil || isBlank(key) && !isBlank(value), t)
	if value != nil && !isBlank(value) {
		if ok {
			ok = b.guard(func() { v = b.binding(value, l.of) })
		}
		if !ok {
			b.unknown(value)
		}
	}
	limit, header := func() *ir.Value { return b.num(turns) }, avm.Span{}
	if n != nil {
		header = b.header(s.Body)
		limit = func() *ir.Value { return b.get(n) }
	}
	b.set(i, b.lit(ir.Const{Type: t}))
	loop := len(b.regions)
	b.repeat(i, byOne, turns, header, limit, func() {
		if v != nil && base(all.Type) == ir.Bytes {
			b.set(v, b.one("getbyte", v.Type, b.get(all), b.get(i)))
		} else if v != nil && n != nil { // the index is in bounds
			b.set(v, b.pick(step{in: l, index: b.get(i)}, b.get(all)))
		} else if v != nil {
			b.set(v, b.read(step{in: l, index: b.get(i)}, b.get(all)))
		}
		b.block(s.Body.List)
	})
	b.enclosed(loop, s.X, t)
}

// short reports the integers that a loop can count to.
func short(t ir.Type) bool {
	bits, ok := integer(t)
	return ok && bits <= 64
}

// most is the number of turns that a bound of type t allows, if it is small.
func most(t ir.Type) uint64 {
	if bits, _ := integer(t); bits <= 16 {
		return 1<<bits - 1
	}
	return avm.Unbounded
}

func isBlank(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "_"
}

// index declares the loop index, or a hidden one after an error.
func (b *body) index(name ast.Expr, blank bool, t ir.Type) *ir.Local {
	var i *ir.Local
	if !b.guard(func() {
		if blank {
			i = b.hidden(t)
		} else {
			i = b.binding(name, t)
		}
	}) {
		b.unknown(name)
		return b.hidden(t)
	}
	return i
}

// unknown keeps later uses of a failed binding quiet.
func (b *body) unknown(name ast.Expr) {
	if id, ok := name.(*ast.Ident); ok && id.Name != "_" {
		if _, known := b.find(id.Name); !known {
			b.bind(id.Name, nil)
		}
	}
}

// counted lowers the loop with an index, or without a name for it. A bound that
// is no constant is evaluated before each turn, like any condition. The index of
// a range has the type of its bound.
func (b *body) counted(name, bound ast.Expr, code *ast.BlockStmt, ranged bool) {
	limit, known := ir.Const{Type: ir.Uint, Word: 1}, false
	ok := b.guard(func() {
		switch x := bound.(type) {
		case *ast.BasicLit:
			limit, known = b.literal(x)
		case *ast.Ident:
			limit, known = b.consts[b.sym(x)]
		}
		if known && limit.Type != ir.Uint && !(ranged && short(limit.Type)) {
			b.fail(bound.Pos(), "E_TYPE", "want a uint64 bound, got %s", limit.Type)
		}
	})
	if !ok || !known {
		limit, known = ir.Const{Type: ir.Uint, Word: 1}, !ok
	}
	b.push()
	defer b.pop()
	i := b.index(name, name == nil, limit.Type)
	b.set(i, b.lit(ir.Const{Type: limit.Type}))
	value := func() *ir.Value { return b.lit(limit) }
	turns, header := limit.Word, avm.Span{}
	if !known {
		turns, header = avm.Unbounded, b.header(code)
		value = b.below(bound, ir.Uint)
	}
	loop := len(b.regions)
	b.repeat(i, byOne, turns, header, value, func() { b.block(code.List) })
	b.enclosed(loop, bound, ir.Uint)
}

// enclosed notes the turns of a loop whose bound is a constant in parentheses.
// TealGo 0.9 takes such a bound for one at run time, and its programs stay.
func (b *body) enclosed(loop int, bound ast.Expr, t ir.Type) {
	if _, ok := bound.(*ast.ParenExpr); ok {
		errs := b.errs
		if !b.guard(func() {
			b.regions[loop].turns, b.regions[loop].sure = b.known(bound, t)
		}) {
			b.errs = errs // the loop has reported it
		}
	}
}

// below evaluates the bound of an index before a turn.
func (b *body) below(bound ast.Expr, t ir.Type) func() *ir.Value {
	return func() (v *ir.Value) {
		if !b.guard(func() {
			v = b.want(bound, t)
		}) {
			if b.cur == nil {
				b.start(&ir.Block{})
			}
			v = b.num(1)
		}
		return v
	}
}

// climb is a loop for i := from; i < below; i += by.
type climb struct {
	i               *ast.Ident
	from, below, by ast.Expr
	outer           bool // i = from, with a variable from before the loop
}

// climbOf matches a for clause with an index. For any other clause it says what
// is wrong and where.
func climbOf(s *ast.ForStmt) (c climb, at ast.Node, wrong string) {
	const (
		form = "a loop with an index has the form for i := start; i < bound; i += step"
		down = "a loop with an index counts up: to go down from n-1 to 0 write for j := range n and use n - 1 - j"
	)
	start, _ := s.Init.(*ast.AssignStmt)
	if start == nil || start.Tok != token.DEFINE && start.Tok != token.ASSIGN || len(start.Lhs) != 1 || len(start.Rhs) != 1 {
		return c, s, form
	}
	c.i, _ = start.Lhs[0].(*ast.Ident)
	c.from, c.outer = start.Rhs[0], start.Tok == token.ASSIGN
	index := func(e ast.Expr) bool {
		id, _ := e.(*ast.Ident)
		return id != nil && c.i != nil && id.Name == c.i.Name
	}
	test, _ := s.Cond.(*ast.BinaryExpr)
	switch {
	case test != nil && (test.Op == token.LAND || test.Op == token.LOR):
		return c, test, "a loop with an index tests i < bound alone: test the rest in the body and leave with break"
	case test == nil || !index(test.X):
		return c, s, form
	case test.Op == token.LEQ:
		return c, test, "a loop with an index tests i < bound: for i <= n write i < n + 1"
	case test.Op == token.GTR || test.Op == token.GEQ:
		return c, test, down
	case test.Op != token.LSS:
		return c, s, form
	}
	c.below = test.Y
	switch p := s.Post.(type) {
	case *ast.IncDecStmt:
		if !index(p.X) {
			return c, s, form
		} else if p.Tok == token.DEC {
			return c, p, down
		}
		c.by = &ast.BasicLit{ValuePos: p.TokPos, Kind: token.INT, Value: "1"}
	case *ast.AssignStmt:
		if len(p.Lhs) != 1 || len(p.Rhs) != 1 || !index(p.Lhs[0]) {
			return c, s, form
		}
		c.by = p.Rhs[0]
		if minus, ok := ast.Unparen(c.by).(*ast.UnaryExpr); p.Tok == token.SUB_ASSIGN || p.Tok == token.ADD_ASSIGN && ok && minus.Op == token.SUB {
			return c, p, down
		} else if p.Tok != token.ADD_ASSIGN {
			return c, p, form
		}
	default:
		return c, s, form
	}
	return c, nil, ""
}

func (u *unit) climbSyntax(s *ast.ForStmt) {
	c, at, wrong := climbOf(s)
	if wrong != "" {
		u.fail(at.Pos(), "E_SYNTAX", "%s", wrong)
	}
	u.exprSyntax(c.from)
	u.exprSyntax(c.below)
	u.exprSyntax(c.by)
}

// known reads a literal or the name of a constant where a uint64 or a type over
// it is wanted.
func (b *body) known(e ast.Expr, t ir.Type) (uint64, bool) {
	if c, ok := b.number(e, t); ok {
		return c.Word, true
	}
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		c, ok := b.consts[b.sym(id)]
		return c.Word, ok && meant(c.Type) == meant(t)
	}
	return 0, false
}

// climbs lowers a loop whose index has a start and a step of its own. The start
// is evaluated once, before the index exists, and the bound before each turn.
func (b *body) climbs(s *ast.ForStmt) {
	c, _, wrong := climbOf(s)
	if wrong != "" {
		panic(bail{}) // reported by climbSyntax
	}
	b.push()
	defer b.pop()
	var first *ir.Value
	var i *ir.Local
	if c.outer {
		if i = b.outer(s, c.i); i == nil {
			i = b.hidden(ir.Uint)
			b.set(i, b.num(0))
		} else {
			defer b.hold(c.i.Name)()
		}
	} else if b.guard(func() {
		v := b.expr(c.from)
		if base(v.Type) != ir.Uint {
			b.fail(c.from.Pos(), "E_TYPE", "a loop counts in uint64 or a type over it, not in %s", v.Type)
		}
		first = v
	}) {
		i = b.index(c.i, false, first.Type)
	} else {
		if b.cur == nil {
			b.start(&ir.Block{})
		}
		b.unknown(c.i)
		i, first = b.hidden(ir.Uint), b.num(0)
	}
	if first != nil {
		b.set(i, first)
	}
	by := uint64(1)
	b.guard(func() { by = b.stepOf(c, i.Type) })
	turns, header, limit := uint64(avm.Unbounded), b.header(s.Body), b.below(c.below, i.Type)
	b.guard(func() {
		low, start := b.known(c.from, i.Type)
		if high, end := b.known(c.below, i.Type); start && end {
			turns, header = avm.Rounds(low, high, by), avm.Span{}
		}
	})
	b.repeat(i, rise{by, s.Post}, turns, header, limit, func() { b.block(s.Body.List) })
}

// outer sets a variable from before a loop to the start of its index. It
// returns nil after an error.
func (b *body) outer(s *ast.ForStmt, id *ast.Ident) (i *ir.Local) {
	if !b.guard(func() {
		if id.Name == "_" {
			b.fail(id.Pos(), "E_NAME", "a loop needs a named binding")
		}
		v, known := b.find(id.Name)
		if known && v.local != nil && !v.pointer && base(v.local.Type) != ir.Uint {
			b.fail(id.Pos(), "E_TYPE", "a loop counts in uint64 or a type over it, not in %s", shown(v.local.Type))
		} else if !known && b.taken[b.sym(id)] {
			b.fail(id.Pos(), "E_TYPE", "%s is not a variable of the function: a loop counts in one, or in a new one with :=", id.Name)
		}
		errs := len(b.errs)
		if b.do(s.Init); len(b.errs) == errs && known {
			i = v.local
		}
	}) || b.cur == nil {
		b.start(&ir.Block{})
	}
	return i
}

// hold keeps a variable as it is, so that only the loop changes it, until the
// returned function is called.
func (b *body) hold(name string) func() {
	v, _ := b.find(name)
	held := v
	held.fixed = true
	b.scopes[v.level][name] = held
	return func() { b.scopes[v.level][name] = v }
}

// stepOf evaluates the step of a loop.
func (b *body) stepOf(c climb, t ir.Type) uint64 {
	k, ok := b.caseOf(c.by, t)
	switch {
	case !ok:
		b.unfilled(c.by)
		b.fail(c.by.Pos(), "E_TYPE", "the step of a loop is a constant: for any other one declare %s before a loop with the condition alone and add the step at the end of its body", c.i.Name)
	case k.Type != t:
		b.fail(c.by.Pos(), "E_TYPE", "want %s, got %s%s", t, k.Type, b.remedy(t, k.Type))
	case k.Word == 0:
		b.fail(c.by.Pos(), "E_TYPE", "with a step of zero the loop does not end, the step is at least 1")
	}
	return k.Word
}

// rise is what a turn adds to the index, and the source of the addition if it
// has one of its own.
type rise struct {
	by uint64
	at ast.Node
}

var byOne = rise{by: 1}

// repeat runs step while i is below limit, raises i after each turn and leaves
// the path after the loop.
// No more than turns of them can begin. Only a source loop with a limit known at
// run time has a header. There the limit can prove a smaller number.
func (b *body) repeat(i *ir.Local, up rise, turns uint64, header avm.Span, limit func() *ir.Value, step func()) {
	head, run, next, end := &ir.Block{Turns: turns, Loop: header}, &ir.Block{}, &ir.Block{}, &ir.Block{}
	at := b.at
	b.regions = append(b.regions, region{head: head, end: end, at: at})
	b.leave(ir.Jump, nil, head)
	b.start(head)
	test := b.one("<", ir.Bool, b.get(i), limit())
	if (header != avm.Span{}) && b.cur == head {
		head.Counts = up.by
	}
	b.branch(test, run, end)
	b.start(run)
	b.loops = append(b.loops, loop{next, end, at})
	from := len(b.fn.Blocks) - 1
	step()
	b.loops = b.loops[:len(b.loops)-1]
	if b.cur != nil {
		b.leave(ir.Jump, nil, next)
	}
	if leads(b.fn.Blocks[from:], next) {
		b.start(next)
		done := func() {}
		if up.at != nil {
			done = b.here(up.at)
		}
		b.set(i, b.one("+", i.Type, b.get(i), b.lit(ir.Const{Type: i.Type, Word: up.by})))
		done()
		b.leave(ir.Jump, nil, head)
	}
	b.start(end)
}

// header is the source of the present loop before its body.
func (b *body) header(code *ast.BlockStmt) avm.Span {
	s := b.home(code.Pos())
	from, to := b.at.Start-s.Start, b.span(code.Pos(), code.Pos()).End-s.Start
	return avm.Span{Start: b.at.Start, End: b.at.Start + len(bytes.TrimSpace(s.Text[from:to]))}
}

func leads(blocks []*ir.Block, to *ir.Block) bool {
	return slices.ContainsFunc(blocks, func(b *ir.Block) bool { return slices.Contains(b.To, to) })
}

// while lowers a loop with a condition, or with none. The latter is left only
// by break, so without one the path ends.
func (b *body) while(s *ast.ForStmt) {
	head, end := &ir.Block{Turns: avm.Unbounded, Loop: b.header(s.Body)}, &ir.Block{}
	at := b.at
	b.regions = append(b.regions, region{head: head, end: end, at: at})
	b.leave(ir.Jump, nil, head)
	b.start(head)
	from := len(b.fn.Blocks) - 1
	if s.Cond != nil {
		b.test(s.Cond, &ir.Block{}, end)
	}
	b.loops = append(b.loops, loop{head, end, at})
	b.block(s.Body.List)
	b.loops = b.loops[:len(b.loops)-1]
	if b.cur != nil {
		b.leave(ir.Jump, nil, head)
	}
	if leads(b.fn.Blocks[from:], end) {
		b.start(end)
	}
}
