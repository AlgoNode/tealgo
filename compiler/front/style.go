package front

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file has the hints on style of tealgo vet, see docs/VET.md. They look at
// the source alone. Each one names a shorter form that does the same and makes
// no program larger or dearer. Code where that is not certain gets no hint.

// Rules on style.
const (
	namedNumber = "named-number"
	lsigCheck   = "lsig-check"
	shortLoop   = "short-loop"
	shorterForm = "shorter-form"
)

// Edit is one change that a hint on style asks for, in a file of the build.
type Edit struct {
	Start, End int // as Source.Start counts
	Text       string
}

// numberNames are the constants of tealgo/tx, by the field that has the number.
var numberNames = map[string][]string{
	"TypeEnum":     {"", "KindPayment", "KindKeyRegistration", "KindAssetConfig", "KindAssetTransfer", "KindAssetFreeze", "KindApplicationCall"},
	"OnCompletion": {"ActionNoOp", "ActionOptIn", "ActionCloseOut", "ActionClearState", "ActionUpdateApplication", "ActionDeleteApplication"},
}

// mostRepeated limits what a loop may repeat, in names and literals. A larger
// statement can take more bytes than its loop.
const mostRepeated = 14

// styler collects the hints on one file.
type styler struct {
	*unit
	of    *source
	taken map[string]bool   // names that are more than a callee or a field
	steps map[ast.Stmt]bool // of loops, which have forms of their own
	list  []*Finding
}

// styles returns the hints on the contract and the packages of its module. A
// copy of a package from elsewhere stays as it is, and so does the library.
func (u *unit) styles() (list []*Finding) {
	for _, s := range u.sources {
		if _, library := standard(s.Package); library || s.Copy != nil {
			continue
		}
		y := &styler{unit: u, of: s, taken: map[string]bool{}, steps: map[ast.Stmt]bool{}}
		y.names()
		ast.Inspect(s.file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				return n.Body != nil
			case *ast.BinaryExpr:
				if n.Op == token.EQL || n.Op == token.NEQ {
					y.number(n, n.X, n.Y)
					y.number(n, n.Y, n.X)
				}
			case *ast.SwitchStmt:
				for _, c := range n.Body.List {
					for _, e := range c.(*ast.CaseClause).List {
						if n.Tag != nil {
							y.number(e, n.Tag, e)
						}
					}
				}
			case *ast.BlockStmt:
				y.signed(n.List)
			case *ast.CaseClause:
				y.signed(n.Body)
			case *ast.SelectorExpr:
				y.own(n)
			case *ast.CallExpr:
				y.length(n)
			case *ast.AssignStmt:
				y.assign(n)
			case *ast.IfStmt:
				y.present(n)
			case *ast.ForStmt:
				y.steps[n.Init], y.steps[n.Post] = true, true
				y.counts(n)
			case *ast.RangeStmt:
				y.repeats(n)
			}
			return true
		})
		list = append(list, y.list...)
	}
	return list
}

// hint adds a hint about a node. A second one about the same node says nothing new.
func (y *styler) hint(rule string, n ast.Node, reason, repair string, edits ...Edit) {
	at := y.span(n.Pos(), n.End())
	if slices.ContainsFunc(y.list, func(f *Finding) bool { return f.ID == rule && f.span == at }) {
		return
	}
	y.list = append(y.list, &Finding{Hint: true, Style: true, span: at, Diagnostic: Diagnostic{ID: rule, Reason: reason}, Repair: repair, Edits: edits})
}

func (y *styler) edit(from, to token.Pos, text string) Edit {
	at := y.span(from, to)
	return Edit{at.Start, at.End, text}
}

// text is the source of a node.
func (y *styler) text(n ast.Node) string {
	at := y.span(n.Pos(), n.End())
	return string(y.of.Text[at.Start-y.of.Start : at.End-y.of.Start])
}

