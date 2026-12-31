package front

import (
	"go/ast"
	"go/token"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file gives everyday forms of Go statements the meaning of their long
// forms: assignment with an operator, first statements of if and switch, else
// if, every form of switch, and labels.

// operator returns the operator of x op= y, or zero for other assignments.
func operator(tok token.Token) token.Token {
	if tok < token.ADD_ASSIGN || tok > token.AND_NOT_ASSIGN {
		return 0
	}
	return tok + token.ADD - token.ADD_ASSIGN // both groups have the same order
}

// first checks the statement in front of a condition or a subject.
func (u *unit) first(s ast.Stmt) {
	switch s.(type) {
	case *ast.AssignStmt, *ast.IncDecStmt, *ast.ExprStmt:
		u.stmtSyntax(s)
	default:
		u.fail(s.Pos(), "E_SYNTAX", "a first statement declares, assigns or calls: put this one on a line before")
	}
}

func (u *unit) switchSyntax(s *ast.SwitchStmt) {
	if s.Init != nil {
		u.first(s.Init)
	}
	if s.Tag != nil {
		u.exprSyntax(s.Tag)
	}
	var rest *ast.CaseClause
	for _, arm := range s.Body.List {
		c := arm.(*ast.CaseClause)
		if c.List == nil && rest != nil {
			u.fail(c.Pos(), "E_SYNTAX", "a switch has one default")
		} else if c.List == nil {
			rest = c
		}
		for _, e := range c.List {
			u.exprSyntax(e)
		}
		u.blockSyntax(c.Body)
	}
}

func (u *unit) labelSyntax(s *ast.LabeledStmt) {
	switch s.Stmt.(type) {
	case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt:
	default:
		u.fail(s.Pos(), "E_SYNTAX", "a label belongs to a loop or a switch")
	}
	if s.Label.Name == "_" {
		u.fail(s.Pos(), "E_SYNTAX", "a label needs a name")
	}
	u.stmtSyntax(s.Stmt)
}

func (u *unit) branchSyntax(s *ast.BranchStmt) {
	switch s.Tok {
	case token.GOTO:
		u.fail(s.Pos(), "E_SYNTAX", "goto is not supported, use a loop with break or continue")
	case token.FALLTHROUGH:
		u.fail(s.Pos(), "E_SYNTAX", "fallthrough is not supported, list the values in one case or call a function from both")
	}
}

// label finds the statements that break and continue name. Labels have names of
// their own, each once in a function.
func (u *unit) label(f *ast.FuncDecl) {
	marked := map[string]*ast.LabeledStmt{}
	used := map[string]bool{}
	ast.Inspect(f.Body, func(n ast.Node) bool {
		if s, ok := n.(*ast.LabeledStmt); ok {
			if marked[s.Label.Name] != nil {
				u.report(s.Pos(), "E_NAME", "label %s is already declared in this function", s.Label.Name)
			} else {
				marked[s.Label.Name] = s
			}
		}
		return true
	})
	ast.Inspect(f.Body, func(n ast.Node) bool {
		if s, ok := n.(*ast.BranchStmt); ok && s.Label != nil {
			used[s.Label.Name] = true
			if to := marked[s.Label.Name]; to != nil {
				u.targets[s] = to.Stmt
			} else {
				u.report(s.Label.Pos(), "E_NAME", "label %s is not declared", s.Label.Name)
			}
		}
		return true
	})
	for name, s := range marked {
		if !used[name] {
			u.report(s.Pos(), "E_NAME", "label %s is not used", name)
		}
	}
}

// around finds the loop or switch that a break or continue leaves or repeats.
func (b *body) around(s *ast.BranchStmt) loop {
	to := b.targets[s]
	if s.Label != nil && to == nil {
		panic(bail{}) // reported by label
	}
	for i := len(b.loops) - 1; i >= 0; i-- {
		l := b.loops[i]
		if s.Label != nil {
			if l.at != b.span(to.Pos(), to.End()) {
				continue
			}
			if s.Tok == token.CONTINUE && l.next == nil {
				b.fail(s.Label.Pos(), "E_FLOW", "%s is a switch, continue needs a loop", s.Label.Name)
			}
			return l
		}
		if s.Tok == token.CONTINUE && l.next == nil {
			continue
		}
		return l
	}
	switch {
	case s.Label != nil:
		b.fail(s.Label.Pos(), "E_FLOW", "%s is not a statement around this one", s.Label.Name)
	case s.Tok == token.BREAK:
		b.fail(s.Pos(), "E_FLOW", "break outside a loop or switch")
	}
	b.fail(s.Pos(), "E_FLOW", "%s outside a loop", s.Tok)
	return loop{}
}

// after runs the statement in front of a condition or a subject. Its names
// live until the function that it returns is called.
func (b *body) after(s ast.Stmt) func() {
	if s == nil {
		return func() {}
	}
	b.push()
	known := len(b.errs)
	b.do(s)
	if b.cur == nil { // a call such as panic("x")
		if len(b.errs) == known {
			b.report(s.Pos(), "E_FLOW", "the path ends here, so nothing behind this statement can run")
		}
		b.start(&ir.Block{})
	}
	return b.pop
}

// held is an index that is evaluated once and then read from a local.
type held struct {
	ast.Expr
	local *ir.Local
	first bool // evaluated here
}

func (b *body) held(e *held) *ir.Value {
	if e.first {
		b.set(e.local, b.want(e.Expr, e.local.Type))
	}
	return b.get(e.local)
}

// again reports an expression that can be written twice.
func again(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident, *ast.BasicLit:
		return true
	case *ast.ParenExpr:
		return again(e.X)
	}
	return false
}

