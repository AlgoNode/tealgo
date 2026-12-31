package front

import (
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

type variable struct {
	local *ir.Local // nil after a failed declaration
	level int
	fixed bool // a loop binding

	pointer bool // the receiver of a method that changes it
}

// body lowers statements into fn. A nil cur means that the path has ended.
type body struct {
	*unit
	fn     *ir.Func
	cur    *ir.Block
	scopes []map[string]variable
	slots  int // live local slots
	loops  []loop
	at     avm.Span
	note   string
	arg    avm.Span // the parameter that is being bound
	values int
	blocks int
	entry  *entry // set while lowering an entry body
	source *function

	staying map[ast.Expr]bool // parts of an expression over constants that the program calculates itself, see exact

	assigned *ast.CallExpr // see straight

	nameless map[ast.Expr]bool // conditions that no declared type over bool fits

	above []int // scopes of the ifs whose else if comes next, or runs its first statement

	sets  map[int]int          // writes to each local slot so far
	names map[string]*ir.Value // names of map entries that every path to here has made
}

func newBody(u *unit, fn *ir.Func) *body {
	b := &body{unit: u, fn: fn, sets: map[int]int{}, nameless: map[ast.Expr]bool{}}
	b.start(&ir.Block{})
	return b
}

func (b *body) start(block *ir.Block) {
	block.ID = b.blocks
	b.blocks++
	b.fn.Blocks = append(b.fn.Blocks, block)
	b.cur, b.names = block, nil
}

func (b *body) value(t ir.Type) *ir.Value {
	b.values++
	return &ir.Value{ID: b.values, Type: t}
}

func (b *body) add(in *ir.Instr) {
	in.Span, in.Note, in.Arg = b.at, b.note, b.arg
	b.permitted(in)
	b.cur.Code = append(b.cur.Code, in)
}

// op appends one AVM operation with the given result types.
func (b *body) op(name string, res []ir.Type, imm []string, args ...*ir.Value) []*ir.Value {
	in := &ir.Instr{Op: name, Imm: imm, Args: args}
	for _, t := range res {
		in.Res = append(in.Res, b.value(t))
	}
	b.add(in)
	return in.Res
}

func (b *body) one(name string, t ir.Type, args ...*ir.Value) *ir.Value {
	return b.op(name, []ir.Type{t}, nil, args...)[0]
}

func (b *body) lit(c ir.Const) *ir.Value {
	v := b.value(c.Type)
	b.add(&ir.Instr{Op: ir.OpConst, Const: c, Res: []*ir.Value{v}})
	return v
}

func (b *body) num(n uint64) *ir.Value { return b.lit(ir.Const{Type: ir.Uint, Word: n}) }

func (b *body) flag(on bool) *ir.Value {
	c := ir.Const{Type: ir.Bool}
	if on {
		c.Word = 1
	}
	return b.lit(c)
}

func (b *body) raw(s string) *ir.Value { return b.lit(ir.Const{Type: ir.Bytes, Data: s}) }

func (b *body) get(l *ir.Local) *ir.Value {
	v := b.value(l.Type)
	b.add(&ir.Instr{Op: ir.OpGet, Local: l, Res: []*ir.Value{v}})
	return v
}

func (b *body) set(l *ir.Local, v *ir.Value) {
	b.add(&ir.Instr{Op: ir.OpSet, Local: l, Args: []*ir.Value{v}})
	b.sets[l.Slot]++
}

func (b *body) assert(v *ir.Value, message string) {
	b.op("assert", nil, nil, v)
	b.cur.Code[len(b.cur.Code)-1].Message = message
}

func (b *body) leave(exit ir.Exit, args []*ir.Value, to ...*ir.Block) {
	b.cur.Exit, b.cur.Args, b.cur.To, b.cur.Span, b.cur.Note = exit, args, to, b.at, b.note
	b.cur = nil
}

func (b *body) branch(v *ir.Value, yes, no *ir.Block) {
	b.leave(ir.Branch, []*ir.Value{v}, yes, no)
}

// here sets the source range of the following operations.
func (b *body) here(n ast.Node) func() {
	old := b.at
	b.at = b.span(n.Pos(), n.End())
	return func() { b.at = old }
}

func (b *body) push() { b.scopes = append(b.scopes, map[string]variable{}) }

func (b *body) pop() {
	b.slots -= b.live(len(b.scopes) - 1)
	b.scopes = b.scopes[:len(b.scopes)-1]
}

func (b *body) live(level int) int {
	n := 0
	for _, v := range b.scopes[level] {
		if v.local != nil {
			n++
		}
	}
	return n
}

func (b *body) find(name string) (variable, bool) {
	for i := len(b.scopes) - 1; i >= 0; i-- {
		if v, ok := b.scopes[i][name]; ok {
			return v, true
		}
	}
	return variable{}, false
}

// reuses reports a name of an earlier if, which the first statement of an else if
// can declare again. No other name hides one.
func (b *body) reuses(v variable) bool { return slices.Contains(b.above, v.level) }

func (b *body) bind(name string, l *ir.Local) {
	level := len(b.scopes) - 1
	if l != nil {
		b.slots++
		b.fn.Slots = max(b.fn.Slots, b.slots)
	}
	b.scopes[level][name] = variable{local: l, level: level}
}

// bodies lowers every private function, used or not.
func (u *unit) bodies() {
	u.trials()
	for _, d := range u.decls {
		f, ok := d.(*ast.FuncDecl)
		if !ok || len(u.marks[f]) > 0 || u.funcs[u.sym(f.Name)] == nil || u.funcs[u.sym(f.Name)].decl != f {
			continue
		}
		fn := u.funcs[u.sym(f.Name)]
		if fn.generic != nil {
			continue // each call makes the function for its types
		}
		b := newBody(u, fn.fn)
		b.run(fn)
	}
}

// run lowers the statements of one function after its parameters are bound.
func (b *body) run(f *function) {
	b.source = f
	outer := b.lowering
	b.lowering = b
	defer func() { b.lowering = outer }()
	b.push()
	for _, p := range f.fn.Params {
		if p.Name != "_" {
			b.bind(p.Name, p)
		}
	}
	if v, ok := b.scopes[0][f.receives()]; ok && f.pointer {
		v.pointer = true
		b.scopes[0][f.receives()] = v
	}
	if !f.bad {
		b.named(f)
	}
	if f.bad {
		// Name errors in the body are still worth reporting.
		for _, p := range f.decl.Type.Params.List {
			for _, id := range p.Names {
				if v, ok := b.scopes[0][id.Name]; id.Name != "_" && (!ok || v.local == nil) {
					b.bind(id.Name, nil)
				}
			}
		}
		b.forget(f.results)
	}
	b.block(f.decl.Body.List)
	if b.cur != nil {
		b.at = b.span(f.decl.Body.Rbrace, f.decl.Body.End())
		if len(f.wanted()) > 0 || f.bad {
			if !f.bad {
				b.report(f.decl.Body.Rbrace, "E_FLOW", "missing return")
			}
			b.leave(ir.Trap, nil)
		} else {
			b.answer(f, nil)
		}
	}
	b.pop()
}

// answer ends the current path with the results of f.
func (b *body) answer(f *function, vs []*ir.Value) {
	switch {
	case f.pointer:
		b.leave(ir.Return, append(slices.Clone(vs), b.get(f.fn.Params[0])))
	case b.entry == nil:
		b.leave(ir.Return, vs)
	case b.entry.route.Signature == "" && len(vs) == 1: // router or clear
		b.leave(ir.Finish, vs)
	default:
		if len(vs) > 0 {
			b.result(vs)
		}
		b.leave(ir.Finish, []*ir.Value{b.flag(true)})
	}
}

const returned = "\x15\x1f\x7c\x75" // ARC-4 prefix of a logged result

// result logs the ARC-4 return value.
func (b *body) result(vs []*ir.Value) {
	if len(vs) == 1 && vs[0].Type != ir.Bool {
		b.op("log", nil, nil, b.one("concat", ir.Bytes, b.raw(returned), b.encode(vs[0])))
		return
	}
	b.op("log", nil, nil, b.tuple(returned, vs))
}

func (b *body) block(list []ast.Stmt) {
	b.push()
	defer b.pop()
	ended := false
	for _, s := range list {
		if b.cur == nil {
			if !ended {
				b.report(s.Pos(), "E_FLOW", "unreachable statement")
			}
			ended = true
			b.start(&ir.Block{}) // keep checking; the unit has already failed
		}
		b.do(s)
	}
	if ended && b.cur != nil {
		b.leave(ir.Trap, nil)
	}
}

// do lowers one statement and goes on after an error.
func (b *body) do(s ast.Stmt) {
	done := b.here(s)
	if !b.guard(func() { b.stmt(s) }) {
		b.poison(s)
	}
	done()
}

// poison declares the names of a failed statement so that their uses stay quiet.
func (b *body) poison(s ast.Stmt) {
	if b.cur == nil {
		b.start(&ir.Block{})
	}
	// A failed exit still ends its path.
	switch s := s.(type) {
	case *ast.ReturnStmt:
		b.leave(ir.Trap, nil)
	case *ast.ExprStmt:
		if c, ok := s.X.(*ast.CallExpr); ok {
			if name, _, _ := builtinName(c.Fun); name == "Trap" || name == "Reject" || b.panics(c) {
				b.leave(ir.Trap, nil)
			}
		}
	}
	if a, ok := s.(*ast.AssignStmt); ok && a.Tok == token.DEFINE {
		for _, e := range a.Lhs {
			if id, ok := e.(*ast.Ident); ok && id.Name != "_" {
				if v, known := b.find(id.Name); !known || b.reuses(v) {
					b.bind(id.Name, nil)
				}
			}
		}
	}
}

func (b *body) stmt(s ast.Stmt) {
	if b.passing(s) {
		b.push()
		defer b.pop()
	}
	switch s := s.(type) {
	case *ast.ExprStmt:
		if vs := b.multi(s.X); len(vs) != 0 {
			b.fail(s.Pos(), "E_TYPE", "result is not used; assign it to _%s", unused(s.X))
		}
	case *ast.AssignStmt:
		if op := operator(s.Tok); op != 0 {
			b.combine(s.Lhs[0], op, s.TokPos, s.Rhs[0])
			return
		}
		b.assign(s)
	case *ast.IncDecStmt:
		b.tally(s)
	case *ast.ReturnStmt:
		f := b.source
		if len(s.Results) == 0 && len(f.results) > 0 {
			b.bare(f)
			return
		}
		if b.signs && b.entry != nil && len(s.Results) == 1 {
			b.approve(s.Results[0])
			return
		}
		if len(f.fn.Results) == 1 && isRaw(f.fn.Results[0]) {
			b.rawReturn(s, f.fn.Results[0])
			return
		}
		results := f.wanted()
		vs := b.list(s.Results, results)
		if f.bad {
			panic(bail{})
		}
		if len(vs) != len(results) || len(s.Results) > 0 && len(vs) == 0 {
			b.fail(s.Pos(), "E_TYPE", "want %d results, got %d", len(results), len(vs))
		}
		for i, v := range vs {
			if v.Type != results[i] {
				b.fail(s.Pos(), "E_TYPE", "result %d: want %s, got %s%s", i+1, results[i], v.Type, b.remedy(results[i], v.Type))
			}
		}
		b.answer(f, vs)
	case *ast.IfStmt:
		above := b.above
		defer b.after(s.Init)()
		b.above = nil
		yes, end := &ir.Block{}, &ir.Block{}
		no := end
		if s.Else != nil {
			no = &ir.Block{}
		}
		names := b.test(s.Cond, yes, no)
		b.block(s.Body.List)
		joined := s.Else == nil
		if b.cur != nil {
			b.leave(ir.Jump, nil, end)
			joined = true
		}
		if s.Else != nil {
			b.start(no)
			b.names = names
			if other, ok := s.Else.(*ast.BlockStmt); ok {
				b.block(other.List)
			} else {
				if b.above = above; s.Init != nil {
					b.above = append(slices.Clone(above), len(b.scopes)-1)
				}
				b.block([]ast.Stmt{s.Else})
			}
			if b.cur != nil {
				b.leave(ir.Jump, nil, end)
				joined = true
			}
		}
		if joined {
			b.start(end)
			b.names = names
		}
	case *ast.SwitchStmt:
		defer b.after(s.Init)()
		b.choose(s)
	case *ast.LabeledStmt:
		b.do(s.Stmt)
	case *ast.BranchStmt:
		b.jump(s)
	case *ast.ForStmt:
		if i, bound := counted(s); bound != nil {
			b.counted(i, bound, s.Body, false)
		} else if s.Init != nil || s.Post != nil {
			b.climbs(s)
		} else {
			b.while(s)
		}
	case *ast.RangeStmt:
		b.ranges(s)
	case *ast.BlockStmt:
		b.block(s.List)
	case *ast.DeclStmt:
		if d := s.Decl.(*ast.GenDecl); d.Tok == token.CONST {
			b.declares(d)
			return
		}
		b.variables(s)
	case *ast.EmptyStmt:
	}
}

// subject evaluates what a switch compares. It returns nil after an error.
func (b *body) subject(e ast.Expr) (v *ir.Value) {
	b.guard(func() {
		done := b.here(e)
		defer done()
		subject := b.expr(e)
		if of := b.growing(subject.Type); of == subject.Type {
			b.fail(e.Pos(), "E_TYPE", "switch needs a value that == compares, and %s has no ==, as in Go: compare the bytes, as in switch Encode(x)", of)
		} else if of != "" {
			b.fail(e.Pos(), "E_TYPE", "switch needs a value that == compares, and %s has no ==, as in Go, because it contains %s: compare the bytes, as in switch Encode(x)", subject.Type, of)
		}
		v = subject
	})
	if b.cur == nil {
		b.start(&ir.Block{})
	}
	return v
}

// match lowers arms with constants and a default as the last one.
func (b *body) match(tag ast.Expr, subject *ir.Value, arms []*ast.CaseClause, end *ir.Block) {
	var cases []ir.Const
	kind := ir.Type("")
	if subject != nil {
		kind = subject.Type
		b.cur.Args = []*ir.Value{subject}
	}
	head := b.cur
	head.Span, head.Note = b.span(tag.Pos(), tag.End()), b.note
	seen := map[ir.Const]bool{}
	var to []*ir.Block
	for _, c := range arms {
		block := &ir.Block{}
		for _, e := range c.List {
			b.guard(func() {
				cases = append(cases, b.constantCase(e, kind, true, seen))
				to = append(to, block)
			})
		}
		if c.List == nil {
			to = append(to, block)
		}
		head.Several = head.Several || len(c.List) > 1
		b.start(block)
		b.block(c.Body)
		if b.cur != nil {
			b.leave(ir.Jump, nil, end)
		}
	}
	head.Exit, head.Cases, head.To = ir.Match, cases, to
}

// constantCase checks the value of a case. Without a subject it can be any test.
func (b *body) constantCase(e ast.Expr, kind ir.Type, subject bool, seen map[ir.Const]bool) ir.Const {
	v, ok := b.caseOf(e, kind)
	if !ok && subject {
		panic(bail{}) // the subject has an error
	} else if !ok {
		return v
	}
	if kind != "" && v.Type != kind {
		b.fail(e.Pos(), "E_TYPE", "want a %s case, got %s%s", kind, v.Type, b.remedy(kind, v.Type))
	}
	if seen[v] {
		b.fail(e.Pos(), "E_TYPE", "case is repeated")
	}
	seen[v] = true
	return v
}

// constantOf evaluates the constants that a case may name. It fails at a name
// that means nothing at all.
func (b *body) constantOf(e ast.Expr) (ir.Const, bool) {
	if c, ok := b.literal(e); ok {
		return c, true
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return b.constantOf(e.X)
	case *ast.Ident:
		if v, local := b.find(e.Name); local {
			if v.local == nil {
				panic(bail{})
			}
			return ir.Const{}, false
		}
		c, ok := b.consts[b.sym(e)]
		if !ok {
			b.missing(e)
		}
		return c, ok
	case *ast.CallExpr:
		if c, ok := b.converted(e); ok {
			return c, true
		}
		if name, qualified, ok := builtinName(e.Fun); ok && (name == "Selector" || name == "InterfaceID" || name == "SizeOf" || textForms[name].name != "") && b.funcs[b.owned(e.Fun)] == nil {
			if _, local := b.find(name); !qualified && (local || b.owned(e.Fun) != "") {
				b.fail(e.Fun.Pos(), "E_TYPE", "%s is not a function", name)
			}
			if name == "SizeOf" {
				return b.sizeOf(e), true
			} else if textForms[name].name != "" {
				return b.decoded(e, name, b.constantOf), true
			}
			if x, ok := e.Fun.(*ast.IndexExpr); ok {
				b.plain(name, x.Index)
			}
			if name == "InterfaceID" {
				return b.interfaceID(e), true
			}
			return b.selector(e), true
		}
	}
	return ir.Const{}, false
}

func (b *body) assign(s *ast.AssignStmt) {
	if b.put(s) {
		return
	}
	if s.Tok == token.ASSIGN && len(s.Lhs) == 1 && len(s.Rhs) == 1 {
		switch s.Lhs[0].(type) {
		case *ast.SelectorExpr, *ast.IndexExpr:
			b.update(s.Lhs[0], s.Rhs[0])
			return
		}
	}
	var names []*ast.Ident
	whole := map[*ast.Ident]bool{} // written as *p
	for _, e := range s.Lhs {
		id, ok := e.(*ast.Ident)
		if star, is := e.(*ast.StarExpr); is {
			id, ok = b.pointee(star), true
			whole[id] = true
		}
		if !ok {
			b.copied(e)
			b.fail(e.Pos(), "E_TYPE", "expected a name%s", several(e))
		}
		names = append(names, id)
	}
	level := len(b.scopes) - 1
	outer := 0 // parameters share the outermost statement block of a function
	fresh := false
	seen := map[string]bool{}
	isNew := make([]bool, len(names))
	if s.Tok == token.DEFINE && len(whole) > 0 {
		b.fail(s.Pos(), "E_TYPE", "* does not declare a variable, assign with =")
	}
	for i, id := range names {
		if id.Name == "_" {
			continue
		}
		if seen[id.Name] {
			b.fail(id.Pos(), "E_NAME", "%s is assigned twice", id.Name)
		}
		seen[id.Name] = true
		v, known := b.find(id.Name)
		known = known && !(s.Tok == token.DEFINE && b.reuses(v))
		if known {
			b.writable(id)
			if v.pointer && !whole[id] {
				b.fail(id.Pos(), "E_TYPE", "%s is a pointer and stays the same, *%s = ... replaces the record", id.Name, id.Name)
			}
		}
		switch {
		case s.Tok == token.ASSIGN:
			if !known {
				b.noError(id)
				b.unset(id)
				if b.taken[b.sym(id)] {
					b.fail(id.Pos(), "E_TYPE", "%s is not a variable", id.Name)
				}
				b.fail(id.Pos(), "E_NAME", "%s is not declared: := declares a variable", id.Name)
			}
			if v.fixed {
				b.fail(id.Pos(), "E_TYPE", "loop binding %s cannot be assigned", id.Name)
			}
			if v.local != nil && isRaw(v.local.Type) {
				b.fail(id.Pos(), "E_TYPE", "raw input %s cannot be assigned", id.Name)
			}
		case known:
			if v.level != level && !(level == outer+1 && v.level == outer) {
				b.fail(id.Pos(), "E_NAME", "%s shadows an enclosing variable: take another name, or assign to that one with =", id.Name)
			}
		default:
			if reserved(id.Name) || b.taken[b.sym(id)] {
				b.fail(id.Pos(), "E_NAME", "%s conflicts with another name%s", id.Name, b.clash(id))
			}
			fresh, isNew[i] = true, true
		}
	}
	if s.Tok == token.DEFINE && !fresh {
		b.fail(s.Pos(), "E_NAME", "no new variable on the left of :=, assign with =")
	}
	types := make([]ir.Type, len(names))
	for i, id := range names {
		if v, known := b.find(id.Name); known && v.local != nil && !isNew[i] {
			types[i] = v.local.Type
		}
	}
	if len(s.Rhs) == 1 {
		b.straight(s.Rhs[0])
	}
	vs := b.results(len(names), s.Rhs, types)
	if len(vs) != len(names) {
		b.fail(s.Pos(), "E_TYPE", "%d names for %d values%s", len(names), len(vs), surplus(len(names), len(vs), s.Rhs))
	}
	locals := make([]*ir.Local, len(names))
	for i, id := range names {
		if id.Name == "_" {
			continue
		}
		if isNew[i] {
			locals[i] = &ir.Local{Name: id.Name, Type: vs[i].Type, Slot: b.slots}
			b.bind(id.Name, locals[i])
			continue
		}
		v, _ := b.find(id.Name)
		if v.local == nil {
			panic(bail{})
		}
		if v.local.Type != vs[i].Type {
			b.fail(id.Pos(), "E_TYPE", "%s is %s, not %s%s", id.Name, v.local.Type, vs[i].Type, b.remedy(v.local.Type, vs[i].Type))
		}
		locals[i] = v.local
	}
	for i := len(locals) - 1; i >= 0; i-- { // stack order
		if locals[i] != nil {
			b.set(locals[i], vs[i])
		}
	}
}

// list evaluates expressions in order. A sole call may supply several values.
// An integer literal takes its type from the matching destination.
func (b *body) list(es []ast.Expr, types []ir.Type) []*ir.Value {
	var vs []*ir.Value
	for i, e := range es {
		if i < len(types) {
			if c, ok := b.number(e, types[i]); ok {
				done := b.here(e)
				vs = append(vs, b.lit(c))
				done()
				continue
			}
		}
		if len(es) == 1 {
			vs = slices.Clone(b.multi(e)) // these can be the parameters of a block
			break
		}
		v := b.expr(e)
		if i < len(types) && types[i] != "" {
			v = b.suits(v, types[i], e)
		}
		vs = append(vs, v)
	}
	if len(es) == 1 {
		for i, v := range vs {
			if len(vs) > 1 {
				es = []ast.Expr{nil}
			}
			if i < len(types) && types[i] != "" {
				vs[i] = b.suits(v, types[i], es[0])
			}
		}
	}
	return vs
}

func (b *body) multi(e ast.Expr) []*ir.Value {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			break
		}
		e = p.X
	}
	if c, ok := e.(*ast.CallExpr); ok {
		done := b.here(c)
		defer done()
		return b.call(c)
	}
	return []*ir.Value{b.expr(e)}
}

