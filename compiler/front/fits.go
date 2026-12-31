package front

import (
	"cmp"
	"encoding/binary"
	"go/ast"
	"go/token"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// constantType is the rule for a constant of bytes that is a number or an
// address at every use.
const constantType = "constant-type"

// better gives the type that says what the bytes of a call are.
var better = map[string]ir.Type{"Itob": ir.Uint, "AddressBytes": ir.Address, "AsAddress": ir.Address}

// constantTypes finds constants of type bytes, most of them templates, whose
// every use compares them with the bytes of a number or of an address, or makes
// an address of them. Another use, or only a field with the same name, keeps the
// rule silent.
func (u *unit) constantTypes() (list []*Finding) {
	constants := map[string]*constant{}
	for _, d := range u.decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.CONST {
			for _, c := range constantsOf(g) {
				if name := u.sym(c.name); u.consts[name].Type == ir.Bytes {
					constants[name] = c
				}
			}
		}
	}
	if len(constants) == 0 {
		return nil
	}
	fits := map[*ast.Ident]ir.Type{}
	kind := func(e ast.Expr) ir.Type {
		if name := u.calls(ast.Unparen(e)); name != "AsAddress" {
			return better[name]
		}
		return ""
	}
	fit := func(e ast.Expr, t ir.Type) {
		if id, ok := ast.Unparen(e).(*ast.Ident); ok && t != "" {
			fits[id] = t
		}
	}
	types := map[string][]ir.Type{} // of the uses, "" for one that needs bytes
	for _, d := range u.decls {
		ast.Inspect(d, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BinaryExpr:
				if n.Op == token.EQL || n.Op == token.NEQ {
					fit(n.X, kind(n.Y))
					fit(n.Y, kind(n.X))
				}
			case *ast.SwitchStmt:
				if n.Tag == nil {
					break
				}
				for _, c := range n.Body.List {
					for _, e := range c.(*ast.CaseClause).List {
						fit(e, kind(n.Tag))
					}
				}
			case *ast.CallExpr:
				if len(n.Args) == 1 && u.calls(n) == "AsAddress" {
					fit(n.Args[0], ir.Address)
				}
			case *ast.Ident:
				if name := u.sym(n); constants[name] != nil && constants[name].name != n {
					types[name] = append(types[name], fits[n])
				}
			}
			return true
		})
	}
	for name, uses := range types {
		t, c, data := uses[0], constants[name], u.consts[name].Data
		if t == "" || slices.ContainsFunc(uses, func(x ir.Type) bool { return x != t }) || len(data) != map[ir.Type]int{ir.Uint: 8, ir.Address: 32}[t] {
			continue
		}
		line, what, call := "const "+c.name.Name, "a number", "Itob"
		switch given := (ir.Const{Type: t, Data: data}); {
		case isTemplate(c.value):
			line += " = Template[" + string(t) + "](\"" + u.templateName(name) + "\")"
		case t == ir.Uint:
			given.Word = binary.BigEndian.Uint64([]byte(data))
			line += " uint64 = " + canonicalText(given)
		default:
			line += " = Address(\"" + canonicalText(given) + "\")"
		}
		if t == ir.Address {
			what, call = "an address", "AddressBytes or AsAddress"
		}
		at := u.span(c.name.Pos(), c.name.End())
		list = append(list, &Finding{Hint: true, span: at, Diagnostic: Diagnostic{ID: constantType, Reason: "every use of " + c.name.Name + " takes its bytes as " + what + ", so it can have the type " + string(t)},
			Repair: "write " + line + ", and use it without " + call})
	}
	slices.SortFunc(list, func(a, b *Finding) int { return cmp.Compare(a.span.Start, b.span.Start) })
	return list
}

// templateName is the name in the call of a template, by its constant.
func (u *unit) templateName(constant string) string {
	for name, of := range u.templates {
		if of == constant {
			return name
		}
	}
	return ""
}
