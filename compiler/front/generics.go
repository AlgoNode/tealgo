package front

import (
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file compiles functions with type parameters. Each distinct set of
// types makes one private function, which is that of a source where the types
// are written out. Before that, the declaration itself is checked in trials,
// which make no code: once for each type that a constraint lists. A trial gives
// a type parameter a name of its own, so it mixes with the type that it stands
// for as Go lets it: as any declared type does. A record has no fields there,
// and the types behind any and comparable have no operators either.

type generic struct {
	params []*ast.Ident
	limits []limit
	made   map[string]*function // by the name with its types
}

// limit is a constraint: any, comparable or the types that it lists. A type
// with ~ in front stands for all types over that number type.
type limit struct {
	any, equal bool
	types      []ir.Type
}

// No type of a source has these words, because they end with a blank.
const (
	opaque     = "any "
	comparable = "comparable "
	own        = "own " // an array or a record
)

// hidden reports a type parameter over an array or a record.
func hidden(t ir.Type) bool { return strings.HasPrefix(string(t), own) }

func (l limit) String() string {
	var names []string
	for _, t := range l.types {
		names = append(names, shown(t))
	}
	return strings.Join(names, " | ")
}

// unionOf returns the types of a declared constraint such as
// interface{ uint64 | bool }, or nil for a remote interface.
func unionOf(t *ast.InterfaceType) ast.Expr {
	if len(t.Methods.List) != 1 || len(t.Methods.List[0].Names) != 0 {
		return nil
	}
	switch x := t.Methods.List[0].Type.(type) {
	case *ast.BinaryExpr:
		return x
	case *ast.UnaryExpr: // ~uint64
		return x
	}
	return nil
}

func (u *unit) genericSyntax(f *ast.FuncDecl) {
	if f.Recv != nil {
		u.fail(f.Type.TypeParams.List[0].Pos(), "E_SYNTAX", "a method has no type parameters, write a function")
	}
	if marks := u.marks[f]; len(marks) > 0 {
		u.fail(marks[0].at.Pos(), "E_DIRECTIVE", "an entry point has no type parameters, write one that calls this function")
	}
	for _, p := range f.Type.TypeParams.List {
		u.limitSyntax(p.Type)
	}
}

func (u *unit) limitSyntax(e ast.Expr) {
	switch x := e.(type) {
	case *ast.BinaryExpr:
		if x.Op == token.OR {
			u.limitSyntax(x.X)
			u.limitSyntax(x.Y)
			return
		}
	case *ast.UnaryExpr:
		if x.Op == token.TILDE {
			u.typeSyntax(x.X)
			return
		}
	case *ast.InterfaceType:
		u.fail(e.Pos(), "E_SYNTAX", "a constraint is any, comparable or types with | between them")
	}
	u.typeSyntax(e)
}

// parameters resolves the type parameters of a function.
func (u *unit) parameters(f *function) {
	seen := map[string]bool{}
	for _, p := range f.decl.Type.TypeParams.List {
		l := u.limit(p.Type)
		for _, id := range p.Names {
			if id.Name == "_" || reserved(id.Name) || seen[id.Name] || u.taken[u.sym(id)] {
				u.fail(id.Pos(), "E_NAME", "type parameter %s conflicts with another name%s", id.Name, u.clash(id))
			}
			seen[id.Name] = true
			f.generic.params, f.generic.limits = append(f.generic.params, id), append(f.generic.limits, l)
		}
	}
}

func (u *unit) limit(e ast.Expr) limit {
	switch x := e.(type) {
	case *ast.BinaryExpr:
		l := u.limit(x.X)
		more := u.limit(x.Y)
		if l.types == nil || more.types == nil {
			u.fail(e.Pos(), "E_TYPE", "any and comparable stand alone")
		}
		for _, t := range more.types {
			for _, other := range l.types {
				if a, b := meant(t), meant(other); a == b {
					u.fail(x.Y.Pos(), "E_TYPE", "the constraint lists %s twice%s", shown(t), twins(t, other))
				} else if a == over(b) || b == over(a) {
					u.fail(x.Y.Pos(), "E_TYPE", "the constraint lists %s twice, %s has it too", shown(min(t, other)), shown(max(t, other)))
				}
			}
			l.types = append(slices.Clone(l.types), t)
		}
		return l
	case *ast.UnaryExpr:
		t := u.typeOf(x.X)
		if !nameable(base(t)) {
			u.fail(e.Pos(), "E_TYPE", "~ stands before a number type, bool, string, bytes or address, not before %s", shown(t))
		} else if t != base(t) {
			u.fail(e.Pos(), "E_TYPE", "%s is a type over %s itself, write %s", shown(t), base(t), over(t))
		}
		return limit{types: []ir.Type{over(t)}}
	case *ast.Ident:
		symbol := u.sym(x)
		if of := u.limits[symbol]; of != nil {
			if u.open[symbol] {
				u.fail(x.Pos(), "E_CYCLE", "constraint %s contains itself", x.Name)
			}
			u.open[symbol] = true
			defer delete(u.open, symbol)
			return u.limit(of)
		}
		if !u.taken[symbol] && (x.Name == "any" || x.Name == "comparable") {
			return limit{any: x.Name == "any", equal: x.Name == "comparable"}
		}
	}
	return limit{types: []ir.Type{u.typeOf(e)}}
}

// over stands for all types over the type of t, as ~uint64 does.
func over(t ir.Type) ir.Type {
	if nameable(base(t)) {
		return "~" + base(t)
	}
	return t
}

// allows reports whether a type argument meets a constraint.
func (u *unit) allows(l limit, t ir.Type) bool {
	switch {
	case l.any:
		return u.layout(t) != nil || large(base(t))
	case l.equal:
		return scalar(t) != nil || large(base(t)) || strings.HasPrefix(string(t), opaque+comparable) || u.layout(t) != nil && u.growing(t) == ""
	}
	t = u.behind(t)
	return slices.ContainsFunc(l.types, func(of ir.Type) bool { return meant(of) == meant(t) || meant(of) == meant(over(t)) })
}

// behind finds the type that a type parameter has in a trial.
func (u *unit) behind(t ir.Type) ir.Type {
	if of := u.stands[t]; of != "" {
		return of
	}
	return t
}

// within runs a step in which the type parameters of f are types. Those of a
// function that is in progress mean nothing there.
func (u *unit) within(f *function, types []ir.Type, step func()) {
	before := u.bound
	for name := range before {
		delete(u.taken, name)
	}
	u.bound = map[string]ir.Type{}
	for i, id := range f.generic.params {
		u.bound[u.sym(id)], u.taken[u.sym(id)] = types[i], true
	}
	defer func() {
		for name := range u.bound {
			delete(u.taken, name)
		}
		u.bound = before
		for name := range before {
			u.taken[name] = true
		}
	}()
	step()
}

// trials checks the declaration of every generic function, called or not.
func (u *unit) trials() {
	found, checks := false, maps.Clone(u.checks)
	u.trial = true
	for _, d := range u.decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Type.TypeParams != nil {
			if fn := u.funcs[u.sym(f.Name)]; fn != nil && fn.decl == f && !fn.bad {
				u.try(fn)
				found = true
			}
		}
	}
	u.trial, u.checks = false, checks
	if found {
		n := len(u.errs)
		u.cycles()
		u.circular = len(u.errs) > n
		for _, f := range u.funcs {
			if f.generic != nil {
				f.fn.Blocks = nil
			}
		}
	}
}

