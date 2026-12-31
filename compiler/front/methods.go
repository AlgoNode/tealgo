package front

import (
	"go/ast"
	"go/token"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file gives records and named number types their methods. A method is a
// private function with the receiver as its first parameter. Its name in the
// build is that of the type, a dot and its own. If the receiver is a pointer,
// the new value of it is the last result, which the call writes back.

// receiver returns the type that a method belongs to, or nil if the source has
// anything but a name there, and whether the receiver is a pointer.
func receiver(d *ast.FuncDecl) (of *ast.Ident, pointer bool) {
	if len(d.Recv.List) != 1 {
		return nil, false
	}
	t := d.Recv.List[0].Type
	if star, ok := t.(*ast.StarExpr); ok {
		t, pointer = star.X, true
	}
	of, _ = t.(*ast.Ident)
	return of, pointer
}

// receiverName returns the name of a receiver. One without a name is _, as in Go.
func receiverName(d *ast.FuncDecl) *ast.Ident {
	r := d.Recv.List[0]
	if len(r.Names) == 0 {
		return &ast.Ident{NamePos: r.Pos(), Name: "_"}
	}
	return r.Names[0]
}

func (u *unit) receiverSyntax(d *ast.FuncDecl) {
	if marks := u.marks[d]; len(marks) > 0 {
		u.fail(marks[0].at.Pos(), "E_DIRECTIVE", "a method is no entry point, write a function that calls it")
	}
	of, _ := receiver(d)
	if of == nil {
		u.fail(d.Recv.Pos(), "E_SYNTAX", "a receiver has a type that this package declares")
	}
}

// attach declares a method. From here on it is a function whose first
// parameter is the receiver.
func (u *unit) attach(d *ast.FuncDecl) {
	of, pointer := receiver(d)
	symbol, spec := u.sym(of), u.types[u.sym(of)]
	_, qualified := u.symbols[of]
	switch {
	case qualified:
		u.fail(of.Pos(), "E_NAME", "%s belongs to another package, only that one can declare its methods", of.Name)
	case spec == nil && !u.taken[symbol] && (reserved(of.Name) || scalar(ir.Type(of.Name)) != nil):
		u.fail(of.Pos(), "E_TYPE", "%s is built in and has no methods, declare a type of your own", of.Name)
	case spec == nil && !u.taken[symbol]:
		u.fail(of.Pos(), "E_NAME", "unknown type %s", of.Name)
	case spec == nil:
		u.fail(of.Pos(), "E_TYPE", "%s is no type of values and has no methods", of.Name)
	case d.Name.Name == "_":
		u.fail(d.Name.Pos(), "E_NAME", "a method needs a name")
	}
	for _, f := range u.fieldsBehind(spec) {
		for _, id := range f.Names {
			if id.Name == d.Name.Name {
				u.fail(d.Name.Pos(), "E_NAME", "%s has a field %s", of.Name, id.Name)
			}
		}
	}
	name := symbol + "." + d.Name.Name
	if u.funcs[name] != nil {
		u.fail(d.Name.Pos(), "E_NAME", "%s already has a method %s", of.Name, d.Name.Name)
	}
	u.symbols[d.Name] = name
	first := &ast.Field{Names: []*ast.Ident{receiverName(d)}, Type: of}
	d.Type.Params.List = append([]*ast.Field{first}, d.Type.Params.List...)
	u.funcs[name] = &function{decl: d, fn: &ir.Func{Name: name}, method: true, pointer: pointer}
}

// fieldsBehind returns the fields of a record, also through types that are
// declared over it. The types are not resolved yet, so one can be over itself.
func (u *unit) fieldsBehind(spec *ast.TypeSpec) []*ast.Field {
	for seen := map[*ast.TypeSpec]bool{}; spec != nil && !seen[spec]; {
		seen[spec] = true
		switch t := spec.Type.(type) {
		case *ast.StructType:
			return t.Fields.List
		case *ast.Ident:
			spec = u.types[u.sym(t)]
		default:
			return nil
		}
	}
	return nil
}

// methodOf finds a method of a type, or returns nil.
func (u *unit) methodOf(t ir.Type, name string) *function {
	symbol := ""
	if l := u.layouts[t]; l != nil {
		symbol = l.symbol
	} else if of := base(t); of != t {
		symbol = string(t[len(of)+1:])
	}
	if f := u.funcs[symbol+"."+name]; symbol != "" && f != nil && f.method {
		return f
	}
	return nil
}

// invoke lowers x.Name(...). The receiver is evaluated first, like the first
// argument of any function.
func (b *body) invoke(e *ast.CallExpr, f *ast.SelectorExpr, param ast.Expr) []*ir.Value {
	b.unbound(f)
	if b.isHandle(f.X) {
		b.ofGroup(f)
	}
	place, id, t := b.place(f.X)
	m := b.methodOf(t, f.Sel.Name)
	if m != nil && m.pointer {
		b.callable(e, f.Sel, m, param)
		return b.change(e, f.Sel, m, place, id)
	}
	v := b.expr(b.deref(f.X))
	if m = b.methodOf(v.Type, f.Sel.Name); m == nil {
		if l := b.layout(v.Type); l != nil {
			for _, name := range l.names {
				if name == f.Sel.Name {
					b.fail(f.Sel.Pos(), "E_TYPE", "%s is a field of %s, not a method", name, v.Type)
				}
			}
		}
		b.fail(f.Sel.Pos(), "E_TYPE", "%s has no method %s%s", v.Type, f.Sel.Name, b.lacks(v.Type, f.Sel.Name))
	}
	b.callable(e, f.Sel, m, param)
	if m.pointer {
		b.fixed(f, m)
	}
	return b.enters(m.fn, append([]*ir.Value{v}, b.arguments(e, m.fn.Name, m.fn.Params[1:])...))
}

// receives is the name of the receiver of a method, or empty.
func (f *function) receives() string {
	if !f.method {
		return ""
	}
	return receiverName(f.decl).Name
}

// wanted lists the results that a return gives. A method that changes its
// receiver has the new value of it behind them.
func (f *function) wanted() []ir.Type {
	if f.pointer && len(f.fn.Results) > 0 {
		return f.fn.Results[:len(f.fn.Results)-1]
	}
	return f.fn.Results
}

// pointee returns the receiver that *p reads or replaces.
func (b *body) pointee(e *ast.StarExpr) *ast.Ident {
	id, _ := ast.Unparen(e.X).(*ast.Ident)
	v, ok := b.find(id.Name)
	if ok && v.local == nil {
		panic(bail{})
	}
	if !v.pointer {
		b.fail(e.Pos(), "E_TYPE", "%s is not the receiver of a method like func (p *T) F(), there are no other pointers", id.Name)
	}
	return id
}

// starless reports a receiver p that is a pointer, without its star.
func (b *body) starless(e ast.Expr) bool {
	_, star := ast.Unparen(e).(*ast.StarExpr)
	_, named := b.deref(e).(*ast.StarExpr)
	return named && !star
}

// deref writes *p for a receiver p in front of a dot.
func (b *body) deref(e ast.Expr) ast.Expr {
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		if v, _ := b.find(id.Name); v.pointer {
			return &ast.StarExpr{Star: id.Pos(), X: id}
		}
	}
	return e
}

