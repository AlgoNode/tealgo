package front

import (
	"go/ast"
	"go/build/constraint"
	"go/token"
	"regexp"
	"strings"
)

// syntax rejects every AST form outside the grammar.
func (u *unit) syntax(file *ast.File) {
	for _, g := range file.Comments {
		for _, c := range g.List {
			if strings.HasPrefix(c.Text, "//go:build") || constraint.IsPlusBuild(c.Text) {
				u.report(c.Pos(), "E_SYNTAX", "build constraints are not allowed")
			}
		}
	}
	for _, d := range file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			u.guard(func() { u.funcSyntax(d) })
		case *ast.GenDecl:
			if d.Tok == token.IMPORT {
				u.guard(func() {})
			}
			if d.Tok == token.CONST {
				u.guard(func() {
					u.constantSyntax(d)
				})
				continue
			}
			if d.Lparen.IsValid() && d.Tok == token.VAR && len(d.Specs) > 0 {
				u.guard(func() {
					for _, s := range d.Specs {
						u.guard(func() { u.specSyntax(s, d.Tok) })
					}
				})
				continue
			}
			if len(d.Specs) == 0 {
				u.report(d.Pos(), "E_SYNTAX", "a group needs a %s", map[token.Token]string{token.TYPE: "type", token.VAR: "variable", token.IMPORT: "package"}[d.Tok])
				continue
			}
			if d.Tok == token.IMPORT {
				continue
			}
			u.guard(func() { u.specSyntax(d.Specs[0], d.Tok) })
		default:
			u.report(d.Pos(), "E_SYNTAX", "unsupported declaration")
		}
	}
}

func (u *unit) specSyntax(s ast.Spec, tok token.Token) {
	switch s := s.(type) {
	case *ast.TypeSpec:
		if t, ok := s.Type.(*ast.InterfaceType); ok {
			if union := unionOf(t); union != nil && s.TypeParams == nil && !s.Assign.IsValid() {
				u.limitSyntax(union)
				return
			}
			u.remoteSyntax(s, t)
			return
		}
		if s.Assign.IsValid() {
			u.aliasSyntax(s)
			return
		}
		if _, ok := s.Type.(*ast.Ident); ok && s.TypeParams == nil && !s.Assign.IsValid() {
			return
		}
		if _, ok := s.Type.(*ast.ArrayType); ok && s.TypeParams == nil {
			u.typeSyntax(s.Type)
			return
		}
		st, ok := s.Type.(*ast.StructType)
		if !ok || s.TypeParams != nil || s.Assign.IsValid() {
			u.fail(s.Pos(), "E_SYNTAX", "only records, arrays, interfaces and types that have a name, without type parameters, can be declared as types")
		}
		for _, f := range st.Fields.List {
			if len(f.Names) == 0 || f.Tag != nil {
				u.fail(f.Pos(), "E_SYNTAX", "records need named fields without tags")
			}
			u.typeSyntax(f.Type)
		}
	case *ast.ValueSpec:
		if tok == token.VAR && len(s.Values) == 0 || tok == token.VAR && s.Type != nil {
			u.fail(s.Pos(), "E_SYNTAX", noVariables)
		}
		if len(s.Names) != 1 || len(s.Values) != 1 {
			u.fail(s.Pos(), "E_SYNTAX", "declare one name with one value")
		}
		if s.Type != nil {
			u.fail(s.Pos(), "E_SYNTAX", noVariables)
		}
		call, ok := s.Values[0].(*ast.CallExpr)
		if !ok {
			u.fail(s.Values[0].Pos(), "E_SYNTAX", noVariables)
		}
		u.exprSyntax(call)
	}
}

func (u *unit) funcSyntax(f *ast.FuncDecl) {
	if f.Recv != nil {
		u.receiverSyntax(f)
	}
	if f.Type.TypeParams != nil {
		u.genericSyntax(f)
	}
	if f.Body == nil {
		u.fail(f.Pos(), "E_SYNTAX", "expected a plain function with a body")
	}
	for _, p := range f.Type.Params.List {
		if len(p.Names) == 0 {
			u.fail(p.Pos(), "E_SYNTAX", "parameters need names")
		}
	}
	u.inputSyntax(f.Type)
	u.blockSyntax(f.Body.List)
	u.localConstants(f)
}

func (u *unit) inputSyntax(f *ast.FuncType) {
	for _, p := range f.Params.List {
		u.typeSyntax(p.Type)
	}
	if f.Results != nil {
		for _, r := range f.Results.List {
			u.typeSyntax(r.Type)
		}
	}
}

func (u *unit) blockSyntax(list []ast.Stmt) {
	for _, s := range list {
		u.guard(func() { u.stmtSyntax(s) })
	}
}

