package front

import (
	"go/ast"
	"math"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// remote is a declared interface of another application. Its methods share the
// signature rules of routed methods.
type remote map[string]*entry

func (u *unit) remoteSyntax(s *ast.TypeSpec, t *ast.InterfaceType) {
	if s.TypeParams != nil || s.Assign.IsValid() || len(t.Methods.List) == 0 {
		u.fail(s.Pos(), "E_SYNTAX", "a remote interface lists methods")
	}
	for _, m := range t.Methods.List {
		f, ok := m.Type.(*ast.FuncType)
		if !ok || len(m.Names) != 1 {
			u.fail(m.Pos(), "E_SYNTAX", "a remote interface lists methods")
		}
		if r := f.Results; r != nil && len(r.List) > 0 && len(r.List[0].Names) > 0 {
			u.fail(r.List[0].Pos(), "E_SYNTAX", "results of a remote method have no names")
		}
		u.inputSyntax(f)
	}
}

// remote resolves the types of every method, used or not.
func (u *unit) remote(name string, t *ast.InterfaceType) {
	r := remote{}
	u.remotes[name] = r
	for _, m := range t.Methods.List {
		u.guard(func() {
			id, f := m.Names[0], m.Type.(*ast.FuncType)
			mark := u.remoteName(m)
			if r[id.Name] != nil {
				u.fail(id.Pos(), "E_NAME", "method %s is repeated", id.Name)
			}
			d := &ast.FuncDecl{Name: id, Type: f}
			e := &entry{function: &function{decl: d, fn: &ir.Func{Name: id.Name}, bad: true}}
			r[id.Name] = e
			for _, p := range f.Params.List {
				t, wire := ir.Type(""), ""
				if kind, ok := p.Type.(*ast.Ident); ok {
					t, wire = u.special(kind)
				}
				if t == "" {
					t = u.wireType(p.Type)
					wire = u.layout(t).wire
				}
				for range max(1, len(p.Names)) {
					e.fn.Params, e.wire = append(e.fn.Params, &ir.Local{Type: t}), append(e.wire, wire)
				}
			}
			if f.Results != nil {
				for _, p := range f.Results.List {
					e.fn.Results = append(e.fn.Results, u.wireType(p.Type))
				}
			}
			u.method(e, mark, map[string]string{})
			for _, other := range r {
				if other != e && other.route.Signature == e.route.Signature {
					u.fail(id.Pos(), "E_NAME", "method %s is repeated", e.route.Signature)
				}
			}
			e.bad = false
		})
	}
}

// remoteFields are the fields that the literal of a remote interface may set
// besides those of every literal. Arrays take a literal of their own.
var remoteFields = func() innerLiteral {
	l := innerLiteral{kind: "appl", fields: map[string]string{}}
	for _, name := range []string{"ApplicationID", "OnCompletion", "Program", "ApprovalProgram", "ClearStateProgram", "ApprovalProgramPages",
		"ClearStateProgramPages", "GlobalNumUint", "GlobalNumByteSlice", "LocalNumUint", "LocalNumByteSlice", "ExtraProgramPages",
		"RejectVersion", "Accounts", "Assets", "Applications"} {
		l.fields[name] = name
	}
	return l
}()

// remoteCall builds one inner group: the transaction arguments, then the call.
// The operands are evaluated in the same order.
func (b *body) remoteCall(e *ast.CallExpr, lit *ast.CompositeLit, r remote, method *ast.Ident) []*ir.Value {
	name := lit.Type.(*ast.Ident).Name
	m := r[method.Name]
	if m == nil {
		b.fail(method.Pos(), "E_NAME", "%s has no method %s", name, method.Name)
	}
	if m.bad {
		panic(bail{})
	}
	b.arity(e, name+"."+method.Name, len(m.fn.Params))
	at := 0 // place of the call in its group
	for i, p := range m.fn.Params {
		if p.Type == ir.Group {
			b.transactionLiteral(e.Args[i], m.wire[i], at == 0)
			at++
		}
	}
	set := b.describe(lit, name, remoteFields, at == 0)
	b.targeted(lit, name, set)
	b.creates(lit, m.route.Signature, method.Pos())
	argument := func(v *ir.Value) { b.op("itxn_field", nil, []string{"ApplicationArgs"}, v) }
	argument(b.raw(m.route.Selector))
	var tail []*ir.Value
	slot := 0
	for i, p := range m.fn.Params {
		if p.Type == ir.Group {
			continue
		}
		done := b.here(e.Args[i])
		var v *ir.Value
		if array := references[p.Type]; array != "" {
			b.assignInner(array, e.Args[i])
			n := set[array]
			set[array]++
			if p.Type != ir.Asset {
				n++ // entry zero is the sender or the called application
			}
			if n > math.MaxUint8 {
				b.fail(e.Args[i].Pos(), "E_INNER", "an %s argument is a place below 256 in %s, not %d", p.Type, array, n)
			}
			v = b.lit(ir.Const{Type: "uint8", Word: uint64(n)})
		} else {
			v = b.want(e.Args[i], p.Type)
		}
		if slot++; slot > 14 && m.tail != nil {
			tail = append(tail, v)
		} else {
			argument(b.encode(v))
		}
		done()
	}
	if tail != nil {
		argument(b.tuple("", tail))
	}
	b.op("itxn_submit", nil, nil)
	if len(m.fn.Results) == 0 {
		return nil
	}
	return b.answered(method, itoa(at), m)
}

// answered decodes the last log of a member strictly. Its checks belong to the
// name of the method, so they differ from a failure of the call itself.
func (b *body) answered(method *ast.Ident, at string, m *entry) []*ir.Value {
	defer b.here(method)()
	log := b.op("gitxn", []ir.Type{ir.Bytes}, []string{at, "LastLog"})[0]
	raw := b.replied(log, m.route.Signature[:strings.IndexByte(m.route.Signature, '(')]+" returned no result")
	if len(m.fn.Results) == 1 {
		return []*ir.Value{b.accept(m.fn.Results[0], raw)}
	}
	l, _ := b.tupleLayout(m.fn.Results)
	b.layouts[ir.Type(l.wire)] = l
	b.check(ir.Type(l.wire), raw)
	var vs []*ir.Value
	for i := range l.types {
		vs = append(vs, b.read(step{in: l, field: i}, raw))
	}
	return vs
}

// transactionLiteral adds the member that a transaction argument stands for.
func (b *body) transactionLiteral(e ast.Expr, want string, first bool) {
	lit, _ := e.(*ast.CompositeLit)
	if lit != nil {
		if spec, ok := innerLiterals[itxnMember(lit.Type)]; ok && (want == "txn" || want == spec.kind) {
			b.memberLiteral(lit, first)
			return
		}
	}
	if name := map[string]string{"txn": literalNames, "pay": "itxn.Payment", "axfer": "itxn.AssetTransfer",
		"appl": "itxn.ApplicationCall", "keyreg": "itxn.KeyRegistration", "acfg": "itxn.AssetConfig"}[want]; name != "" {
		b.fail(e.Pos(), "E_TYPE", "want an %s literal", name)
	}
	b.fail(e.Pos(), "E_ABI", "no literal can be the %s argument; build this group with InnerBegin", want)
}

// each lowers the elements of an array field, one entry for each.
func (b *body) each(field string, e ast.Expr) int {
	of := fieldType(avm.Ops["itxn_field"].Types[field])
	lit, _ := e.(*ast.CompositeLit)
	if lit != nil {
		if a, ok := lit.Type.(*ast.ArrayType); ok && a.Len == nil {
			if id, ok := a.Elt.(*ast.Ident); ok && b.typeOf(id) == of {
				for _, x := range lit.Elts {
					done := b.here(x)
					b.assignInner(field, x)
					done()
				}
				return len(lit.Elts)
			}
		}
	}
	b.fail(e.Pos(), "E_TYPE", "%s needs a []%s literal", field, of)
	return 0
}