// pointed is the list of an element p[i]. As in Go a pointer to an array of a
// fixed length may stand for the array there, and one to a slice may not.
func (b *body) pointed(e *ast.IndexExpr) ast.Expr {
	if !b.starless(e.X) {
		return e.X
	}
	id := ast.Unparen(e.X).(*ast.Ident)
	v, _ := b.find(id.Name)
	if l := b.layout(v.local.Type); l != nil && l.list && l.n == 0 {
		b.fail(id.Pos(), "E_TYPE", "%s is a pointer, write (*%s)[i] for an element", id.Name, id.Name)
	}
	return b.deref(e.X)
}

// place resolves a variable or a part of one, without any code. It returns the
// expression without parentheses, the variable and the type, or no variable
// for everything else.
func (b *body) place(e ast.Expr) (ast.Expr, *ast.Ident, ir.Type) {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return b.place(e.X)
	case *ast.StarExpr:
		if id, ok := ast.Unparen(e.X).(*ast.Ident); ok {
			if v, _ := b.find(id.Name); v.pointer {
				return e, id, v.local.Type
			}
		}
	case *ast.Ident:
		if v, _ := b.find(e.Name); v.local != nil {
			return b.deref(e), e, v.local.Type
		}
	case *ast.SelectorExpr:
		if x, id, t := b.place(e.X); id != nil {
			if l := b.layout(t); l != nil {
				if i := slices.Index(l.names, e.Sel.Name); i >= 0 {
					return &ast.SelectorExpr{X: x, Sel: e.Sel}, id, l.types[i]
				}
			}
		}
	case *ast.IndexExpr:
		if x, id, t := b.place(e.X); id != nil {
			if l := b.layout(t); l != nil && l.list && (l.n > 0 || !b.starless(e.X)) {
				return &ast.IndexExpr{X: x, Lbrack: e.Lbrack, Index: e.Index, Rbrack: e.Rbrack}, id, l.of
			}
		}
	}
	return e, nil, ""
}