func (u *unit) stmtSyntax(s ast.Stmt) {
	switch s := s.(type) {
	case *ast.ExprStmt:
		if _, ok := s.X.(*ast.CallExpr); !ok {
			u.fail(s.Pos(), "E_SYNTAX", "expression is not a statement%s", oddExpr(s.X))
		}
		u.exprSyntax(s.X)
	case *ast.AssignStmt:
		if operator(s.Tok) != 0 {
			if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
				u.fail(s.TokPos, "E_SYNTAX", "%s takes one variable and one value", s.Tok)
			}
		}
		for _, e := range append(append([]ast.Expr(nil), s.Lhs...), s.Rhs...) {
			u.exprSyntax(e)
		}
	case *ast.IncDecStmt:
		u.exprSyntax(s.X)
	case *ast.ReturnStmt:
		for _, e := range s.Results {
			u.exprSyntax(e)
		}
	case *ast.IfStmt:
		if s.Init != nil {
			u.first(s.Init)
		}
		u.exprSyntax(s.Cond)
		u.blockSyntax(s.Body.List)
		switch other := s.Else.(type) {
		case *ast.BlockStmt:
			u.blockSyntax(other.List)
		case *ast.IfStmt:
			u.stmtSyntax(other)
		}
	case *ast.SwitchStmt:
		u.switchSyntax(s)
	case *ast.LabeledStmt:
		u.labelSyntax(s)
	case *ast.ForStmt:
		if _, bound := counted(s); bound != nil {
			u.exprSyntax(bound)
		} else if s.Init != nil || s.Post != nil {
			u.climbSyntax(s)
		} else if s.Cond != nil {
			u.exprSyntax(s.Cond)
		}
		u.blockSyntax(s.Body.List)
	case *ast.RangeStmt:
		if s.Tok == token.DEFINE && isBlank(s.Key) && (s.Value == nil || isBlank(s.Value)) {
			u.fail(s.Key.Pos(), "E_SYNTAX", ":= declares nothing here: write for range x")
		} else if s.Key != nil && !(isBlank(s.Key) && (s.Value == nil || isBlank(s.Value))) && s.Tok != token.DEFINE {
			u.fail(s.Pos(), "E_SYNTAX", "range must introduce its bindings")
		}
		u.exprSyntax(s.X)
		u.blockSyntax(s.Body.List)
	case *ast.BlockStmt:
		u.blockSyntax(s.List)
	case *ast.BranchStmt:
		u.branchSyntax(s)
	case *ast.EmptyStmt:
		if !s.Implicit {
			u.fail(s.Pos(), "E_SYNTAX", "empty statement")
		}
	case *ast.DeclStmt:
		u.varSyntax(s)
	default:
		u.fail(s.Pos(), "E_SYNTAX", "unsupported statement%s", oddStatement(s))
	}
}

// byteSlice reports the type []byte. As the function of a call it is another way
// to write bytes.
func byteSlice(e ast.Expr) bool {
	list, ok := ast.Unparen(e).(*ast.ArrayType)
	if !ok || list.Len != nil {
		return false
	}
	of, ok := list.Elt.(*ast.Ident)
	return ok && of.Name == "byte"
}

// counted matches a for clause that counts from 0 by 1 and returns its name and bound.
func counted(s *ast.ForStmt) (*ast.Ident, ast.Expr) {
	from, _ := s.Init.(*ast.AssignStmt)
	below, _ := s.Cond.(*ast.BinaryExpr)
	step, _ := s.Post.(*ast.IncDecStmt)
	if from == nil || below == nil || step == nil || from.Tok != token.DEFINE || len(from.Lhs) != 1 || len(from.Rhs) != 1 ||
		below.Op != token.LSS || step.Tok != token.INC {
		return nil, nil
	}
	i, _ := from.Lhs[0].(*ast.Ident)
	zero, _ := from.Rhs[0].(*ast.BasicLit)
	left, _ := below.X.(*ast.Ident)
	next, _ := step.X.(*ast.Ident)
	if i == nil || zero == nil || left == nil || next == nil || zero.Value != "0" || left.Name != i.Name || next.Name != i.Name {
		return nil, nil
	}
	return i, below.Y
}

func (u *unit) typeSyntax(e ast.Expr) {
	switch e := e.(type) {
	case *ast.Ident:
	case *ast.ArrayType:
		if e.Len != nil {
			if counts(e) {
				u.fail(e.Len.Pos(), "E_SYNTAX", "only a literal such as [...]T{...} counts its elements, write the length here")
			}
			u.exprSyntax(e.Len)
		}
		u.typeSyntax(e.Elt)
	case *ast.IndexExpr:
		if id, ok := e.X.(*ast.Ident); !ok || id.Name != "Raw" {
			u.fail(e.Pos(), "E_SYNTAX", "unsupported type%s", oddExpr(e))
		}
		u.typeSyntax(e.Index)
	case *ast.StarExpr:
		u.fail(e.Pos(), "E_SYNTAX", "only the receiver of a method can be a pointer")
		u.fail(e.Pos(), "E_SYNTAX", "unsupported type%s", oddExpr(e))
	default:
		u.fail(e.Pos(), "E_SYNTAX", "unsupported type%s", oddExpr(e))
	}
}

