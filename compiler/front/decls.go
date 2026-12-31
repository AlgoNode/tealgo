package front

import (
	"cmp"
	"go/ast"
	"go/token"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file holds the declarations of everyday Go:
// constant expressions, named number types, variables with a type, zero values
// and named results, with the built-ins len, min, max and panic. Each form
// gives the instructions of the longer form that it stands for.

// base returns the type behind a declared one that is no record and no array,
// and any other type itself.
func base(t ir.Type) ir.Type {
	if at := strings.IndexByte(string(t), ' '); at >= 0 && (nameable(t[:at]) || large(t[:at])) {
		return t[:at]
	}
	return t
}

// Declared types stand inside others, as in "[3]uint64 State".
var declaredType = regexp.MustCompile(`\b(byte|uint[0-9]+|ufixed[0-9]+x[0-9]+|bool|bytes|string|address|biguint|legacyuint) ([^\]]+)`)

// shown is a type as the source writes it.
func shown(t ir.Type) string {
	return strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(declaredType.ReplaceAllString(string(t), "$2"), comparable, ""), opaque, ""), own, "")
}

// plainType drops the names of declared types, which nothing behind the front
// end knows.
func (u *unit) plainType(t ir.Type) ir.Type {
	if !u.renames {
		return t
	}
	out := ir.Type(declaredType.ReplaceAllString(string(t), "$1"))
	if l := u.layouts[t]; l != nil && u.layouts[out] == nil {
		u.layouts[out] = l
	}
	return out
}

// remedy tells how to cross between two types of one form.
func (u *unit) remedy(want, got ir.Type) string {
	if want == got {
		return ""
	}
	if base(want) != base(got) {
		return u.crossing(want, got)
	}
	return ", convert it with " + shown(want) + "(...)"
}

// defined resolves a declaration such as type State uint64, which names a type
// that has a name.
func (u *unit) defined(id *ast.Ident) ir.Type {
	symbol := u.sym(id)
	if u.open[symbol] {
		u.fail(id.Pos(), "E_CYCLE", "type %s is defined by itself", id.Name)
	}
	if u.broken[symbol] {
		panic(bail{})
	}
	u.open[symbol] = true
	defer delete(u.open, symbol)
	t := ir.Type("")
	if !u.guard(func() {
		under := u.types[symbol].Type
		if t = u.typeOf(under); u.layouts[t] != nil {
			t = u.nameLayout(symbol, t)
		} else if !nameable(base(t)) {
			u.fail(under.Pos(), "E_TYPE", "a declared type stands for a number, bool, string, bytes, address, an array or a record, not for %s", t)
		}
	}) {
		u.broken[symbol] = true
		panic(bail{})
	}
	if u.layouts[t] != nil {
		return t
	}
	u.renames = true
	return base(t) + ir.Type(" "+symbol)
}

func isInteger(t ir.Type) bool {
	_, ok := integer(t)
	return ok
}

// integerNamed returns the unsigned integer type that a callee names, or "".
func (u *unit) integerNamed(callee ast.Expr) ir.Type {
	id, ok := callee.(*ast.Ident)
	if !ok {
		return ""
	}
	if t := u.bound[u.sym(id)]; t != "" {
		if isInteger(t) {
			return t
		}
		return ""
	}
	if spec := u.types[u.sym(id)]; spec != nil {
		if _, named := spec.Type.(*ast.Ident); named {
			if t := u.typeOf(id); isInteger(t) {
				return t
			}
		}
		return ""
	}
	if t := ir.Type(id.Name); isInteger(t) && !u.taken[u.sym(id)] {
		return t
	}
	return ""
}

// as gives a value another type of the same form. The new value stands for the
// old one until erase, so a conversion adds no instruction.
func (b *body) as(v *ir.Value, t ir.Type) *ir.Value {
	if v.Type == t {
		return v
	}
	out := &ir.Value{ID: v.ID, Type: t}
	b.same[out] = v
	return out
}

func (u *unit) real(v *ir.Value) *ir.Value {
	for u.same[v] != nil {
		v = u.same[v]
	}
	return v
}

// erase removes the names of declared types from all code, which then is that of a
// source without them.
func (u *unit) erase(app *App) {
	if !u.renames {
		return
	}
	seen := map[*ir.Local]bool{}
	local := func(l *ir.Local) {
		if l != nil && !seen[l] {
			seen[l], l.Type = true, u.plainType(l.Type)
		}
	}
	made := func(vs []*ir.Value) {
		for _, v := range vs {
			v.Type = u.plainType(v.Type)
		}
	}
	used := func(vs []*ir.Value) {
		for i, v := range vs {
			vs[i] = u.real(v)
		}
	}
	function := func(f *ir.Func) {
		if f == nil {
			return
		}
		for _, p := range f.Params {
			local(p)
		}
		for i, t := range f.Results {
			f.Results[i] = u.plainType(t)
		}
		for _, b := range f.Blocks {
			made(b.Params)
			for _, in := range b.Code {
				local(in.Local)
				used(in.Args)
				made(in.Res)
				in.Const.Type = u.plainType(in.Const.Type)
			}
			used(b.Args)
			for i := range b.Cases {
				b.Cases[i].Type = u.plainType(b.Cases[i].Type)
			}
		}
	}
	for _, f := range u.funcs {
		function(f.fn)
	}
	for _, f := range u.checks {
		function(f)
	}
	function(app.Approval)
	function(app.Clear)
}