// changes reports whether an expression has a call that changes a variable.
func (b *body) changes(e ast.Expr) (yes bool) {
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *held:
			yes = yes || n.first && b.changes(n.Expr)
			return false
		case *ast.CallExpr:
			if f, ok := n.Fun.(*ast.SelectorExpr); ok {
				_, _, t := b.place(f.X)
				m := b.methodOf(t, f.Sel.Name)
				yes = yes || m != nil && m.pointer
			}
		}
		return !yes
	})
	return yes
}

// passing reports a statement that declares nothing for later ones, but has a
// call that changes a variable. The locals behind it end with the statement.
func (b *body) passing(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.ExprStmt:
		return b.changes(s.X)
	case *ast.AssignStmt:
		return s.Tok == token.ASSIGN && slices.ContainsFunc(s.Rhs, b.changes)
	case *ast.IfStmt:
		return b.changes(s.Cond)
	case *ast.SwitchStmt:
		return s.Tag != nil && b.changes(s.Tag)
	case *ast.ForStmt:
		return s.Cond != nil && b.changes(s.Cond)
	case *ast.RangeStmt:
		return b.changes(s.X)
	}
	return false
}

// settled evaluates the indices of a place, in order. Each one other than a
// name or a number goes to a local, as if it had a line of its own.
func (b *body) settled(e ast.Expr) ast.Expr {
	switch e := e.(type) {
	case *ast.SelectorExpr:
		return &ast.SelectorExpr{X: b.settled(e.X), Sel: e.Sel}
	case *ast.IndexExpr:
		x, index := b.settled(e.X), e.Index
		if h, ok := index.(*held); ok { // of x op= y, it has a local
			if h.first {
				b.set(h.local, b.want(h.Expr, ir.Uint))
			}
			index = &held{Expr: h.Expr, local: h.local}
		} else if !again(index) {
			index = b.kept(index, ir.Uint)
		}
		return &ast.IndexExpr{X: x, Lbrack: e.Lbrack, Index: index, Rbrack: e.Rbrack}
	}
	return e
}

// kept evaluates an operand into a local. A number stays, it needs its place.
func (b *body) kept(e ast.Expr, t ir.Type) ast.Expr {
	if b.numeral(e) != nil {
		return e
	}
	b.straight(e)
	v := b.want(e, t)
	l := b.hidden(t)
	b.set(l, v)
	return &held{Expr: e, local: l}
}

// straight notes a call whose results go to variables at once.
func (b *body) straight(e ast.Expr) {
	b.assigned, _ = ast.Unparen(e).(*ast.CallExpr)
}