func (y *styler) names() {
	callees := map[*ast.Ident]bool{}
	ast.Inspect(y.of.file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.CallExpr:
			if id, ok := n.Fun.(*ast.Ident); ok {
				callees[id] = true
			}
		case *ast.SelectorExpr:
			callees[n.Sel] = true
			if id, ok := n.X.(*ast.Ident); ok {
				callees[id] = true
			}
		case *ast.Ident:
			if !callees[n] {
				y.taken[n.Name] = true
			}
		}
		return true
	})
}

// imported returns the name of a package of the library in this file, and what
// to say if the file does not import it yet.
func (y *styler) imported(name string) (as, also string, ok bool) {
	for _, s := range y.of.file.Imports {
		if s.Path.Value != strconv.Quote("tealgo/"+name) {
			continue
		}
		if s.Name != nil {
			return s.Name.Name, "", true
		}
		return name, "", true
	}
	return name, ", and import tealgo/" + name, !y.taken[name] && !y.unit.taken[y.of.pack.prefix+name]
}

// field returns the field of a transaction that an expression reads.
func (y *styler) field(e ast.Expr) (of ast.Expr, name string) {
	s, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok {
		return nil, ""
	}
	if id, ok := s.X.(*ast.Ident); ok && id.Name == "txn" || y.calls(s.X) == "Group" {
		return s.X, s.Sel.Name
	}
	return nil, ""
}

// mine reports a field of the transaction itself.
func (y *styler) mine(e ast.Expr, name string) bool {
	of, field := y.field(e)
	_, own := of.(*ast.Ident)
	return own && field == name
}

// outside reports a constant that depends on a template, so another build has
// another value.
func (y *styler) outside(id *ast.Ident) bool {
	c := y.constants[y.sym(id)]
	return c != nil && (isTemplate(c.value) || contains(c.value, func(n ast.Node) bool {
		of, ok := n.(*ast.Ident)
		return ok && y.outside(of)
	}))
}

// fixed returns the value of a literal or a constant that is a number and
// stands in the source.
func (y *styler) fixed(e ast.Expr) (n uint64, ok bool) {
	switch e := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		n, err := strconv.ParseUint(e.Value, 0, 64)
		return n, e.Kind == token.INT && err == nil
	case *ast.Ident:
		c, ok := y.consts[y.sym(e)]
		if !ok || c.Type != ir.Uint || y.outside(e) {
			return 0, false
		}
		return c.Word, true
	}
	return 0, false
}

// numbered returns the name of a field of any transaction, also one in a
// variable. It is silent if a record has a field of that name.
func (y *styler) numbered(e ast.Expr) string {
	s, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	if _, name := y.field(s); name != "" {
		return name
	}
	if numberNames[s.Sel.Name] == nil || !y.local(s.X) || slices.ContainsFunc(y.decls, func(d ast.Decl) bool {
		return contains(d, func(n ast.Node) bool {
			f, ok := n.(*ast.StructType)
			return ok && slices.ContainsFunc(f.Fields.List, func(f *ast.Field) bool {
				return slices.ContainsFunc(f.Names, func(id *ast.Ident) bool { return id.Name == s.Sel.Name })
			})
		})
	}) {
		return ""
	}
	return s.Sel.Name
}

// number looks for a number of a field that tealgo/tx names.
func (y *styler) number(whole ast.Node, field, e ast.Expr) {
	names := numberNames[y.numbered(field)]
	n, ok := y.fixed(e)
	if !ok || n >= uint64(len(names)) || names[n] == "" {
		return
	}
	shown := strconv.FormatUint(n, 10)
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		c := y.constants[y.sym(id)]
		if c == nil || y.home(c.name.Pos()).Package == "tealgo/tx" || contains(c.value, func(n ast.Node) bool { _, ok := n.(*ast.SelectorExpr); return ok }) {
			return
		}
		shown = id.Name + " is " + shown + ", which"
	}
	as, also, ok := y.imported("tx")
	if !ok {
		return
	}
	with := as + "." + names[n]
	change := y.edit(e.Pos(), e.End(), with)
	line := with
	if whole != ast.Node(e) {
		line = y.changed(whole, change)
	} else {
		line = "case " + line
	}
	y.hint(namedNumber, whole, shown+" has the name "+names[n]+" in tealgo/tx", "write "+line+also, change)
}