// convert lowers T(x). It never changes a number: a constant has to fit T, and
// any other x already has the form of T or is a smaller word.
func (b *body) convert(e *ast.CallExpr, t ir.Type) *ir.Value {
	b.arity(e, shown(t), 1)
	x := e.Args[0]
	if c, ok := b.converted(e); ok {
		return b.lit(c)
	}
	v := b.expr(x)
	bits, fixed := width(v.Type)
	most, _ := integer(t)
	switch {
	case fixed && meant(base(v.Type)) == meant(base(t)):
		return b.viewed(v, t)
	case isInteger(v.Type) && bits < most && most <= 64: // the same number on the stack
		return b.one(ir.OpView, t, v)
	case isInteger(v.Type) || large(base(v.Type)):
		fits := "fails if the value does not fit"
		if isInteger(v.Type) && bits < most {
			fits = "adds the zeros in front"
		}
		b.fail(x.Pos(), "E_TYPE", "%s(x) does not change the width of a %s, write Narrow[%s](x), which %s", t, v.Type, t, fits)
	}
	b.fail(x.Pos(), "E_TYPE", "cannot convert %s to %s%s", v.Type, t, strings.Replace(b.crossing(t, v.Type), "convert it with", "write", 1))
	return nil
}

// converted evaluates T(x) if x is a constant.
func (b *body) converted(e *ast.CallExpr) (ir.Const, bool) {
	if name, _ := bareName(e.Fun); name != "" {
		if _, local := b.find(name); local || !b.whole(e, -1) {
			return ir.Const{}, false
		}
	} else {
		return ir.Const{}, false
	}
	n, t := b.compute(e, -1)
	return figure(n, t), true
}

// constant is one declared constant. A group repeats the type and expression
// of the last line that has any.
type constant struct {
	name        *ast.Ident
	typ, value  ast.Expr
	iota        int
	implied     bool // the expression stands on an earlier line
	twice       bool // a template has a type at its call and here
	begun, done bool
}

// constantSyntax checks a const declaration.
func (u *unit) constantSyntax(d *ast.GenDecl) {
	if len(d.Specs) == 0 {
		u.fail(d.Pos(), "E_SYNTAX", "a group needs a constant")
	}
	values := 0
	for _, s := range d.Specs {
		u.guard(func() {
			s := s.(*ast.ValueSpec)
			switch {
			case len(s.Values) > 0:
				values = len(s.Values)
			case s.Type != nil:
				u.fail(s.Pos(), "E_SYNTAX", "a constant with a type needs a value")
			case values == 0:
				u.fail(s.Pos(), "E_SYNTAX", "the first constant of a group needs a value")
			}
			if values != len(s.Names) {
				u.fail(s.Pos(), "E_SYNTAX", "%d constants for %d values", len(s.Names), values)
			}
			if s.Type != nil {
				u.typeSyntax(s.Type)
			}
			for _, x := range s.Values {
				u.exprSyntax(x)
			}
		})
	}
}

// constantsOf lists the constants of one declaration.
func constantsOf(d *ast.GenDecl) (list []*constant) {
	var from *ast.ValueSpec
	for i, s := range d.Specs {
		s := s.(*ast.ValueSpec)
		implied := len(s.Values) == 0
		if !implied {
			from = s
		}
		for k, name := range s.Names {
			c := &constant{name: name, typ: from.Type, value: from.Values[k], iota: i, implied: implied}
			if _, t := templateOf(c.value); t != nil {
				c.typ, c.twice = t, c.typ != nil
			}
			list = append(list, c)
		}
	}
	return list
}

// define evaluates a constant and those that it needs, each once.
func (u *unit) define(c *constant) {
	if c.done {
		return
	}
	if c.begun {
		u.fail(c.name.Pos(), "E_CYCLE", "constant %s depends on itself", c.name.Name)
	}
	c.begun = true
	defer func() { c.done = true }()
	known, symbol := len(u.errs), u.sym(c.name)
	if c.implied {
		defer u.repeated(c, known)
	}
	s := &ast.ValueSpec{Names: []*ast.Ident{c.name}, Type: c.typ, Values: []ast.Expr{c.value}}
	if isTemplate(c.value) {
		u.templateForm(c)
		u.constant(s)
		return
	}
	defer u.constantly()()
	t := ir.Type("")
	u.settledType(c.value)
	if c.typ != nil {
		if id, ok := c.typ.(*ast.Ident); ok && u.bound[u.sym(id)] != "" {
			u.fail(id.Pos(), "E_TYPE", "a constant cannot have the type %s, as in Go, because that is a type parameter: declare a variable", id.Name)
		}
		t = u.typeOf(c.typ)
	}
	value, untyped := u.evaluate(c.value, t, c.iota)
	if c.name.Name == "_" {
		return
	}
	if untyped != nil {
		u.untyped[symbol] = untyped
	}
	if value.Type != "" {
		u.consts[symbol] = value
	}
	delete(u.broken, symbol)
}