// twice returns the path of x op= y for the assignment and for the value. An
// index other than a name or a number goes to a local, where it stands. The
// first one of a path goes there before the variable is read, like an index
// that has a line of its own. Nothing can fail between the two.
func (b *body) twice(e ast.Expr) (to, from ast.Expr, indexed bool) {
	switch e := e.(type) {
	case *ast.SelectorExpr:
		to, from, indexed = b.twice(e.X)
		return &ast.SelectorExpr{X: to, Sel: e.Sel}, &ast.SelectorExpr{X: from, Sel: e.Sel}, indexed
	case *ast.IndexExpr:
		to, from, indexed = b.twice(e.X)
		x, y := e.Index, e.Index
		if !b.steady(e.Index) {
			l := b.hidden(ir.Uint)
			if !indexed {
				b.set(l, b.want(e.Index, ir.Uint))
			}
			x, y = &held{e.Index, l, indexed}, &held{e.Index, l, false}
		}
		return &ast.IndexExpr{X: to, Lbrack: e.Lbrack, Index: x, Rbrack: e.Rbrack}, &ast.IndexExpr{X: from, Lbrack: e.Lbrack, Index: y, Rbrack: e.Rbrack}, true
	}
	return e, e, false
}

// fetched refuses to assign to what a method of a descriptor has read.
func (b *body) fetched(x ast.Expr, sign string) {
	path, base := steps(x)
	if call, ok := base.(*ast.CallExpr); ok {
		if f, ok := call.Fun.(*ast.SelectorExpr); ok {
			base = f.X
		}
	}
	if d, _ := b.descriptorOf(base); d != nil {
		hint := ""
		if len(path) == 0 {
			hint = ", or name the value itself, as in " + (&stored{d: d}).form() + " " + sign + " x"
		} else if d.Scope == "box" {
			hint = ", or name the part with Part"
		}
		b.fail(x.Pos(), "E_TYPE", "%s is in storage and this is a copy: compute the new value and write it with Set%s", d.Name, hint)
	}
}

// combine lowers x op= y as x = x op y.
func (b *body) combine(x ast.Expr, op token.Token, at token.Pos, y ast.Expr) {
	if p := b.placeOf(x); p != nil {
		b.adjust(p, op, at, y)
		return
	}
	if _, ok := b.partType(x); ok { // the part is read before y
		b.push()
		defer b.pop()
		x = b.partOnce(x, b.keeps(nil, b.changes(x)))
		b.update(x, &ast.BinaryExpr{X: x, OpPos: at, Op: op, Y: y})
		return
	}
	b.copied(x)
	b.fetched(x, op.String()+"=")
	b.push()
	defer b.pop()
	to, from, _ := b.twice(x)
	b.assign(&ast.AssignStmt{Lhs: []ast.Expr{to}, TokPos: at, Tok: token.ASSIGN, Rhs: []ast.Expr{&ast.BinaryExpr{X: from, OpPos: at, Op: op, Y: y}}})
}

// tally lowers x++ and x--.
func (b *body) tally(s *ast.IncDecStmt) {
	op := map[token.Token]token.Token{token.INC: token.ADD, token.DEC: token.SUB}[s.Tok]
	n := len(b.errs)
	if !b.guard(func() {
		b.combine(s.X, op, s.TokPos, &ast.BasicLit{ValuePos: s.TokPos + 1, Kind: token.INT, Value: "1"})
	}) {
		if len(b.errs) > n && b.errs[n].ID == "E_TYPE" && !strings.Contains(b.errs[n].Reason, ": calculate") && b.errs[n].Offset == b.files.PositionFor(s.TokPos, false).Offset {
			b.errs[n].Reason = s.Tok.String() + " counts in unsigned integers, write the assignment for other types"
		}
		panic(bail{})
	}
}