// changed is the source of a node after some changes, in the order of the source.
func (y *styler) changed(n ast.Node, edits ...Edit) string {
	at := y.span(n.Pos(), n.End())
	text, from := "", at.Start
	for _, e := range edits {
		text += string(y.of.Text[from-y.of.Start:e.Start-y.of.Start]) + e.Text
		from = e.End
	}
	return text + string(y.of.Text[from-y.of.Start:at.End-y.of.Start])
}

// signed looks in the statements of one block of a signature program for checks
// that tealgo/lsig has.
func (y *styler) signed(block []ast.Stmt) {
	if !y.signs {
		return
	}
	as, also, ok := y.imported("lsig")
	if !ok {
		return
	}
	var checks []*ast.CallExpr
	var parts []ast.Expr // what all of them ask, and nil for each other statement
	for _, s := range block {
		x, ok := s.(*ast.ExprStmt)
		if !ok || y.calls(x.X) != "Assert" || len(x.X.(*ast.CallExpr).Args) == 0 {
			parts = append(parts, nil)
			continue
		}
		c := x.X.(*ast.CallExpr)
		checks = append(checks, c)
		parts = append(parts, conjuncts(c.Args[0])...)
	}
	sponsored := y.sponsored(parts)
	var first ast.Node
	var edits []Edit
	var calls []string
	for _, c := range checks {
		// The order stays, because another one can take more bytes.
		var lines, left []string
		found := false
		rest := func() {
			if len(left) > 0 {
				end := y.text(c)[c.Args[0].End()-c.Pos():]
				lines = append(lines, y.text(c.Fun)+"("+strings.Join(left, " && ")+end)
			}
			left = nil
		}
		for _, e := range conjuncts(c.Args[0]) {
			name := y.lsig(e)
			switch at := slices.Index(sponsored, e); {
			case at > 0:
				found = true
			case at < 0 && (name == "" || name == "fee" || name == "place"):
				left = append(left, y.text(e))
			default:
				if at == 0 {
					name = "SponsoredNoRekey()"
				}
				rest()
				found = true
				lines, calls = append(lines, as+"."+name), append(calls, as+"."+name)
			}
		}
		rest()
		if !found {
			continue
		}
		if first == nil {
			first = c
		}
		edits = append(edits, y.edit(c.Pos(), c.End(), strings.Join(lines, "\n")))
	}
	if first == nil {
		return
	}
	what := "this check"
	if len(edits) > 1 || len(calls) > 1 || sponsored != nil {
		what = "checks from here on"
	}
	y.hint(lsigCheck, first, "tealgo/lsig has "+what, "write "+strings.Join(calls, "; ")+" for the same"+also, edits...)
}

// sponsored returns the three conditions of SponsoredNoRekey if they follow each
// other directly, in any order. What stands between them could accept before one
// of them or need another one first.
func (y *styler) sponsored(parts []ast.Expr) []ast.Expr {
	for i := range len(parts) - 2 {
		three, found := parts[i:i+3], map[string]bool{}
		for _, e := range three {
			if e != nil {
				found[y.lsig(e)] = true
			}
		}
		if found["fee"] && found["place"] && found["NoRekey()"] {
			return three
		}
	}
	return nil
}

// conjuncts returns what && joins.
func conjuncts(e ast.Expr) []ast.Expr {
	if b, ok := ast.Unparen(e).(*ast.BinaryExpr); ok && b.Op == token.LAND {
		return append(conjuncts(b.X), conjuncts(b.Y)...)
	}
	return []ast.Expr{e}
}