// repeated moves the errors in a repeated expression to the line that repeats
// it.
func (u *unit) repeated(c *constant, known int) {
	from, to := u.files.PositionFor(c.value.Pos(), false), u.files.PositionFor(c.value.End(), false)
	for i := known; i < len(u.errs); i++ {
		if e := u.errs[i]; e.File == from.Filename && e.Offset >= from.Offset && e.Offset < to.Offset {
			at := u.files.PositionFor(c.name.Pos(), false)
			e.Line, e.Col, e.Offset = at.Line, at.Column, at.Offset
			e.Reason = c.name.Name + " repeats an expression: " + e.Reason
			u.errs[i] = e
		}
	}
}

// evaluate returns the value of a constant declared with type t, or without
// one if t is empty. A number without a type is also returned as the literal
// that it stands for. It has no value of its own beyond uint64.
func (u *unit) evaluate(e ast.Expr, t ir.Type, iota int) (ir.Const, *ast.BasicLit) {
	if u.whole(e, iota) {
		n, got := u.compute(e, iota)
		switch {
		case got == "" && t == "":
			if n.Sign() < 0 {
				u.negative(e, "")
				u.fail(e.Pos(), "E_TYPE", "the constant is negative, and no type holds negative numbers")
			}
			if n.BitLen() > 512 {
				u.fail(e.Pos(), "E_TYPE", "the constant does not fit uint512")
			}
			c := ir.Const{}
			if n.IsUint64() {
				c = figure(n, ir.Uint)
			}
			return c, &ast.BasicLit{ValuePos: e.Pos(), Kind: token.INT, Value: n.String()}
		case t == "":
			t = got
		case got != "" && meant(got) != meant(t):
			u.fail(e.Pos(), "E_TYPE", "want %s, got %s%s", t, got, constantRemedy(t, got))
		case !isInteger(t):
			if c, ok := u.number(e, t); ok { // it needs a point
				return c, nil
			}
			u.fail(e.Pos(), "E_TYPE", "want a %s literal, got an integer", t)
		}
		u.holds(e, n, t)
		return figure(n, t), nil
	}
	if lit := u.numeral(e); lit != nil && t == "" {
		return ir.Const{}, lit // a decimal one
	}
	c, ok := u.number(e, t)
	if !ok {
		c, ok = u.known(e)
	}
	if !ok {
		c, ok = u.cast(e, iota)
	}
	if !ok {
		c, ok = u.joined(e, iota)
	}
	if !ok {
		c, ok = u.decided(e, iota)
	}
	if !ok {
		if call, _ := u.laterCall(e); call != nil {
			u.fail(e.Pos(), "E_SYNTAX", "a value that is filled in after the build is no constant: write var, as in %s", laterForm)
		}
		ast.Inspect(e, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && scalar(ir.Type(id.Name)) == nil {
				u.missing(id)
			}
			_, selects := n.(*ast.SelectorExpr)
			return !selects
		})
		u.fail(e.Pos(), "E_SYNTAX", "a constant is a literal or an expression over other constants")
	}
	if c.Type == ir.Bytes && text(t) && (&body{unit: u}).spelled(e) || c.Type == ir.Bool && flags(t) && (&body{unit: u}).unfixed(e) || meant(c.Type) == meant(t) {
		c.Type = t
	}
	if t != "" && c.Type != t {
		u.fail(e.Pos(), "E_TYPE", "want a %s literal, got %s%s", t, c.Type, constantRemedy(t, c.Type))
	}
	return c, nil
}

// cast evaluates T("x") and T(true), as in Go a constant of type T.
func (u *unit) cast(e ast.Expr, iota int) (ir.Const, bool) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return ir.Const{}, false
	}
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return ir.Const{}, false
	}
	t := u.scalarNamed(id)
	if t == "" {
		return ir.Const{}, false
	}
	if c, ok := u.number(call.Args[0], t); ok { // of a fixed-point type
		return c, true
	}
	c, _ := u.evaluate(call.Args[0], "", iota)
	if base(c.Type) != base(t) && !(text(c.Type) && text(t)) {
		instead := ""
		if base(t) == ir.Address {
			instead = ", write Address(\"...\") for the text of an address"
		}
		u.fail(call.Args[0].Pos(), "E_TYPE", "cannot convert %s to %s%s", c.Type, shown(t), instead)
	}
	c.Type = t
	return c, true
}