func (b *body) expr(e ast.Expr) *ir.Value {
	done := b.here(e)
	defer done()
	return b.single(e)
}

func (b *body) want(e ast.Expr, t ir.Type) *ir.Value {
	if c, ok := b.number(e, t); ok {
		done := b.here(e)
		defer done()
		if v := b.tested(e, c); v != nil {
			return v
		}
		return b.lit(c)
	}
	if lit, ok := e.(*ast.CompositeLit); ok && lit.Type == nil {
		done := b.here(e)
		defer done()
		return b.valued(lit, t)
	}
	v := b.suits(b.expr(e), t, e)
	if v.Type != t {
		b.fail(e.Pos(), "E_TYPE", "want %s, got %s%s", t, v.Type, b.remedy(t, v.Type))
	}
	return v
}

func (b *body) single(e ast.Expr) *ir.Value {
	if c, ok := b.literal(e); ok {
		return b.lit(c)
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return b.expr(e.X)
	case *ast.Ident:
		if v, ok := b.find(e.Name); ok {
			if v.local == nil {
				panic(bail{})
			}
			if isRaw(v.local.Type) {
				b.fail(e.Pos(), "E_TYPE", "only RawBytes reads the raw input %s", e.Name)
			}
			if v.local.Type == ir.Group {
				b.fail(e.Pos(), "E_TYPE", "%s is a transaction and no value: read its fields, or pass it to a function with a parameter of type %s", e.Name, b.kindOfGroup(e))
			}
			if sealed[v.local.Type] {
				b.fail(e.Pos(), "E_TYPE", "%s %s cannot be used as a value", v.local.Type, e.Name)
			}
			if v.pointer {
				b.fail(e.Pos(), "E_TYPE", "%s is a pointer, write *%s for a copy of the whole value", e.Name, e.Name)
			}
			return b.get(v.local)
		}
		if c, ok := b.consts[b.sym(e)]; ok {
			if v := b.tested(e, c); v != nil {
				return v
			}
			return b.lit(c)
		}
		if l := b.laters[b.sym(e)]; l != nil {
			return b.hole(l)
		}
		if p := b.placeOf(e); p != nil {
			return b.fetch(p)
		}
		b.noError(e)
		b.missing(e)
		b.fail(e.Pos(), "E_TYPE", "%s is not a value%s", e.Name, b.valueless(e.Name, b.sym(e)))
	case *ast.CallExpr:
		vs := b.call(e)
		if len(vs) != 1 {
			b.fail(e.Pos(), "E_TYPE", "want one value, got %d", len(vs))
		}
		return vs[0]
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			v := b.truth(e.X)
			return b.one("!", v.Type, v)
		}
		if b.unsettled(e) {
			n, _ := b.compute(e, -1)
			b.holds(e, n, ir.Uint)
			return b.lit(figure(n, ir.Uint))
		}
		return b.flip(e)
	case *ast.BinaryExpr:
		return b.binary(e)
	case *ast.CompositeLit:
		return b.composite(e)
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok && (id.Name == "global" || id.Name == "app") {
			return b.context(id.Name, e.Sel)
		}
		if id, ok := e.X.(*ast.Ident); ok && (id.Name == "avm" || id.Name == "itxn") {
			b.fail(e.Pos(), "E_TYPE", "%s.%s is not a value%s", id.Name, e.Sel.Name, b.offered(id.Name, e.Sel.Name))
		}
		if b.isHandle(e.X) {
			return b.field(e.X, e.Sel, nil)
		}
		if p := b.partOf(e); p != nil {
			return p.read()
		}
		b.unbound(e)
		v := b.expr(b.deref(e.X))
		return b.read(b.step(v.Type, e), v)
	case *ast.IndexExpr:
		if s, ok := e.X.(*ast.SelectorExpr); ok && b.isHandle(s.X) {
			return b.field(s.X, s.Sel, e.Index)
		}
		if p := b.placeOf(e); p != nil {
			return b.fetch(p)
		}
		if p := b.partOf(e); p != nil {
			return p.read()
		}
		v := b.expr(b.pointed(e))
		if base(v.Type) == ir.Bytes {
			return b.one("getbyte", "byte", v, b.want(e.Index, ir.Uint))
		}
		return b.read(b.step(v.Type, e), v)
	case *ast.SliceExpr:
		return b.slice(e)
	case *ast.StarExpr:
		v, _ := b.find(b.pointee(e).Name)
		return b.get(v.local)
	case *held:
		return b.held(e)
	}
	b.fail(e.Pos(), "E_TYPE", "expected a value")
	return nil
}