// lsig returns the call of tealgo/lsig that checks what a condition says, or
// "fee" and "place" for two parts of SponsoredNoRekey.
func (y *styler) lsig(e ast.Expr) string {
	b, ok := ast.Unparen(e).(*ast.BinaryExpr)
	if !ok {
		return ""
	}
	n, fixed := y.fixed(b.Y)
	switch {
	case b.Op == token.EQL && y.mine(b.X, "Fee") && fixed && n == 0:
		return "fee"
	case (b.Op == token.GTR || b.Op == token.NEQ) && y.mine(b.X, "GroupIndex") && fixed && n == 0:
		return "place"
	case b.Op == token.EQL:
		field, to := y.compared(b)
		if name := map[string]string{"RekeyTo": "NoRekey()", "CloseRemainderTo": "NoClose()", "AssetCloseTo": "NoAssetClose()"}[field]; y.calls(to) == "Zero" {
			return name
		}
	case b.Op == token.LOR:
		x, isX := ast.Unparen(b.X).(*ast.BinaryExpr)
		z, isZ := ast.Unparen(b.Y).(*ast.BinaryExpr)
		if !isX || !isZ || x.Op != token.EQL || z.Op != token.EQL {
			break
		}
		field, none := y.compared(x)
		other, to := y.compared(z)
		if y.calls(to) == "Zero" {
			none, to = to, none
		}
		if name := map[string]string{"CloseRemainderTo": "CloseOnlyTo", "AssetCloseTo": "AssetCloseOnlyTo"}[field]; name != "" && field == other && y.calls(none) == "Zero" && y.plain(to) {
			return name + "(" + y.text(ast.Unparen(to)) + ")"
		}
	}
	return ""
}

// compared returns the field of the transaction in a comparison and the other side.
func (y *styler) compared(b *ast.BinaryExpr) (field string, with ast.Expr) {
	for _, side := range [][2]ast.Expr{{b.X, b.Y}, {b.Y, b.X}} {
		if of, name := y.field(side[0]); name != "" {
			if _, own := of.(*ast.Ident); own {
				return name, ast.Unparen(side[1])
			}
		}
	}
	return "", nil
}

// plain reports a name or a field of one, which cannot fail. The function of the
// library reads it also where || did not.
func (y *styler) plain(e ast.Expr) bool {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		return y.plain(e.X)
	}
	return false
}

func contains(root ast.Node, what func(ast.Node) bool) (found bool) {
	ast.Inspect(root, func(n ast.Node) bool {
		found = found || n != nil && what(n)
		return !found
	})
	return found
}

// uses counts an identifier.
func uses(root ast.Node, name string) (count int) {
	ast.Inspect(root, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			count += uses(s.X, name)
			return false
		}
		if id, ok := n.(*ast.Ident); ok && id.Name == name {
			count++
		}
		return true
	})
	return count
}

// own looks for a field of the transaction that is read through its place.
func (y *styler) own(s *ast.SelectorExpr) {
	call, ok := s.X.(*ast.CallExpr)
	if !ok || y.calls(call) != "Group" || len(call.Args) != 1 || !y.mine(call.Args[0], "GroupIndex") {
		return
	}
	y.hint(shorterForm, s, "this is the transaction itself", "write txn."+s.Sel.Name, y.edit(s.Pos(), s.End(), "txn."+s.Sel.Name))
}

func (y *styler) length(call *ast.CallExpr) {
	if y.calls(call) != "Len" || len(call.Args) != 1 || y.taken["len"] || y.unit.taken[y.of.pack.prefix+"len"] {
		return
	}
	y.hint(shorterForm, call, "Go has len for this", "write "+y.changed(call, y.edit(call.Fun.Pos(), call.Fun.End(), "len")), y.edit(call.Fun.Pos(), call.Fun.End(), "len"))
}