// joined evaluates a sum of texts. One of string gives that type to quoted text.
func (u *unit) joined(e ast.Expr, iota int) (ir.Const, bool) {
	sum, ok := ast.Unparen(e).(*ast.BinaryExpr)
	if !ok || sum.Op != token.ADD {
		return ir.Const{}, false
	}
	x, _ := u.evaluate(sum.X, "", iota)
	y, _ := u.evaluate(sum.Y, "", iota)
	if b := (&body{unit: u}); text(y.Type) && b.spelled(sum.X) {
		x.Type = y.Type
	} else if text(x.Type) && b.spelled(sum.Y) {
		y.Type = x.Type
	}
	if !text(x.Type) || x.Type != y.Type {
		u.fail(sum.OpPos, "E_TYPE", "operator + on %s and %s in a constant", x.Type, y.Type)
	}
	if x.Data += y.Data; len(x.Data) > 4096 {
		u.fail(e.Pos(), "E_TYPE", "a constant holds at most 4096 bytes")
	}
	return x, true
}

// operands returns the numbers on both sides of an operator and their type,
// which is "" if neither has one.
func (u *unit) operands(x *ast.BinaryExpr, iota int) (a, b *big.Int, t ir.Type) {
	a, left := u.compute(x.X, iota)
	b, right := u.compute(x.Y, iota)
	switch t = left; {
	case left == "" && right != "":
		t = right
		u.holds(x.X, a, t)
	case left != "" && right == "":
		u.holds(x.Y, b, t)
	case meant(left) != meant(right):
		u.fail(x.OpPos, "E_TYPE", "operator %s on %s and %s%s", x.Op, left, right, constantRemedy(left, right))
	}
	return a, b, t
}

// decided evaluates a truth over constants: a comparison and what ! && || make
// of truths. A comparison has no type of its own, as in Go.
func (u *unit) decided(e ast.Expr, iota int) (ir.Const, bool) {
	b := &body{unit: u}
	both := func(e *ast.BinaryExpr) (x, y ir.Const) {
		x, left := u.evaluate(e.X, "", iota)
		y, right := u.evaluate(e.Y, "", iota)
		if left != nil {
			x.Type = "number"
		}
		if right != nil {
			y.Type = "number"
		}
		switch free := func(e ast.Expr) bool { return b.spelled(e) || b.unfixed(e) }; {
		case base(x.Type) == base(y.Type) && free(e.X), text(x.Type) && text(y.Type) && free(e.X):
			x.Type = y.Type
		case base(x.Type) == base(y.Type) && free(e.Y), text(x.Type) && text(y.Type) && free(e.Y):
			y.Type = x.Type
		}
		if x.Type != y.Type || !flags(x.Type) && !text(x.Type) {
			u.fail(e.OpPos, "E_TYPE", "operator %s on %s and %s in a constant", e.Op, x.Type, y.Type)
		}
		return x, y
	}
	truth := func(on bool, t ir.Type) (ir.Const, bool) {
		c := ir.Const{Type: t}
		if on {
			c.Word = 1
		}
		return c, true
	}
	switch e := ast.Unparen(e).(type) {
	case *ast.UnaryExpr:
		if e.Op != token.NOT {
			break
		}
		c, _ := u.evaluate(e.X, "", iota)
		if !flags(c.Type) {
			u.fail(e.X.Pos(), "E_TYPE", "want bool, got %s", c.Type)
		}
		return truth(c.Word == 0, c.Type)
	case *ast.BinaryExpr:
		switch e.Op {
		case token.LAND, token.LOR:
			x, y := both(e)
			if !flags(x.Type) {
				u.fail(e.OpPos, "E_TYPE", "operator %s on %s and %s in a constant", e.Op, x.Type, y.Type)
			}
			if e.Op == token.LAND {
				return truth(x.Word&y.Word == 1, x.Type)
			}
			return truth(x.Word|y.Word == 1, x.Type)
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
			if u.whole(e.X, iota) && u.whole(e.Y, iota) {
				a, b, _ := u.operands(e, iota)
				return truth(compared(e.Op, a.Cmp(b)), ir.Bool)
			}
			x, y := both(e)
			if e.Op != token.EQL && e.Op != token.NEQ {
				u.fail(e.OpPos, "E_TYPE", "operator %s is for numbers in a constant, not for %s", e.Op, x.Type)
			}
			return truth((x == y) == (e.Op == token.EQL), ir.Bool)
		}
	}
	return ir.Const{}, false
}

// compared applies a comparison to the sign of x - y.
func compared(op token.Token, sign int) bool {
	switch op {
	case token.EQL:
		return sign == 0
	case token.NEQ:
		return sign != 0
	case token.LSS:
		return sign < 0
	case token.LEQ:
		return sign <= 0
	case token.GTR:
		return sign > 0
	}
	return sign >= 0
}

// settle defines a constant that another one names before its turn.
func (u *unit) settle(id *ast.Ident) {
	symbol := u.sym(id)
	if c := u.constants[symbol]; c != nil {
		u.define(c)
		if u.broken[symbol] {
			panic(bail{})
		}
	}
}

var exactOps = map[token.Token]func(z, x, y *big.Int) *big.Int{token.ADD: (*big.Int).Add, token.SUB: (*big.Int).Sub, token.MUL: (*big.Int).Mul,
	token.QUO: (*big.Int).Quo, token.REM: (*big.Int).Rem, token.AND: (*big.Int).And, token.OR: (*big.Int).Or, token.XOR: (*big.Int).Xor, token.AND_NOT: (*big.Int).AndNot}