// under is the type behind one that a constraint lists.
func under(t ir.Type) ir.Type { return base(ir.Type(strings.TrimPrefix(string(t), "~"))) }

// try checks a function with the first type of every parameter, then with each
// other type in turn. It stops at the first set of types with an error.
func (u *unit) try(f *function) {
	var first []ir.Type
	sets := [][]ir.Type{nil}
	stand := func(i int, t ir.Type) ir.Type {
		name := f.generic.params[i].Name
		out := ir.Type(opaque + name)
		if f.generic.limits[i].equal {
			out = ir.Type(opaque + comparable + name)
		}
		if l := u.layouts[t]; l != nil {
			out = ir.Type(own + name)
			mine := *l
			mine.name, mine.symbol, mine.names = name, string(out), nil
			for _, field := range l.names {
				mine.names = append(mine.names, field+" ") // which no source can write
			}
			u.layouts[out] = &mine
		} else if t != "" {
			u.renames = true
			out = under(t) + " " + out
		}
		u.stands[out] = t
		u.split[out] = slices.ContainsFunc(f.generic.limits[i].types, func(other ir.Type) bool { return meant(under(other)) != meant(under(t)) && !u.alike(other, t) })
		return out
	}
	for i, l := range f.generic.limits {
		if l.types == nil {
			first = append(first, "")
			continue
		}
		first = append(first, l.types[0])
		for _, t := range l.types[1:] {
			sets = append(sets, append(slices.Clone(first[:i]), t))
		}
	}
	sets[0] = first
	for n, set := range sets {
		types := slices.Clone(first)
		copy(types, set)
		known := len(u.errs)
		maps.DeleteFunc(u.layouts, func(t ir.Type, _ *layout) bool { return strings.Contains(string(t), own) }) // T had another form before
		var notes []string
		for i, t := range types {
			if len(f.generic.limits[i].types) > 1 {
				notes = append(notes, f.generic.params[i].Name+" is "+shown(t))
			}
			types[i] = stand(i, t)
			if base(types[i]) == types[i] && strings.HasPrefix(string(types[i]), opaque) {
				u.layouts[types[i]] = &layout{shape: shape{size: 1}, wire: string(types[i])}
			}
		}
		g := f
		if n > 0 {
			g = &function{decl: f.decl, fn: &ir.Func{Name: f.fn.Name}}
		}
		u.within(f, types, func() { u.make(g) })
		if len(u.errs) > known {
			for i := range u.errs[known:] {
				if len(notes) > 0 {
					u.errs[known+i].Reason += ", when " + strings.Join(notes, " and ")
				}
			}
			f.bad = true
			return
		}
	}
}

