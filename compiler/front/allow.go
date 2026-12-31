package front

import (
	"go/ast"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// unusedAllow is the rule for an exception that accepts nothing.
const unusedAllow = "unused-allow"

// exception accepts what one rule of the static checks says about a function, a
// statement or a constant.
type exception struct {
	rule string
	at   int      // of the directive
	of   avm.Span // what it stands before
	own  bool     // in the contract, not in a package that others share
	used bool
}

var allowForm = regexp.MustCompile(`^allow ([a-z-]+) ("(?:[^"\\]|\\.)*")$`)

func isAllow(c *ast.Comment) bool {
	return c.Text == prefix+"allow" || strings.HasPrefix(c.Text, prefix+"allow ")
}

// allowed reads an exception for a node.
func (u *unit) allowed(c *ast.Comment, n ast.Node) {
	m := allowForm.FindStringSubmatch(c.Text[len(prefix):])
	reason := ""
	if m != nil {
		reason, _ = strconv.Unquote(m[2])
	}
	if strings.TrimSpace(reason) == "" {
		u.fail(c.Pos(), "E_DIRECTIVE", "an exception has the form //tealgo:allow RULE \"reason\"")
	}
	if _, ok := texts[m[1]]; !ok {
		u.fail(c.Pos(), "E_DIRECTIVE", "unknown rule %s, docs/VET.md lists them", m[1])
	}
	u.exceptions = append(u.exceptions, &exception{rule: m[1], at: u.span(c.Pos(), c.End()).Start, of: u.span(n.Pos(), n.End()), own: u.home(c.Pos()).Package == ""})
}

// excepted reads the exceptions above a constant. They are its only directives.
func (u *unit) excepted(doc *ast.CommentGroup, n ast.Node, attached map[*ast.CommentGroup]bool) {
	if doc == nil || !slices.ContainsFunc(doc.List, isAllow) {
		return
	}
	attached[doc] = true
	for _, c := range doc.List {
		if isAllow(c) {
			u.guard(func() { u.allowed(c, n) })
		} else if strings.HasPrefix(c.Text, prefix) {
			u.report(c.Pos(), "E_DIRECTIVE", "directive is not attached to a function")
		}
	}
}

// statement returns the statement that a comment inside a function stands
// before, in the same block.
func statement(f *ast.FuncDecl, c *ast.Comment) (next ast.Stmt) {
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil || c.Pos() < n.Pos() || c.Pos() >= n.End() {
			return false
		}
		next = nil // a deeper node has the comment, and only a block counts
		var list []ast.Stmt
		switch n := n.(type) {
		case *ast.BlockStmt:
			list = n.List
		case *ast.CaseClause:
			list = n.Body
		}
		if i := slices.IndexFunc(list, func(s ast.Stmt) bool { return s.Pos() > c.Pos() }); i >= 0 {
			next = list[i]
		}
		return true
	})
	return next
}

// inside returns the function around a position.
func inside(file *ast.File, at token.Pos) *ast.FuncDecl {
	for _, d := range file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Body != nil && f.Body.Pos() < at && at < f.Body.End() {
			return f
		}
	}
	return nil
}

// accepted leaves out the findings that the source accepts and adds the
// exceptions of the contract that accept nothing.
func (a *App) accepted(all []*Finding) (left []Finding) {
	var style []Finding
	for _, x := range a.exceptions {
		x.used = false
	}
	for _, f := range all {
		ok := false
		for _, x := range a.exceptions {
			if x.rule == f.ID && x.of.Start <= f.span.Start && f.span.Start < x.of.End {
				x.used, ok = true, true
			}
		}
		switch {
		case ok:
		case f.Style:
			style = append(style, *f) // comes last
		default:
			left = append(left, *f)
		}
	}
	for _, x := range a.exceptions {
		if x.own && !x.used {
			left = append(left, Finding{Diagnostic: a.At(x.at, unusedAllow, "nothing here breaks the rule "+x.rule), Repair: "remove the line"})
		}
	}
	return append(left, style...)
}