// whole reports whether e is an expression over integer constants alone. Only
// a constant declaration gives a value to iota. Elsewhere it is negative.
func (u *unit) whole(e ast.Expr, iota int) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return u.whole(x.X, iota)
	case *ast.BasicLit:
		return x.Kind == token.INT || x.Kind == token.CHAR
	case *ast.Ident:
		if x.Name == "iota" {
			return iota >= 0
		}
		u.settle(x)
		if lit := u.untyped[u.sym(x)]; lit != nil {
			return lit.Kind == token.INT
		}
		c, ok := u.consts[u.sym(x)]
		return ok && isInteger(c.Type)
	case *ast.UnaryExpr:
		return x.Op == token.XOR && u.whole(x.X, iota)
	case *ast.BinaryExpr:
		return (exactOps[x.Op] != nil || x.Op == token.SHL || x.Op == token.SHR) && u.whole(x.X, iota) && u.whole(x.Y, iota)
	case *ast.CallExpr:
		return u.calls(x) == "SizeOf" || u.measures(x) || len(x.Args) == 1 && u.integerNamed(x.Fun) != "" && u.whole(x.Args[0], iota)
	}
	return false
}

// compute evaluates what whole accepts, exactly. The type is empty as long as
// no operand has one. A value with a type has to fit it at every step.
func (u *unit) compute(e ast.Expr, iota int) (*big.Int, ir.Type) {
	if s, ok := u.steps[e]; ok {
		return new(big.Int).Set(s.n), s.t // the caller may calculate in it
	}
	n, t := u.computed(e, iota)
	if u.steps != nil {
		u.steps[e] = figured{new(big.Int).Set(n), t}
	}
	return n, t
}

// figured is what compute gives for an expression.
type figured struct {
	n *big.Int
	t ir.Type
}

func (u *unit) computed(e ast.Expr, iota int) (*big.Int, ir.Type) {
	const most = 1024 // bits of any number on the way
	n, t := new(big.Int), ir.Type("")
	switch x := e.(type) {
	case *ast.ParenExpr:
		return u.compute(x.X, iota)
	case *ast.BasicLit:
		n.SetString(ordinal(x).Value, 0)
	case *ast.Ident:
		if x.Name == "iota" {
			return n.SetInt64(int64(iota)), ""
		}
		if lit := u.untyped[u.sym(x)]; lit != nil {
			n.SetString(lit.Value, 0)
			break
		}
		c := u.consts[u.sym(x)]
		if n.SetUint64(c.Word); c.Data != "" {
			n.SetBytes([]byte(c.Data))
		}
		return n, c.Type
	case *ast.UnaryExpr:
		if n, t = u.compute(x.X, iota); t == "" {
			return n.Not(n), ""
		}
		bits, _ := integer(t)
		ones := new(big.Int).Lsh(big.NewInt(1), uint(bits))
		return n.Xor(n, ones.Sub(ones, big.NewInt(1))), t
	case *ast.CallExpr:
		if u.calls(x) == "SizeOf" {
			c := u.sizeOf(x)
			return n.SetUint64(c.Word), c.Type
		}
		if u.measures(x) {
			c := u.measured(x, iota)
			return n.SetUint64(c.Word), c.Type
		}
		if n, _ = u.compute(x.Args[0], iota); n.Sign() < 0 {
			u.negative(x.Args[0], u.integerNamed(x.Fun))
			u.fail(x.Args[0].Pos(), "E_TYPE", "the constant is negative, and no type holds negative numbers")
		}
		t = u.integerNamed(x.Fun)
		u.holds(x.Args[0], n, t)
		return n, t
	case *ast.BinaryExpr:
		if x.Op != token.SHL && x.Op != token.SHR {
			var a, b *big.Int
			if a, b, t = u.operands(x, iota); b.Sign() == 0 && (x.Op == token.QUO || x.Op == token.REM) {
				u.fail(x.Y.Pos(), "E_TYPE", "division by zero")
			}
			exactOps[x.Op](n, a, b)
			break
		}
		a, left := u.compute(x.X, iota)
		b, right := u.compute(x.Y, iota)
		if t = left; b.Sign() < 0 {
			u.negative(x.Y, right)
		}
		if !b.IsUint64() || b.Uint64() > most {
			u.fail(x.Y.Pos(), "E_TYPE", "the shift of a constant is a number from 0 to %d", most)
		}
		if x.Op == token.SHL {
			n.Lsh(a, uint(b.Uint64()))
		} else {
			n.Rsh(a, uint(b.Uint64()))
		}
	}
	if t != "" {
		u.holds(e, n, t)
	} else if n.BitLen() > most {
		u.fail(e.Pos(), "E_TYPE", "the constant is larger than %d bits", most)
	}
	return n, t
}