// change lowers a call of a method with a pointer receiver on a variable or a
// part of one. The function takes the value and returns the new one behind its
// results, so p.Add(x) is p = add(p, x), and v := p.Take() is v, p := take(p).
// Inside of an expression v is a hidden local. As in Go the indices come first,
// then the arguments, then the receiver is read. That order only matters if an
// argument changes the same variable, but any such argument goes to a local, as
// if its call had a line of its own.
func (b *body) change(e *ast.CallExpr, name *ast.Ident, m *function, place ast.Expr, id *ast.Ident) []*ir.Value {
	v, _ := b.find(id.Name)
	if v.fixed {
		b.fail(id.Pos(), "E_TYPE", "%s changes its receiver, but loop binding %s cannot be changed, copy it to a variable first", name.Name, id.Name)
	}
	silent, assigned := len(m.wanted()) == 0, b.assigned == e
	if silent {
		b.push()
		defer b.pop()
	}
	place = b.settled(place)
	args := append([]ast.Expr{place}, e.Args...)
	if slices.ContainsFunc(e.Args, b.changes) {
		for i, a := range e.Args {
			if p := m.fn.Params[i+1]; p.Type == ir.Group {
				args[i+1] = b.keptMember(a, p)
			} else {
				args[i+1] = b.kept(a, p.Type)
			}
		}
	}
	callee := &ast.Ident{NamePos: name.Pos(), Name: m.fn.Name}
	b.symbols[callee] = m.fn.Name
	call := &ast.CallExpr{Fun: callee, Lparen: e.Lparen, Args: args, Rparen: e.Rparen}
	if silent {
		b.assign(&ast.AssignStmt{Lhs: []ast.Expr{place}, TokPos: e.Pos(), Tok: token.ASSIGN, Rhs: []ast.Expr{call}})
		return nil
	}
	vs := b.call(call)
	last := len(vs) - 1
	_, base := steps(place)
	whole := base == place
	if whole && assigned {
		b.set(v.local, vs[last])
		return vs[:last]
	}
	// A part has no assignment together with others: v, q := take(p.Part) and
	// then p.Part = q.
	var locals []*ir.Local
	for _, v := range vs[:last] {
		locals = append(locals, b.hidden(v.Type))
	}
	if whole {
		locals = append(locals, v.local)
	} else {
		locals = append(locals, b.hidden(vs[last].Type))
	}
	for i := last; i >= 0; i-- { // stack order
		b.set(locals[i], vs[i])
	}
	if !whole {
		b.update(place, &held{Expr: e, local: locals[last]})
	}
	var out []*ir.Value
	for _, l := range locals[:last] {
		out = append(out, b.get(l))
	}
	return out
}

// fixed refuses a receiver that is no variable.
func (b *body) fixed(f *ast.SelectorExpr, m *function) {
	const hint = "%s changes its receiver, but %s is in storage: copy the value to a variable, change that and write it back"
	_, from := steps(ast.Unparen(f.X))
	if p := b.placeOf(from); p != nil {
		b.fail(f.X.Pos(), "E_TYPE", hint, f.Sel.Name, p.d.Name)
	}
	if call, ok := ast.Unparen(from).(*ast.CallExpr); ok {
		if s, ok := call.Fun.(*ast.SelectorExpr); ok {
			if d, _ := b.descriptorOf(s.X); d != nil {
				b.fail(f.X.Pos(), "E_TYPE", hint+" with Set", f.Sel.Name, d.Name)
			}
		}
	}
	b.fail(f.X.Pos(), "E_TYPE", "%s changes its receiver, which has to be a variable: assign the value to one first", f.Sel.Name)
}

// callable checks a call of a method apart from its receiver.
func (b *body) callable(e *ast.CallExpr, name *ast.Ident, m *function, param ast.Expr) {
	b.plain(m.fn.Name, param)
	if from := b.home(m.decl.Pos()).pack; from != b.home(name.Pos()).pack && !name.IsExported() {
		b.fail(name.Pos(), "E_NAME", "%s is not exported by package %s", name.Name, from.path)
	}
	if m.bad {
		panic(bail{})
	}
	if m.pointer { // f(g()) is for those that leave the receiver alone
		b.arity(e, m.fn.Name, len(m.fn.Params)-1)
	}
	if e.Ellipsis.IsValid() {
		b.fail(e.Ellipsis, "E_SYNTAX", "variadic calls are not supported")
	}
}

// uncalled refuses a method that is used like a field.
func (b *body) uncalled(t ir.Type, name *ast.Ident) {
	if b.methodOf(t, name.Name) != nil {
		b.fail(name.Pos(), "E_TYPE", "%s is a method of %s and can only be called, there are no method values", name.Name, t)
	}
}

// unbound refuses Type.Name, which Go takes for a function.
func (b *body) unbound(e *ast.SelectorExpr) {
	if id, ok := ast.Unparen(e.X).(*ast.Ident); ok && b.types[b.sym(id)] != nil {
		if _, local := b.find(id.Name); !local {
			b.fail(id.Pos(), "E_TYPE", "%s is a type, call %s on a value of it", id.Name, e.Sel.Name)
		}
	}
}