// assign looks for x = x + y, and for a value that is read to know whether it is there.
func (y *styler) assign(s *ast.AssignStmt) {
	if text := y.exists(s); text != "" {
		y.hint(shorterForm, s, "this reads the value only to know whether it is there", "write "+text, y.edit(s.Pos(), s.End(), text))
		return
	}
	if s.Tok != token.ASSIGN || len(s.Lhs) != 1 || len(s.Rhs) != 1 || y.steps[s] {
		return
	}
	b, ok := s.Rhs[0].(*ast.BinaryExpr)
	if !ok || !slices.Contains([]token.Token{token.ADD, token.SUB, token.MUL, token.QUO, token.REM, token.AND, token.OR, token.XOR, token.SHL, token.SHR}, b.Op) ||
		!same(s.Lhs[0], b.X) {
		return
	}
	if !y.local(s.Lhs[0]) && !y.quiet(b.Y) {
		return // the call can change the left side
	}
	x := y.text(s.Lhs[0])
	text := x + " " + b.Op.String() + "= " + y.text(ast.Unparen(b.Y))
	if n, ok := b.Y.(*ast.BasicLit); ok && n.Value == "1" && (b.Op == token.ADD || b.Op == token.SUB) {
		text = x + strings.Repeat(b.Op.String(), 2)
	}
	y.hint(shorterForm, s, "the left side stands here twice", "write "+text, y.edit(s.Pos(), s.End(), text))
}

// quiet reports an expression that calls only functions of the language.
func (y *styler) quiet(e ast.Expr) bool {
	return !contains(e, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return false
		}
		id, name := call.Fun.(*ast.Ident)
		return !name || y.owned(id) != ""
	})
}

// same compares two expressions. One with a call is never the same.
func same(a, b ast.Expr) bool {
	switch a := a.(type) {
	case *ast.Ident:
		b, ok := b.(*ast.Ident)
		return ok && a.Name == b.Name
	case *ast.BasicLit:
		b, ok := b.(*ast.BasicLit)
		return ok && a.Value == b.Value
	case *ast.SelectorExpr:
		b, ok := b.(*ast.SelectorExpr)
		return ok && a.Sel.Name == b.Sel.Name && same(a.X, b.X)
	case *ast.IndexExpr:
		b, ok := b.(*ast.IndexExpr)
		return ok && same(a.X, b.X) && same(a.Index, b.Index)
	case *ast.BinaryExpr:
		b, ok := b.(*ast.BinaryExpr)
		return ok && a.Op == b.Op && same(a.X, b.X) && same(a.Y, b.Y)
	case *ast.CompositeLit:
		b, ok := b.(*ast.CompositeLit)
		return ok && a.Type != nil && b.Type != nil && same(a.Type, b.Type) && slices.EqualFunc(a.Elts, b.Elts, same)
	case *ast.KeyValueExpr:
		b, ok := b.(*ast.KeyValueExpr)
		return ok && same(a.Key, b.Key) && same(a.Value, b.Value)
	}
	return false
}

// exists returns the form with Exists of _, ok := m[k] or _, ok := g.Get().
func (y *styler) exists(s *ast.AssignStmt) string {
	call := y.asked(s)
	if call == "" {
		return ""
	}
	return y.text(s.Lhs[1]) + " " + s.Tok.String() + " " + call
}

