package front

import (
	"go/ast"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// A Raw type is written like in the source. Its layout only holds the
// announced wire type.
func isRaw(t ir.Type) bool { return strings.HasPrefix(string(t), "Raw[") }

// parameter resolves an input type and its canonical spelling.
func (u *unit) parameter(d *ast.FuncDecl, e ast.Expr) (ir.Type, string) {
	if marks := u.marks[d]; len(marks) > 0 && marks[0].kind == "method" {
		switch x := e.(type) {
		case *ast.IndexExpr:
			t := u.rawType(x, true)
			return t, u.layout(t).wire
		case *ast.Ident:
			if t, wire := u.special(x); t != "" {
				return t, wire
			}
		}
	}
	if kind := transactionNamed(e); kind != "" && len(u.marks[d]) == 0 {
		return ir.Group, kind
	}
	t := u.typeOf(e)
	if l := u.layout(t); l != nil {
		return t, l.wire
	}
	return t, ""
}

// special resolves the inputs that are transactions or references.
func (u *unit) special(id *ast.Ident) (ir.Type, string) {
	if abiTransactions[id.Name] {
		return ir.Group, id.Name
	}
	if abiReferences[id.Name] {
		return ir.Type(id.Name), id.Name
	}
	return "", ""
}

func (u *unit) rawType(e *ast.IndexExpr, input bool) ir.Type {
	wire, name := "", ""
	if id, ok := e.Index.(*ast.Ident); ok && input && abiReferences[id.Name] {
		wire, name = id.Name, id.Name
	} else if ok && (abiReferences[id.Name] || abiTransactions[id.Name]) {
		u.fail(id.Pos(), "E_ABI", "%s cannot be raw here", id.Name)
	} else {
		t := u.wireType(e.Index)
		wire, name = u.layout(t).wire, string(t)
	}
	t := ir.Type("Raw[" + name + "]")
	u.layouts[t] = &layout{wire: wire}
	return t
}

// rawBytes exposes the slot of a raw input.
func (b *body) rawBytes(e *ast.CallExpr) *ir.Value {
	b.arity(e, "RawBytes", 1)
	if id, ok := ast.Unparen(e.Args[0]).(*ast.Ident); ok {
		if v, _ := b.find(id.Name); v.local != nil && isRaw(v.local.Type) {
			return b.one(ir.OpView, ir.Bytes, b.get(v.local))
		}
	}
	v := b.expr(e.Args[0])
	b.fail(e.Args[0].Pos(), "E_TYPE", "RawBytes needs a raw input, not %s", v.Type)
	return nil
}

// rawReturn logs an unchecked payload as the result of a raw method.
func (b *body) rawReturn(s *ast.ReturnStmt, t ir.Type) {
	var call *ast.CallExpr
	if len(s.Results) == 1 {
		call, _ = s.Results[0].(*ast.CallExpr)
	}
	name, qualified := "", false
	if call != nil {
		name, qualified, _ = builtinName(call.Fun)
	}
	if _, local := b.find(name); local && !qualified {
		b.fail(call.Fun.Pos(), "E_TYPE", "%s is not a function", name)
	}
	var x ast.Expr // the type argument
	if name == "RawResult" && b.owned(call.Fun) == "" {
		if index, ok := call.Fun.(*ast.IndexExpr); ok {
			x = index.Index
		}
	}
	if x == nil {
		b.fail(s.Pos(), "E_TYPE", "a method with result %s returns RawResult directly", t)
	}
	if got := b.wireType(x); "Raw["+string(got)+"]" != string(t) {
		b.fail(x.Pos(), "E_TYPE", "want %s, got Raw[%s]", t, got)
	}
	b.arity(call, name, 1)
	b.op("log", nil, nil, b.one("concat", ir.Bytes, b.raw(returned), b.want(call.Args[0], ir.Bytes)))
	b.leave(ir.Finish, []*ir.Value{b.flag(true)})
}