// choose lowers a switch. One with a subject is a match, one without is a chain
// of ifs.
func (b *body) choose(s *ast.SwitchStmt) {
	rest := &ast.CaseClause{Case: s.Body.Rbrace, Colon: s.Body.Rbrace}
	var arms []*ast.CaseClause
	for _, arm := range s.Body.List {
		if c := arm.(*ast.CaseClause); c.List == nil {
			rest = c
		} else {
			arms = append(arms, c)
		}
	}
	from, end := len(b.fn.Blocks)-1, &ir.Block{}
	b.loops = append(b.loops, loop{end: end, at: b.at})
	switch {
	case s.Tag == nil && len(arms) > 0:
		b.chain(s, arms, rest, nil)
	case len(arms) > 0:
		if own := b.unmoved(s.Tag, arms); own != nil {
			b.chain(s, arms, rest, own)
			break
		}
		subject := b.subject(s.Tag)
		if subject == nil || b.matched(subject.Type, arms) {
			b.match(s.Tag, subject, append(arms, rest), end)
			break
		}
		b.push()
		v := b.hidden(subject.Type)
		b.set(v, subject)
		b.chain(s, arms, rest, v)
		b.pop()
	default:
		if s.Tag != nil {
			b.subject(s.Tag)
		}
		b.block(rest.Body)
	}
	b.loops = b.loops[:len(b.loops)-1]
	if leads(b.fn.Blocks[from:], end) {
		if b.cur != nil {
			b.leave(ir.Jump, nil, end)
		}
		b.start(end)
	}
}

// unmoved returns the variable that a switch compares, if no case changes it.
// Then the comparisons read it itself.
func (b *body) unmoved(tag ast.Expr, arms []*ast.CaseClause) *ir.Local {
	id, ok := ast.Unparen(tag).(*ast.Ident)
	if !ok {
		return nil
	}
	v, _ := b.find(id.Name)
	if v.local == nil || v.pointer || !b.allows(limit{equal: true}, v.local.Type) || b.matched(v.local.Type, arms) {
		return nil
	}
	for _, c := range arms {
		if slices.ContainsFunc(c.List, b.changes) {
			return nil
		}
	}
	return v.local
}

// chain runs the first arm that has a value which holds.
// With a subject that is a value equal to it.
func (b *body) chain(s *ast.SwitchStmt, arms []*ast.CaseClause, rest *ast.CaseClause, subject *ir.Local) {
	kind := ir.Bool
	if subject != nil {
		kind = subject.Type
	}
	seen := map[ir.Const]bool{}
	var tests []ast.Expr
	for _, c := range arms {
		var test ast.Expr
		for _, e := range c.List {
			if !b.guard(func() { b.constantCase(e, kind, false, seen) }) {
				continue
			}
			if subject == nil {
				b.nameless[e] = true // Go compares it with a true of type bool
			} else {
				e = &ast.BinaryExpr{X: &held{Expr: e, local: subject}, OpPos: e.Pos(), Op: token.EQL, Y: e}
			}
			if test == nil {
				test = e
			} else {
				test = &ast.BinaryExpr{X: test, OpPos: e.Pos(), Op: token.LOR, Y: e}
			}
		}
		if test == nil { // all were wrong
			test = &ast.Ident{NamePos: c.Case, Name: "true"}
		}
		tests = append(tests, test)
	}
	var next ast.Stmt // positions grow with every step inwards, wherever the default is
	if rest.Colon != s.Body.Rbrace {
		next = &ast.BlockStmt{Lbrace: rest.Colon, List: rest.Body, Rbrace: s.Body.Rbrace}
	}
	for i := len(arms) - 1; i >= 0; i-- {
		code := &ast.BlockStmt{Lbrace: arms[i].Colon, List: arms[i].Body, Rbrace: s.Body.Rbrace}
		next = &ast.IfStmt{If: arms[i].Case, Cond: tests[i], Body: code, Else: next}
	}
	b.do(next)
}

// matched reports whether every case of a switch on type t is a constant that a
// match can test. What is wrong with one comes out later.
func (b *body) matched(t ir.Type, arms []*ast.CaseClause) bool {
	if !text(t) && !isInteger(t) {
		return false
	}
	for _, c := range arms {
		for _, e := range c.List {
			known, constant := b.errs, true
			if b.guard(func() { _, constant = b.caseOf(e, t) }); !constant {
				return false
			}
			b.errs = known
		}
	}
	return true
}