// make resolves the signature of a function and lowers its body.
func (u *unit) make(f *function) {
	if f.bad = !u.guard(func() { u.signature(f) }); !f.bad {
		newBody(u, f.fn).run(f)
	}
}

// through runs a step on the declaration of f and moves the first error in it
// to the call that is the reason.
func (b *body) through(e *ast.CallExpr, f *function, types []ir.Type, step func()) {
	known := len(b.errs)
	ok := b.guard(func() { b.within(f, types, step) })
	if !ok && len(b.errs) == known {
		panic(bail{}) // reported before
	}
	if len(b.errs) > known {
		first := b.errs[known]
		b.errs = b.errs[:known]
		b.fail(e.Pos(), first.ID, "%s has no form for these types: %s:%d:%d: %s", instanceName(f, types), first.File, first.Line, first.Col, first.Reason)
	}
}

func instanceName(f *function, types []ir.Type) string {
	var names []string
	for _, t := range types {
		names = append(names, strings.ReplaceAll(shown(t), " ", "/")) // a blank would end a label
	}
	return f.fn.Name + "[" + strings.Join(names, ",") + "]"
}

// instantiate lowers a call of a generic function. The type parameters come
// from the types that the call gives, then from the arguments, and at last a
// number without a type is a uint64. The arguments are evaluated once, in order.
func (b *body) instantiate(e *ast.CallExpr, f *function, given []ast.Expr) []*ir.Value {
	if f.bad || b.circular {
		panic(bail{})
	}
	g := f.generic
	types := make([]ir.Type, len(g.params))
	allowed := func(at token.Pos, i int) {
		if l := g.limits[i]; types[i] != "" && !b.allows(l, types[i]) {
			switch {
			case l.any:
				b.fail(at, "E_TYPE", "%s cannot be %s", g.params[i].Name, types[i])
			case l.equal:
				b.fail(at, "E_TYPE", "%s has to be comparable with ==, %s is not", g.params[i].Name, types[i])
			}
			b.fail(at, "E_TYPE", "%s of %s cannot be %s, only %s", g.params[i].Name, f.fn.Name, types[i], l)
		}
	}
	if len(given) > len(types) {
		b.fail(given[len(types)].Pos(), "E_TYPE", "%s has %d type parameters, got %d types", f.fn.Name, len(types), len(given))
	}
	for i, x := range given {
		types[i] = b.typeOf(x)
		allowed(x.Pos(), i)
	}
	if e.Ellipsis.IsValid() {
		b.fail(e.Ellipsis, "E_SYNTAX", "variadic calls are not supported")
	}
	var wants []ast.Expr
	for _, p := range f.decl.Type.Params.List {
		for range p.Names {
			wants = append(wants, p.Type)
		}
	}
	results := b.spread(e, f.fn.Name, len(wants)) // of g in f(g())
	at := func(i int) ast.Expr { return e.Args[min(i, len(e.Args)-1)] }
	type number struct{ at, param int }
	var numbers, late []number // constants before anything tells their type
	var open []*later          // the place of each of the numbers
	var lists []int            // arguments that told the type of their elements
	var args []*ir.Value
	for i := range wants {
		a := at(i)
		if kind := transactionNamed(wants[i]); kind != "" {
			if results != nil {
				b.fits(results[i], ir.Group, a) // which no result is
			}
			args = append(args, b.transaction(a, kind))
			continue
		}
		k := b.unknownIn(f, types, wants[i])
		if k < 0 {
			var t ir.Type
			b.through(e, f, types, func() { t = b.typeOf(wants[i]) })
			if results != nil {
				args = append(args, b.fits(results[i], t, a))
			} else {
				args = append(args, b.want(a, t))
			}
			continue
		}
		if _, direct := wants[i].(*ast.Ident); direct && results == nil && (b.numeral(a) != nil || b.unsettled(a) || b.outermost(a) != nil) {
			numbers, open = append(numbers, number{i, k}), append(open, b.later(a))
			args = append(args, nil)
			continue
		}
		var v *ir.Value
		if results != nil {
			v = results[i]
		} else {
			v = b.expr(a)
		}
		if _, direct := wants[i].(*ast.Ident); direct && results == nil && (v.Type == ir.Bytes && b.spelled(a) || v.Type == ir.Bool && b.unfixed(a)) {
			args, late = append(args, v), append(late, number{i, k})
			continue
		}
		if _, direct := wants[i].(*ast.Ident); !direct && v.Type == ir.Bytes && b.spelled(a) {
			b.fail(a.Pos(), "E_TYPE", "a text in quotes does not tell that %s is byte: write bytes(...) around it, or %s[byte](...)", g.params[k].Name, f.fn.Name)
		}
		if !b.unify(e, f, types, wants[i], v.Type) {
			b.fail(a.Pos(), "E_TYPE", "%s does not match the type of the parameter", v.Type)
		}
		if _, direct := wants[i].(*ast.Ident); !direct {
			lists = append(lists, i)
		}
		args = append(args, v)
	}
	for _, n := range late { // as in Go, what has a type goes first
		if types[n.param] == "" {
			types[n.param] = args[n.at].Type
		}
		if args[n.at] = b.suits(args[n.at], types[n.param], e.Args[n.at]); args[n.at].Type != types[n.param] {
			b.fail(e.Args[n.at].Pos(), "E_TYPE", "want %s, got %s%s", types[n.param], args[n.at].Type, b.remedy(types[n.param], args[n.at].Type))
		}
	}
	for i, n := range numbers {
		if types[n.param] == "" {
			if lit := b.numeral(e.Args[n.at]); lit != nil && lit.Kind == token.FLOAT {
				b.fail(e.Args[n.at].Pos(), "E_TYPE", "a decimal literal does not tell its type, write %s[...](...)", f.fn.Name)
			}
			types[n.param] = ir.Uint
		}
		if args[n.at] = b.settle(open[i], types[n.param], open[i:]); args[n.at] == nil {
			b.fail(e.Args[n.at].Pos(), "E_TYPE", "want %s, got a number", types[n.param])
		}
	}
	for i, t := range types {
		if t == "" {
			b.fail(e.Pos(), "E_TYPE", "the arguments do not tell %s, write %s[...](...)", g.params[i].Name, f.fn.Name)
		}
		allowed(e.Pos(), i)
	}
	for _, i := range lists { // an array with a name fits one without
		var t ir.Type
		b.through(e, f, types, func() { t = b.typeOf(wants[i]) })
		if args[i] = b.suits(args[i], t, nil); args[i].Type != t {
			b.fail(at(i).Pos(), "E_TYPE", "want %s, got %s%s", t, args[i].Type, b.remedy(t, args[i].Type))
		}
	}
	if b.trial { // only the types of the results matter, and who calls whom
		sig := &function{decl: f.decl, fn: &ir.Func{}}
		b.through(e, f, types, func() { b.unit.signature(sig) })
		in := &ir.Instr{Op: ir.OpCall, Callee: f.fn, Args: args}
		for _, t := range sig.fn.Results {
			in.Res = append(in.Res, b.value(t))
		}
		b.add(in)
		return in.Res
	}
	name := instanceName(f, types)
	made := g.made[name]
	if made == nil {
		made = &function{decl: f.decl, fn: &ir.Func{Name: name}}
		g.made[name], b.funcs[name] = made, made
		b.through(e, f, types, func() { b.make(made) })
	}
	if made.bad {
		panic(bail{})
	}
	return b.enters(made.fn, args)
}

// unknownIn returns the first type parameter in a type that has no type yet,
// or a negative number.
func (u *unit) unknownIn(f *function, types []ir.Type, e ast.Expr) int {
	switch e := e.(type) {
	case *ast.ArrayType:
		return u.unknownIn(f, types, e.Elt)
	case *ast.Ident:
		return slices.IndexFunc(f.generic.params, func(p *ast.Ident) bool { return p.Name == e.Name && types[slices.Index(f.generic.params, p)] == "" })
	}
	return -1
}

// unify learns the unknown type parameter in the type of a parameter.
func (b *body) unify(e *ast.CallExpr, f *function, types []ir.Type, want ast.Expr, got ir.Type) bool {
	switch x := want.(type) {
	case *ast.Ident:
		types[b.unknownIn(f, types, x)] = got
		return true
	case *ast.ArrayType:
		if got == ir.Bytes && x.Len == nil {
			return b.unify(e, f, types, x.Elt, "byte")
		}
		l := b.layout(got)
		if l == nil || !l.list {
			return false
		}
		n := uint64(0)
		if x.Len != nil {
			n = b.length(x.Len)
		}
		return n == l.n && b.unify(e, f, types, x.Elt, l.of)
	}
	return false
}