var wordOps = map[token.Token]string{token.ADD: "+", token.SUB: "-", token.MUL: "*", token.QUO: "/", token.REM: "%",
	token.AND: "&", token.OR: "|", token.XOR: "^", token.SHL: "shl", token.SHR: "shr"}
var orderOps = map[token.Token]string{token.LSS: "<", token.LEQ: "<=", token.GTR: ">", token.GEQ: ">="}

func (b *body) binary(e *ast.BinaryExpr) *ir.Value {
	if e.Op == token.LAND || e.Op == token.LOR {
		return b.shortCircuit(e)
	}
	if v, ok := b.exact(e); ok {
		return v
	}
	if e.Op == token.SHL || e.Op == token.SHR {
		return b.shiftBits(e)
	}
	x, y := b.pair(e)
	if x.Type != y.Type {
		b.fail(e.OpPos, "E_TYPE", "operator %s on %s and %s%s", e.Op, x.Type, y.Type, b.between(x.Type, y.Type))
	}
	if (e.Op == token.QUO || e.Op == token.REM) && b.zeroOf(e.Y) {
		b.fail(e.Y.Pos(), "E_TYPE", "division by zero")
	}
	bits, fixed := width(x.Type)
	switch {
	case large(base(x.Type)):
		return b.large(e, x, y)
	case (e.Op == token.EQL || e.Op == token.NEQ) && b.compound(x.Type):
		return b.equals(e, x, y)
	case fixed && bits > 64 && orderOps[e.Op] != "":
		return b.one("b"+orderOps[e.Op], ir.Bool, x, y)
	case (e.Op == token.EQL || e.Op == token.NEQ) && (scalar(x.Type) != nil || strings.HasPrefix(string(x.Type), opaque+comparable)):
		return b.one(e.Op.String(), ir.Bool, x, y)
	case fixed && orderOps[e.Op] != "":
		return b.one(orderOps[e.Op], ir.Bool, x, y)
	case base(x.Type) == ir.Uint && wordOps[e.Op] != "":
		return b.one(wordOps[e.Op], x.Type, x, y)
	case base(x.Type) == ir.Uint && e.Op == token.AND_NOT: // x & ^y
		return b.one("&", x.Type, x, b.one("~", x.Type, y))
	case wide(x.Type) && wideOps[e.Op] != "":
		return b.combineBits(e, x, y)
	case isInteger(x.Type) && arithmeticOps[e.Op]:
		return b.calculated(e.Op, x, y)
	case isInteger(x.Type) && wideOps[e.Op] != "":
		return b.smallBits(e.Op, x, y)
	case text(x.Type) && e.Op == token.ADD:
		return b.one("concat", x.Type, x, y)
	}
	b.fail(e.OpPos, "E_TYPE", "operator %s is not defined on %s%s", e.Op, x.Type, b.calculate(e.Op, x.Type))
	return nil
}