// holds requires that a constant fits an integer type. The value can come from
// a template, so the message does not show it.
func (u *unit) holds(e ast.Expr, n *big.Int, t ir.Type) {
	bits, _ := integer(t)
	if n.Sign() < 0 {
		u.negative(e, t)
	}
	if n.Sign() < 0 || uint64(n.BitLen()) > bits {
		u.fail(e.Pos(), "E_TYPE", "the constant does not fit %s", t)
	}
}

// negative names the way out if a value of type t is below zero because of a
// complement of a number without a type.
func (u *unit) negative(e ast.Expr, t ir.Type) {
	ast.Inspect(e, func(n ast.Node) bool {
		x, ok := n.(*ast.UnaryExpr)
		if !ok || x.Op != token.XOR || !u.whole(x, 0) {
			return true
		}
		if v, of := u.compute(x, 0); of == "" && v.Sign() < 0 {
			of, number := cmp.Or(t, ir.Uint), u.quote(ast.Unparen(x.X))
			u.fail(x.Pos(), "E_TYPE", "^%s is negative, as in Go: write ^%s(%s)", u.quote(x.X), of, number)
		}
		return true
	})
}

// figure is an integer constant of a type that holds it.
func figure(n *big.Int, t ir.Type) ir.Const {
	bits, _ := integer(t)
	if bits <= 64 {
		return ir.Const{Type: t, Word: n.Uint64()}
	}
	return ir.Const{Type: t, Data: string(n.FillBytes(make([]byte, bits/8)))}
}

// caseOf evaluates the constant of a case for a subject of type t.
func (b *body) caseOf(e ast.Expr, t ir.Type) (ir.Const, bool) {
	if t != "" {
		defer b.constantly()()
	}
	if c, ok := b.number(e, t); ok {
		return c, true
	}
	if b.numeral(e) == nil && b.whole(e, -1) {
		n, got := b.compute(e, -1)
		if got == "" && isInteger(t) {
			b.holds(e, n, t)
			got = t
		} else if meant(got) == meant(t) {
			got = t
		}
		if got != "" {
			return figure(n, got), true
		}
	}
	c, ok := b.constantOf(e)
	if !ok && b.sums(e, true) {
		c, _ = b.evaluate(e, "", -1)
		ok = true
	}
	if ok && (flags(t) && b.unfixed(e) || text(t) && b.spelled(e) || meant(c.Type) == meant(t)) {
		c.Type = t
	}
	return c, ok
}

// varSyntax checks a declaration inside a function.
func (u *unit) varSyntax(s *ast.DeclStmt) {
	d, ok := s.Decl.(*ast.GenDecl)
	if ok && d.Tok == token.CONST {
		u.constantSyntax(d)
		return
	}
	if !ok || d.Tok != token.VAR {
		u.fail(s.Pos(), "E_SYNTAX", "a function declares only variables and constants, declare types outside of it")
	}
	for _, spec := range d.Specs {
		u.guard(func() {
			v := spec.(*ast.ValueSpec)
			if v.Type != nil {
				u.typeSyntax(v.Type)
			}
			for _, x := range v.Values {
				u.exprSyntax(x)
			}
		})
	}
}

// variables lowers var x T, var x T = v and var x = v, alone or in a group.
func (b *body) variables(s *ast.DeclStmt) {
	for _, spec := range s.Decl.(*ast.GenDecl).Specs {
		v := spec.(*ast.ValueSpec)
		done := b.here(v)
		if !b.guard(func() { b.variable(v) }) {
			b.forget(v.Names)
		}
		done()
	}
}

// forget keeps later uses of names from a failed declaration quiet.
func (b *body) forget(names []*ast.Ident) {
	if b.cur == nil {
		b.start(&ir.Block{})
	}
	for _, id := range names {
		b.unknown(id)
	}
}

func (b *body) variable(s *ast.ValueSpec) {
	for i, id := range s.Names {
		if id.Name == "_" {
			continue
		}
		v, known := b.find(id.Name)
		level := len(b.scopes) - 1
		switch {
		case slices.ContainsFunc(s.Names[:i], func(x *ast.Ident) bool { return x.Name == id.Name }),
			known && (v.level == level || level == 1 && v.level == 0):
			b.fail(id.Pos(), "E_NAME", "%s is already declared", id.Name)
		case known:
			b.fail(id.Pos(), "E_NAME", "%s shadows an enclosing variable: take another name, or assign to that one with =", id.Name)
		case reserved(id.Name) || b.taken[b.sym(id)]:
			b.fail(id.Pos(), "E_NAME", "%s conflicts with another name%s", id.Name, b.clash(id))
		}
	}
	types := make([]ir.Type, len(s.Names))
	if s.Type != nil {
		t := ir.Cell // only the type of a variable
		if id, ok := s.Type.(*ast.Ident); !ok || id.Name != string(ir.Cell) {
			t = b.typeOf(s.Type)
		} else if len(s.Values) == 0 {
			b.fail(id.Pos(), "E_TYPE", "a cell has no zero value: give %s the one that it keeps, as in var c cell = x", s.Names[0].Name)
		}
		for i := range types {
			types[i] = t
		}
	}
	var vs []*ir.Value
	if len(s.Values) == 0 {
		for _, t := range types {
			vs = append(vs, b.none(t))
		}
	} else {
		if len(s.Values) == 1 {
			b.straight(s.Values[0])
		}
		vs = b.results(len(s.Names), s.Values, types)
	}
	if len(vs) != len(s.Names) {
		b.fail(s.Pos(), "E_TYPE", "%d names for %d values%s", len(s.Names), len(vs), surplus(len(s.Names), len(vs), s.Values))
	}
	locals := make([]*ir.Local, len(vs))
	for i, id := range s.Names {
		if types[i] != "" && vs[i].Type != types[i] {
			at := id.Pos()
			if len(s.Values) == len(vs) {
				at = s.Values[i].Pos()
			}
			b.fail(at, "E_TYPE", "%s is %s, not %s%s", id.Name, types[i], vs[i].Type, b.remedy(types[i], vs[i].Type))
		}
		if id.Name != "_" {
			locals[i] = &ir.Local{Name: id.Name, Type: vs[i].Type, Slot: b.slots}
			b.bind(id.Name, locals[i])
		}
	}
	for i := len(locals) - 1; i >= 0; i-- { // stack order, as for :=
		if locals[i] != nil {
			b.set(locals[i], vs[i])
		}
	}
}