var binaryOps = map[token.Token]bool{token.ADD: true, token.SUB: true, token.MUL: true, token.QUO: true, token.REM: true,
	token.AND: true, token.OR: true, token.XOR: true, token.SHL: true, token.SHR: true, token.LAND: true, token.LOR: true,
	token.EQL: true, token.NEQ: true, token.LSS: true, token.LEQ: true, token.GTR: true, token.GEQ: true}

var decimalForm = regexp.MustCompile(`^[0-9_]+\.[0-9_]+$`)

func (u *unit) exprSyntax(e ast.Expr) {
	switch e := e.(type) {
	case *ast.Ident:
	case *ast.BasicLit:
		if e.Kind == token.FLOAT {
			if !decimalForm.MatchString(e.Value) {
				u.fail(e.Pos(), "E_SYNTAX", "write a decimal literal as digits, a point and digits")
			}
			return
		}
		if e.Kind == token.CHAR {
			return
		}
		if e.Kind != token.INT && e.Kind != token.STRING {
			u.fail(e.Pos(), "E_SYNTAX", "only integer and string literals are supported")
		}
		if v := e.Value; e.Kind == token.INT && len(v) > 1 && v[0] == '0' && (v[1] == '_' || v[1] >= '0' && v[1] <= '9') {
			u.fail(e.Pos(), "E_SYNTAX", "write octal literals with the prefix 0o")
		}
	case *ast.ParenExpr:
		u.exprSyntax(e.X)
	case *ast.StarExpr:
		if _, ok := ast.Unparen(e.X).(*ast.Ident); !ok {
			u.fail(e.Pos(), "E_SYNTAX", "* stands before the receiver of a method, there are no other pointers")
		}
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			u.fail(e.Pos(), "E_SYNTAX", "there are no pointers besides the receiver of a method, which a call takes without &")
		}
		if e.Op != token.NOT && e.Op != token.XOR {
			u.fail(e.Pos(), "E_SYNTAX", "unary %s is not supported%s", e.Op, hint(unary[e.Op]))
		}
		u.exprSyntax(e.X)
	case *ast.BinaryExpr:
		if e.Op != token.AND_NOT && !binaryOps[e.Op] {
			u.fail(e.OpPos, "E_SYNTAX", "operator %s is not supported", e.Op)
		}
		u.exprSyntax(e.X)
		u.exprSyntax(e.Y)
	case *ast.CallExpr:
		// The body decides whether this is the built-in one.
		if name, _, _ := builtinName(e.Fun); e.Ellipsis.IsValid() && name != "append" {
			u.fail(e.Ellipsis, "E_SYNTAX", "variadic calls are not supported")
		}
		if list, ok := ast.Unparen(e.Fun).(*ast.ArrayType); ok && list.Len == nil {
			if of, ok := list.Elt.(*ast.Ident); ok && of.Name == "uint8" {
				u.fail(e.Fun.Pos(), "E_SYNTAX", "[]uint8 is an array with a length in front of its elements: write bytes(x) or []byte(x) for the bytes of a string")
			}
		}
		if byteSlice(e.Fun) {
			// a conversion to bytes
		} else if list, ok := e.Fun.(*ast.ArrayType); ok {
			u.typeSyntax(list) // a conversion
		} else {
			u.exprSyntax(e.Fun)
		}
		for _, a := range e.Args {
			u.exprSyntax(a)
		}
	case *ast.SelectorExpr:
		u.exprSyntax(e.X)
	case *ast.IndexExpr:
		u.exprSyntax(e.X)
		if _, ok := e.Index.(*ast.ArrayType); ok {
			u.typeSyntax(e.Index)
		} else {
			u.exprSyntax(e.Index)
		}
	case *ast.SliceExpr:
		if e.Slice3 {
			u.fail(e.Pos(), "E_SYNTAX", "a slice has two bounds")
		}
		for _, x := range []ast.Expr{e.X, e.Low, e.High} {
			if x != nil {
				u.exprSyntax(x)
			}
		}
	case *ast.IndexListExpr:
		u.exprSyntax(e.X)
		for _, t := range e.Indices {
			u.typeSyntax(t)
		}
	case *ast.CompositeLit:
		if e.Type == nil {
			u.fail(e.Pos(), "E_SYNTAX", noType)
		}
		_, inner := e.Type.(*ast.SelectorExpr)
		if list, ok := e.Type.(*ast.ArrayType); ok && counts(list) {
			u.typeSyntax(list.Elt)
		} else if !inner {
			u.typeSyntax(e.Type)
		}
		u.elementSyntax(e, inner)
	default:
		u.fail(e.Pos(), "E_SYNTAX", "unsupported expression%s", oddExpr(e))
	}
}