func (b *body) shortCircuit(e *ast.BinaryExpr) *ir.Value {
	x := b.truth(e.X)
	rest, short, end := &ir.Block{}, &ir.Block{}, &ir.Block{Params: []*ir.Value{b.value(ir.Bool)}}
	if e.Op == token.LAND {
		b.branch(x, rest, short)
	} else {
		b.branch(x, short, rest)
	}
	b.start(rest)
	y := b.truth(e.Y)
	if t := b.mixed(e, b.kindOf(e.X, x), b.kindOf(e.Y, y)); t != "" {
		end.Params[0].Type = t
	}
	b.leave(ir.Jump, []*ir.Value{y}, end)
	b.start(short)
	b.leave(ir.Jump, []*ir.Value{b.flag(e.Op == token.LOR)}, end)
	b.start(end)
	return end.Params[0]
}

// splits reports whether cond evaluates only a part of e on some path.
func splits(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return splits(x.X)
	case *ast.UnaryExpr:
		return splits(x.X)
	case *ast.BinaryExpr:
		return x.Op == token.LAND || x.Op == token.LOR
	}
	return false
}

// test starts yes where e holds and goes to no where it does not. It returns
// the names of map entries that both ways have.
func (b *body) test(e ast.Expr, yes, no *ir.Block) map[string]*ir.Value {
	names := b.names
	if !b.guard(func() {
		done := b.here(e)
		b.cond(e, yes, no)
		done()
	}) {
		// Check both ways even though the condition failed.
		if b.cur == nil {
			b.start(&ir.Block{})
		}
		b.branch(b.flag(true), yes, no)
	}
	if !splits(e) {
		names = b.names
	}
	b.start(yes)
	b.names = names
	return names
}

// cond branches on e without materializing short-circuit results. It returns
// the type of e, if that has one.
func (b *body) cond(e ast.Expr, yes, no *ir.Block) ir.Type {
	t := b.ways(e, yes, no)
	if b.nameless[e] && t != "" && t != ir.Bool {
		b.fail(e.Pos(), "E_TYPE", "want %s, got %s%s", ir.Bool, t, b.remedy(ir.Bool, t))
	}
	return t
}

func (b *body) ways(e ast.Expr, yes, no *ir.Block) ir.Type {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return b.cond(x.X, yes, no)
	case *ast.UnaryExpr:
		if x.Op == token.NOT {
			return b.cond(x.X, no, yes)
		}
	case *ast.BinaryExpr:
		if x.Op == token.LAND || x.Op == token.LOR {
			next, t := &ir.Block{}, ir.Type("")
			if x.Op == token.LAND {
				t = b.cond(x.X, next, no)
			} else {
				t = b.cond(x.X, yes, next)
			}
			b.start(next)
			return b.mixed(x, t, b.cond(x.Y, yes, no))
		}
	}
	v := b.truth(e)
	b.branch(v, yes, no)
	return b.kindOf(e, v)
}

func itoa(n int) string { return strconv.Itoa(n) }