// none makes the zero value of a type by the instructions of the literal that
// a source would write for it: 0, false, "", Zero(), Big(0), or a composite
// literal of zero values. One of a fixed size is zero bytes at once.
func (b *body) none(t ir.Type) *ir.Value {
	if bits, ok := width(t); ok {
		c := ir.Const{Type: t}
		if bits > 64 {
			c.Data = string(make([]byte, bits/8))
		}
		return b.lit(c)
	}
	switch base(t) {
	case ir.Bool, ir.Bytes, ir.String, ir.Address:
		return b.zero(t)
	case ir.Big, ir.Legacy:
		return b.minimal(b.one("itob", ir.Bytes, b.num(0)), t)
	}
	l := b.layout(t)
	if l.list && l.n == 0 {
		return b.one(ir.OpView, t, b.raw("\x00\x00"))
	}
	if l.compound() && !l.dynamic {
		return b.one(ir.OpView, t, b.zeros(l.size))
	}
	var vs []*ir.Value
	for _, of := range l.types {
		vs = append(vs, b.none(of))
	}
	for range l.n {
		vs = append(vs, b.none(l.of))
	}
	return b.one(ir.OpView, t, b.tuple("", vs))
}

// zeros makes n zero bytes with the least code. The zero address, the encoding
// of the number 0 and one byte need no more than bzero with its operand, and
// their constants are common.
func (b *body) zeros(n uint64) *ir.Value {
	switch n {
	case 0, 1:
		return b.raw(string(make([]byte, n)))
	case 8:
		return b.encode(b.num(0))
	case 32:
		return b.one(ir.OpView, ir.Bytes, b.zero(ir.Address))
	}
	return b.one("bzero", ir.Bytes, b.num(n))
}

// filled lowers a literal that leaves out fields of a record or the last
// elements of a fixed array. They get zero values in their places.
func (b *body) filled(e *ast.CompositeLit, t ir.Type, l *layout) *ir.Value {
	if len(e.Elts) == 0 {
		return b.none(t)
	}
	var vs []*ir.Value
	for _, x := range e.Elts {
		if _, keyed := x.(*ast.KeyValueExpr); keyed == l.list {
			b.fail(x.Pos(), "E_TYPE", listOnly)
		}
	}
	if l.list {
		for _, x := range e.Elts {
			vs = append(vs, b.want(x, l.of))
		}
		rest := l.n - uint64(len(e.Elts))
		if of := b.layout(l.of); !of.dynamic && !of.flag { // the elements stand one behind the other
			return b.one(ir.OpView, t, b.one("concat", ir.Bytes, b.tuple("", vs), b.zeros(rest*of.size)))
		}
		for range rest {
			vs = append(vs, b.none(l.of))
		}
		return b.one(ir.OpView, t, b.tuple("", vs))
	}
	last := -1
	for _, x := range e.Elts {
		key, _ := x.(*ast.KeyValueExpr).Key.(*ast.Ident)
		at := -1
		if key != nil {
			at = slices.Index(l.names, key.Name)
		}
		if at < 0 {
			b.fail(x.Pos(), "E_TYPE", "%s has no such field%s", t, hint(among(fieldName(x), l.names)))
		} else if at <= last {
			b.fail(x.Pos(), "E_TYPE", "field %s comes before %s, keep the order of the declaration", key.Name, l.names[last])
		}
		last = at
	}
	given := e.Elts
	for i, of := range l.types {
		if len(given) > 0 {
			if kv := given[0].(*ast.KeyValueExpr); kv.Key.(*ast.Ident).Name == l.names[i] {
				vs, given = append(vs, b.want(kv.Value, of)), given[1:]
				continue
			}
		}
		vs = append(vs, b.none(of))
	}
	return b.one(ir.OpView, t, b.tuple("", vs))
}