func (y *styler) asked(s *ast.AssignStmt) string {
	if len(s.Lhs) != 2 || len(s.Rhs) != 1 {
		return ""
	}
	first, blank := s.Lhs[0].(*ast.Ident)
	if ok, name := s.Lhs[1].(*ast.Ident); !blank || first.Name != "_" || !name || ok.Name == "_" {
		return ""
	}
	of, key := ast.Expr(nil), ""
	switch e := s.Rhs[0].(type) {
	case *ast.IndexExpr:
		of, key = e.X, y.text(e.Index)
	case *ast.CallExpr:
		if m, ok := e.Fun.(*ast.SelectorExpr); ok && m.Sel.Name == "Get" && len(e.Args) == 0 {
			of = m.X
		}
	}
	id, ok := of.(*ast.Ident)
	if !ok {
		return ""
	}
	if slot := y.slots[y.sym(id)]; slot == nil || slot.Foreign || (slot.KeyType == "") != (key == "") {
		return ""
	}
	return id.Name + ".Exists(" + key + ")"
}

// begins reports a condition that reads a name before anything else.
func begins(e ast.Expr, name string) bool {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return begins(e.X, name)
	case *ast.UnaryExpr:
		return begins(e.X, name)
	case *ast.BinaryExpr:
		return begins(e.X, name)
	case *ast.Ident:
		return e.Name == name
	}
	return false
}

// present does the same for a condition that has the only use of the answer. It
// has to come first there, because what is before it could change the storage.
func (y *styler) present(s *ast.IfStmt) {
	init, ok := s.Init.(*ast.AssignStmt)
	if !ok || init.Tok != token.DEFINE {
		return
	}
	call := y.asked(init)
	if call == "" {
		return
	}
	name := init.Lhs[1].(*ast.Ident).Name
	if !begins(s.Cond, name) || uses(s.Cond, name) != 1 || uses(s.Body, name) > 0 || s.Else != nil && uses(s.Else, name) > 0 {
		return
	}
	var at *ast.Ident
	ast.Inspect(s.Cond, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == name && at == nil {
			at = id
		}
		return true
	})
	text := y.changed(s.Cond, y.edit(at.Pos(), at.End(), call))
	y.hint(shorterForm, init, "this reads the value only to know whether it is there", "write if "+text, y.edit(init.Pos(), s.Cond.End(), text))
}

// counts looks for a loop that counts to a constant.
func (y *styler) counts(s *ast.ForStmt) {
	init, ok := s.Init.(*ast.AssignStmt)
	if !ok {
		return
	}
	plain, start := *s, *init
	if call, ok := start.Rhs[0].(*ast.CallExpr); ok && y.calls(call) == "uint64" && len(call.Args) == 1 {
		start.Rhs = call.Args
	}
	plain.Init = &start
	id, bound := counted(&plain)
	if id == nil {
		return
	}
	i := id.Name
	if _, fixed := y.fixed(bound); !fixed {
		return
	}
	text := "range " + y.text(bound)
	if uses(s.Body, i) > 0 {
		text = i + " := " + text
	}
	y.hint(shorterForm, s, "this counts to a constant", "write for "+text, y.edit(init.Pos(), s.Post.End(), text))
}

// changed reports a block that can change a local variable. A method can do that
// too, if its receiver is a pointer.
func changed(root ast.Node, name string) bool {
	return contains(root, func(n ast.Node) bool {
		var to []ast.Expr
		switch n := n.(type) {
		case *ast.AssignStmt:
			to = n.Lhs
		case *ast.IncDecStmt:
			to = []ast.Expr{n.X}
		case *ast.RangeStmt:
			to = []ast.Expr{n.Key, n.Value}
		case *ast.UnaryExpr:
			return n.Op == token.AND && uses(n.X, name) > 0
		case *ast.CallExpr:
			m, ok := n.Fun.(*ast.SelectorExpr)
			return ok && uses(m.X, name) > 0
		}
		return slices.ContainsFunc(to, func(e ast.Expr) bool { return e != nil && uses(e, name) > 0 })
	})
}