// named declares the results of f that have names, with their zero values. They
// have the scope of the parameters.
func (b *body) named(f *function) {
	for i, id := range f.results {
		done := b.here(id)
		l := &ir.Local{Name: id.Name, Type: f.fn.Results[i], Slot: b.slots}
		b.bind(id.Name, l)
		b.set(l, b.none(l.Type))
		done()
	}
}

// bare lowers a return without values in a function with named results.
func (b *body) bare(f *function) {
	if f.bad {
		panic(bail{})
	}
	var vs []*ir.Value
	for _, id := range f.results {
		v, _ := b.find(id.Name)
		vs = append(vs, b.get(v.local))
	}
	if b.signs && b.entry != nil {
		b.leave(ir.Finish, vs)
		return
	}
	b.answer(f, vs)
}

// message reads the text for the source map of an assertion or a panic, which
// can be a declared error. The second result is what the failure logs.
func (b *body) message(e ast.Expr) (text, log string) {
	if f := b.failureOf(e); f != nil {
		if f.Log != "" && b.signs {
			b.fail(e.Pos(), "E_TARGET", "%s logs its code, and a signature program has no log. Declare it with errors.New", f.Name)
		}
		return f.Message, f.Log
	}
	if call, ok := e.(*ast.CallExpr); ok && b.namesError(call) {
		b.noError(call.Fun.(*ast.SelectorExpr).X)
	}
	return b.text(e), ""
}

// sums reports whether e is a text in parentheses or a sum, of which every part
// is a quoted text or a constant, or if casts is set the conversion of one.
func (b *body) sums(e ast.Expr, casts bool) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		return x.Kind == token.STRING
	case *ast.Ident:
		if _, local := b.find(x.Name); local {
			return false
		}
		b.unit.settle(x)
		return text(b.consts[b.sym(x)].Type)
	case *ast.BinaryExpr:
		return x.Op == token.ADD && b.sums(x.X, casts) && b.sums(x.Y, casts)
	case *ast.CallExpr:
		f, named := ast.Unparen(x.Fun).(*ast.Ident)
		return casts && named && len(x.Args) == 1 && text(b.scalarNamed(f)) && b.sums(x.Args[0], casts)
	}
	return false
}

func (b *body) text(e ast.Expr) string {
	c, ok := ir.Const{}, false
	if lit, literal := e.(*ast.BasicLit); literal && lit.Kind == token.STRING {
		c, ok = b.literal(lit)
	} else if id, named := e.(*ast.Ident); named {
		if _, local := b.find(id.Name); !local {
			if c, ok = b.consts[b.sym(id)]; !ok {
				b.missing(id)
			}
		}
	}
	if !ok && b.sums(e, false) {
		c, _ = b.evaluate(e, "", -1)
		ok = true
	}
	if !ok || !text(c.Type) || !utf8.ValidString(c.Data) {
		b.fail(e.Pos(), "E_TYPE", "the message must be a UTF-8 string literal or constant")
	}
	return c.Data
}

// extreme lowers min and max. It evaluates every argument in order, then takes
// one of the last two, one of the result and the argument before it, and so on.
// Of equal ones that is the first.
func (b *body) extreme(e *ast.CallExpr, name string) *ir.Value {
	if len(e.Args) < 2 {
		b.fail(e.Pos(), "E_TYPE", "%s takes two or more arguments, got %d", name, len(e.Args))
	}
	var vs []*ir.Value
	var first []*later // constants before the argument that gives them a type
	t := ir.Type("")
	settle := func(to ir.Type) {
		t = to
		for i, l := range first {
			if vs[i] = b.settle(l, t, first[i:]); vs[i] == nil {
				b.fail(e.Args[i].Pos(), "E_TYPE", "want %s, got uint64", t)
			}
		}
	}
	for _, a := range e.Args {
		if t == "" && (b.numeral(a) != nil || b.unsettled(a) || b.outermost(a) != nil) {
			first = append(first, b.later(a))
			vs = append(vs, nil)
			continue
		}
		if t != "" {
			vs = append(vs, b.want(a, t))
			continue
		}
		v := b.expr(a)
		if _, ok := width(v.Type); !ok && base(v.Type) != ir.Big {
			b.fail(a.Pos(), "E_TYPE", "%s is not defined on %s", name, v.Type)
		}
		settle(v.Type)
		vs = append(vs, v)
	}
	if t == "" {
		for _, a := range e.Args {
			b.literal(a) // refuses a decimal one
		}
		settle(ir.Uint)
	}
	worse := map[string]string{"min": ">", "max": "<"}[name]
	if bits, _ := width(t); bits > 64 || base(t) == ir.Big {
		worse = "b" + worse
	}
	best := vs[len(vs)-1]
	for i := len(vs) - 2; i >= 0; i-- {
		best = b.one("select", t, vs[i], best, b.one(worse, ir.Bool, vs[i], best))
	}
	return best
}

// panics reports whether a statement is a call of the built-in panic.
func (b *body) panics(e *ast.CallExpr) bool {
	name, _ := bareName(e.Fun)
	return name == "panic" && b.owned(e.Fun) == ""
}