// repeats looks for a loop over two or three fixed values with one short statement.
func (y *styler) repeats(s *ast.RangeStmt) {
	if len(s.Body.List) != 1 || s.Tok == token.ASSIGN {
		return
	}
	body := s.Body.List[0]
	switch b := body.(type) {
	case *ast.ExprStmt:
	case *ast.AssignStmt:
		if slices.ContainsFunc(b.Lhs, func(e ast.Expr) bool { return !y.local(e) }) {
			return
		}
	default:
		return
	}
	count, index, value := uint64(0), "", ""
	list, isList := s.X.(*ast.CompositeLit)
	if isList {
		count = uint64(len(list.Elts))
	} else if n, ok := y.fixed(s.X); ok {
		count = n
	}
	if count < 2 || count > 3 {
		return
	}
	if id, ok := s.Key.(*ast.Ident); ok && id.Name != "_" {
		index = id.Name
	}
	if id, ok := s.Value.(*ast.Ident); ok && id.Name != "_" {
		value = id.Name
	}
	if isList && !y.simple(list, count, body) {
		return
	}
	// A text or a key of storage that stands here twice can become a constant
	// that each method loads.
	size, sure, message := 0, true, ast.Expr(nil)
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if y.calls(n) == "Assert" && len(n.Args) == 2 {
				message = n.Args[1]
			}
		case *ast.BinaryExpr:
			sure = sure && (n.Op != token.SUB || index == "" || uses(n, index) == 0) // 0 - 1 is no constant
		case *ast.BasicLit:
			size++
			sure = sure && (n.Kind != token.STRING || ast.Expr(n) == message)
		case *ast.Ident:
			size++
			sure = sure && y.slots[y.sym(n)] == nil
		case *ast.IndexExpr:
			if of, ok := n.X.(*ast.CompositeLit); ok {
				size++
				id, own := n.Index.(*ast.Ident)
				sure = sure && own && id.Name == index && uses(of, index) == 0 && y.simple(of, count, body)
				return false
			}
		}
		return true
	})
	if !sure || size*int(count-1) > mostRepeated {
		return
	}
	var lines []string
	for i := range count {
		var edits []Edit
		names := map[*ast.Ident]bool{} // of fields
		ast.Inspect(body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				names[n.Sel] = true
			case *ast.KeyValueExpr:
				if id, ok := n.Key.(*ast.Ident); ok {
					names[id] = true
				}
			case *ast.IndexExpr:
				if of, ok := n.X.(*ast.CompositeLit); ok {
					edits = append(edits, y.edit(n.Pos(), n.End(), y.text(of.Elts[i])))
					return false
				}
			case *ast.Ident:
				switch {
				case names[n]:
				case index != "" && n.Name == index:
					edits = append(edits, y.edit(n.Pos(), n.End(), strconv.FormatUint(i, 10)))
				case value != "" && n.Name == value && isList:
					edits = append(edits, y.edit(n.Pos(), n.End(), y.text(list.Elts[i])))
				}
			}
			return true
		})
		lines = append(lines, y.changed(body, edits...))
	}
	y.hint(shortLoop, s, fmt.Sprintf("a loop over %d fixed values costs more than its statement %d times", count, count), "write "+strings.Join(lines, "; "),
		y.edit(s.Pos(), s.End(), strings.Join(lines, "\n")))
}

// local reports a variable of the function.
func (y *styler) local(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && !y.unit.taken[y.sym(id)]
}

// simple reports a list whose values can stand where the loop uses them: local
// names that the statement does not change, and numbers of type uint64.
func (y *styler) simple(list *ast.CompositeLit, count uint64, body ast.Node) bool {
	of, ok := list.Type.(*ast.ArrayType)
	if !ok || uint64(len(list.Elts)) != count {
		return false
	}
	kind, _ := of.Elt.(*ast.Ident)
	return !slices.ContainsFunc(list.Elts, func(e ast.Expr) bool {
		if id, ok := e.(*ast.Ident); ok && y.local(e) && id.Name != "true" && id.Name != "false" {
			return changed(body, id.Name)
		}
		_, fixed := y.fixed(e)
		return !fixed || kind == nil || kind.Name != "uint64"
	})
}
