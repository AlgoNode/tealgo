package front

import (
	"go/ast"
	"go/scanner"
	"go/token"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file has the two rules for names. What clients can call has a capital
// letter and a directive, and its name for them starts with the small one. The
// fields of the transaction, the block and the application are values behind
// txn, global and app.

func upper(c byte) bool { return 'A' <= c && c <= 'Z' }

// wireOf returns the name that clients use for a name of the source: the same
// with a small first letter. It has no answer for two capitals at the start,
// such as IDOf, since nobody means iDOf.
func wireOf(name string) (string, bool) {
	if name == "" || !upper(name[0]) || len(name) > 1 && upper(name[1]) {
		return name, false
	}
	return strings.ToLower(name[:1]) + name[1:], true
}

// published is the name of a value in storage for clients. One with two
// capitals at the start stays, because no directive can give it another.
func (u *unit) published(name string) string {
	wire, _ := wireOf(name)
	return wire
}

// SourceName returns a name of the source for a method that clients call wire,
// and whether the method needs name=, because the rule does not lead back. The
// names that taken knows are not free. Reserved ones are among them only for a
// function of the contract.
func SourceName(wire string, taken func(string) bool) (name string, needs bool) {
	name = strings.TrimLeft(wire, "_")
	if name == "" || !token.IsIdentifier(name) && !token.IsKeyword(name) {
		return wire, true
	}
	name = strings.ToUpper(name[:1]) + name[1:]
	for name = either(name, "Do"+name, taken); taken(name); {
		name += "_"
	}
	back, ok := wireOf(name)
	return name, !ok || back != wire
}

// PrivateName returns a name for a function that clients cannot call.
func PrivateName(name string, taken func(string) bool) string {
	n := 0
	for n < len(name) && upper(name[n]) {
		n++
	}
	if n > 1 && n < len(name) && name[n] != '_' {
		n-- // IDOf is idOf
	}
	used := func(name string) bool { return builtinIndex[name] || taken(name) }
	private := strings.ToLower(name[:n]) + name[n:]
	for private = either(private, "do"+name, used); used(private); {
		private += "_"
	}
	return private
}

func either(name, second string, taken func(string) bool) string {
	if taken(name) {
		return second
	}
	return name
}

// NamedDirective adds name= to the directive of a method.
func NamedDirective(text, name string) string {
	m := namedForm.FindStringSubmatch(strings.TrimPrefix(text, prefix))
	if m == nil {
		return text
	}
	return prefix + m[1] + " name=" + name + m[2]
}

var namedForm = regexp.MustCompile(`^(method(?: (?:call|create) [A-Za-z,]+)?|readonly|create)(?: name=[^ ]*)?( .*)?$`)

// Occupied returns a test for names that a function of the text cannot take. It
// leaves out the names of fields and methods, which stand behind a dot, and the
// built-in words for fields, such as Fee in InnerField(0, Fee). The text can be
// a part of a source.
func Occupied(text []byte) func(string) bool {
	names := identifiers(text)
	return func(name string) bool { return names[name] || reserved(name) }
}

func identifiers(text []byte) map[string]bool {
	type part struct {
		tok  token.Token
		name string
	}
	var all []part
	var s scanner.Scanner
	files := token.NewFileSet()
	s.Init(files.AddFile("", -1, len(text)), text, func(token.Position, string) {}, 0)
	for {
		_, tok, name := s.Scan()
		if tok == token.EOF {
			break
		}
		all = append(all, part{tok, name})
	}
	at := func(i int) part {
		if i < 0 || i >= len(all) {
			return part{tok: token.SEMICOLON}
		}
		return all[i]
	}
	names := map[string]bool{}
	var open []token.Token // the word in front of each brace
	last := token.ILLEGAL
	for i, p := range all {
		switch p.tok {
		case token.STRUCT, token.INTERFACE:
			last = p.tok
		case token.LBRACE:
			open, last = append(open, last), token.ILLEGAL
		case token.RBRACE:
			open = open[:max(len(open)-1, 0)]
		case token.IDENT:
			before, after := at(i-1).tok, at(i+1).tok
			begins := before == token.LBRACE || before == token.SEMICOLON
			inside := token.ILLEGAL
			if len(open) > 0 {
				inside = open[len(open)-1]
			}
			switch {
			case before == token.PERIOD, after == token.COLON,
				inside == token.STRUCT && (begins || before == token.COMMA),
				inside == token.INTERFACE && begins && after == token.LPAREN,
				before == token.RPAREN && after == token.LPAREN,
				(before == token.LPAREN || before == token.COMMA) && (after == token.RPAREN || after == token.COMMA) && fieldWords[p.name]:
			default:
				names[p.name] = true
			}
		}
	}
	return names
}

// fieldWords are the names of all fields that a call can take.
var fieldWords = func() map[string]bool {
	words := map[string]bool{}
	for _, op := range avm.Ops {
		for name := range op.Types {
			words[name] = true
		}
	}
	return words
}()

// occupied tells which names a function of the contract cannot get.
func (u *unit) occupied(name string) bool {
	if u.names == nil {
		u.names = identifiers(u.sources[0].Text)
	}
	return u.names[name] || reserved(name)
}

// capital checks the first letter of a function of the contract.
func (u *unit) capital(d *ast.FuncDecl) {
	if u.home(d.Pos()).Package != "" {
		return
	}
	name, marks := d.Name.Name, u.marks[d]
	switch {
	case len(marks) == 0 && d.Name.IsExported():
		add := "or put //tealgo:method in front of it"
		if u.signs {
			add = "only the function with //tealgo:sign has a capital letter"
		}
		u.report(d.Name.Pos(), "E_NAME", "%s has a capital letter, but clients cannot call it: name it %s, %s", name, PrivateName(name, u.occupied), add)
	case len(marks) > 0 && !d.Name.IsExported():
		mark := marks[0]
		if mark.kind != "method" || mark.name != "" {
			better, _ := SourceName(name, u.occupied)
			u.report(d.Name.Pos(), "E_NAME", "a function with a directive has a capital letter: name it %s", better)
			return
		}
		better, needs := SourceName(name, u.occupied)
		hint := ", which clients still call " + name
		if needs {
			hint = " and write " + NamedDirective(mark.at.Text, name) + ", so that clients still call it " + name
		}
		u.report(d.Name.Pos(), "E_NAME", "a function with a directive has a capital letter: name it %s%s", better, hint)
	}
}

// apart says how an entry gives way to a declaration that has its name, such as
// the event Transfer of a method transfer.
func (u *unit) apart(id *ast.Ident) string {
	if u.home(id.Pos()).Package != "" {
		return ""
	}
	for _, d := range u.decls {
		f, ok := d.(*ast.FuncDecl)
		if !ok || f.Recv != nil || f.Name.Name != id.Name || len(u.marks[f]) == 0 {
			continue
		}
		name, _ := SourceName(id.Name, u.occupied)
		mark := u.marks[f][0]
		if mark.kind != "method" {
			return ". Name the function " + name + ", or any other name with a capital letter"
		}
		return ". Name the method " + name + ", or any other name with a capital letter, and write " +
			NamedDirective(mark.at.Text, u.wireName(id.Name, mark)) + ", so that clients call it " + u.wireName(id.Name, mark)
	}
	return ""
}

// mixed tells whether the contract has the form of the preview, although its
// directive names no version: a function with a directive and a small letter,
// and a field that is called.
func (u *unit) mixed() bool {
	if u.file == nil {
		return false
	}
	small, called := false, false
	for _, d := range u.file.Decls {
		f, ok := d.(*ast.FuncDecl)
		small = small || ok && f.Recv == nil && len(u.marks[f]) > 0 && !f.Name.IsExported()
	}
	ast.Inspect(u.file, func(n ast.Node) bool {
		if e, ok := n.(*ast.CallExpr); ok && !called {
			space, name := "", ""
			switch f := e.Fun.(type) {
			case *ast.Ident:
				if u.funcs[u.sym(f)] == nil {
					name = f.Name
				}
			case *ast.SelectorExpr:
				if id, ok := f.X.(*ast.Ident); ok && (contextual(id.Name) || id.Name == "avm") {
					space, name = strings.TrimPrefix(id.Name, "avm"), f.Sel.Name
				}
			}
			called = name != "" && FieldForm(space, name) != "" || space == "" && (name == "Global" || name == "Field" || name == "Element")
		}
		return !called
	})
	return small && called
}

// wireName returns the name of a method for clients.
func (u *unit) wireName(name string, mark directive) string {
	if mark.name != "" {
		return mark.name
	}
	wire, ok := wireOf(name)
	if !ok && upper(name[0]) {
		form := prefix + "method name=" + name
		if mark.at.Text != "" {
			form = NamedDirective(mark.at.Text, name)
		}
		u.fail(mark.at.Pos(), "E_ABI", "two capitals at the start of %s do not tell what clients call it: write %s, or another name behind name=", name, form)
	}
	return wire
}

var remoteForm = regexp.MustCompile(`^//tealgo:method name=([^ ]+)$`)

// remoteName reads the directive of a method in an interface, if it has one,
// and checks the first letter.
func (u *unit) remoteName(m *ast.Field) directive {
	id := m.Names[0]
	d := directive{at: &ast.Comment{Slash: id.Pos()}}
	if m.Doc != nil {
		for _, c := range m.Doc.List {
			if !strings.HasPrefix(c.Text, prefix) {
				continue
			}
			form := remoteForm.FindStringSubmatch(c.Text)
			if form == nil || d.name != "" || !methodName(form[1]) {
				u.fail(c.Pos(), "E_DIRECTIVE", "a method of an interface has at most one directive, //tealgo:method name=NAME")
			}
			d.name = form[1]
		}
	}
	if id.IsExported() {
		return d
	}
	name, needs := SourceName(id.Name, func(string) bool { return false })
	hint := ""
	if needs && d.name == "" {
		hint = " with //tealgo:method name=" + id.Name + " on the line before"
	}
	u.fail(id.Pos(), "E_NAME", "a method of an interface has a capital letter: name it %s%s", name, hint)
	return d
}

// appFields maps the members of app to the fields that they read.
var appFields = map[string]string{"Address": "CurrentApplicationAddress", "Creator": "CreatorAddress", "ID": "CurrentApplicationID",
	"CallerID": "CallerApplicationID", "CallerAddress": "CallerApplicationAddress"}

// fieldForms maps names that other languages and earlier texts call to the
// field that has the value.
var fieldForms = map[string]string{"Sender": "txn.Sender", "GroupIndex": "txn.GroupIndex", "ArgCount": "txn.NumAppArgs", "Arg": "txn.ApplicationArgs[i]",
	"TxnApplicationID": "txn.ApplicationID", "OnCompletion": "txn.OnCompletion", "Creator": "app.Creator", "AppAddress": "app.Address", "AppID": "app.ID",
	"CallerAppID": "app.CallerID", "Now": "global.LatestTimestamp", "Round": "global.Round", "GroupSize": "global.GroupSize", "Budget": "global.OpcodeBudget",
	"Global": "global.MinTxnFee", "Field": "payment.Amount", "Element": "payment.ApplicationArgs[i]"}

// contextual tells whether a name is one of those with fields.
func contextual(space string) bool { return space == "txn" || space == "global" || space == "app" }

// fields lists the fields behind txn, global or app.
func fields(space string) []string {
	var names []string
	switch space {
	case "app":
		names = slices.Collect(maps.Keys(appFields))
	case "global":
		for name := range avm.Ops["global"].Types {
			if elsewhere(name) == "" {
				names = append(names, name)
			}
		}
	case "txn":
		for _, op := range []string{"txn", "txnas"} {
			for name := range avm.Ops[op].Types {
				if avm.Ops[op].Allows(avm.SignatureMode, []string{name}) {
					names = append(names, name)
				}
			}
		}
	}
	slices.Sort(names)
	return names
}

// elsewhere names the form of a field of the operation global that has another.
func elsewhere(field string) string {
	if field == "ZeroAddress" {
		return "Zero()"
	}
	for name, of := range appFields {
		if of == field {
			return "app." + name
		}
	}
	return ""
}

// Fields returns the fields behind txn, global or app with their types. An
// array has [] in front. It is empty for any other name.
func Fields(space string) map[string]string {
	all := map[string]string{}
	for _, name := range fields(space) {
		field := name
		switch {
		case space == "app":
			all[name] = string(fieldType(avm.Ops["global"].Types[appFields[name]]))
		case space == "global":
			all[name] = string(fieldType(avm.Ops["global"].Types[field]))
		case avm.Ops["txnas"].Types[name] != "":
			all[name] = "[]" + string(fieldType(avm.Ops["txnas"].Types[field]))
		default:
			all[name] = string(fieldType(avm.Ops["txn"].Types[field]))
		}
	}
	return all
}

// FieldForm returns the form of a field that the preview read with a call:
// space is txn, global or app, or empty for a built-in with a short name. An
// array comes without its index. It is empty if there is no such field.
func FieldForm(space, name string) string {
	switch space + "." + name {
	case "txn.Arg":
		return "txn.ApplicationArgs"
	case "txn.ArgCount":
		return "txn.NumAppArgs"
	}
	if space == "" {
		return strings.TrimSuffix(fieldForms[name], "[i]")
	}
	if form := elsewhere(name); space == "global" && form != "" {
		return form
	}
	if slices.Contains(fields(space), name) {
		return space + "." + name
	}
	return ""
}

// context reads a field behind global or app.
func (b *body) context(space string, name *ast.Ident) *ir.Value {
	field := name.Name
	if space == "app" {
		field = appFields[field]
	} else if elsewhere(field) != "" {
		field = ""
	}
	kind := avm.Ops["global"].Types[field]
	if kind == "" {
		b.fail(name.Pos(), "E_NAME", "%s has no field %s%s", space, name.Name, b.nearest(space, name.Name))
	}
	return b.op("global", []ir.Type{fieldType(kind)}, []string{field})[0]
}

// own checks the name of a field of the current transaction.
func (b *body) own(name *ast.Ident) {
	single, list := avm.Ops["txn"], avm.Ops["txnas"]
	op := single
	if single.Types[name.Name] == "" {
		op = list
	}
	switch {
	case op.Types[name.Name] == "":
		b.fail(name.Pos(), "E_NAME", "txn has no field %s%s", name.Name, b.nearest("txn", name.Name))
	case !b.signs && !op.Allows(avm.SignatureMode, []string{name.Name}):
		b.fail(name.Pos(), "E_TYPE", "%s is an effect, and those of a transaction can be read only after it, as in Group(i).%s", name.Name, name.Name)
	}
}

// uncallable refuses the call of a field.
func (b *body) uncallable(e *ast.CallExpr, space string, name *ast.Ident) {
	form := FieldForm(space, name.Name)
	if form == "" {
		b.fail(name.Pos(), "E_NAME", "%s has no field %s%s", space, name.Name, b.nearest(space, name.Name))
	}
	b.fail(name.Pos(), "E_NAME", "%s has fields and no functions: write %s", space, b.indexed(form, e.Args))
}

// indexed adds the index of an array field to its form.
func (b *body) indexed(form string, args []ast.Expr) string {
	if !strings.HasPrefix(form, "txn.") || avm.Ops["txnas"].Types[form[len("txn."):]] == "" {
		return form
	}
	if len(args) == 1 {
		return form + "[" + b.quote(args[0]) + "]"
	}
	return form + "[i]"
}

// quote returns the text of an expression.
func (u *unit) quote(e ast.Expr) string {
	s := u.home(e.Pos())
	return string(s.Text[int(e.Pos())-1-s.Start : int(e.End())-1-s.Start])
}

// retired refuses a built-in that a field has replaced.
func (b *body) retired(e *ast.CallExpr, name string) {
	form := b.indexed(FieldForm("", name), e.Args)
	args := e.Args
	field := func(i int) string {
		if id, ok := args[i].(*ast.Ident); ok {
			return id.Name
		}
		return ""
	}
	switch {
	case name == "Global" && len(args) == 1 && FieldForm("global", field(0)) != "":
		form = FieldForm("global", field(0))
	case (name == "Field" && len(args) == 2 || name == "Element" && len(args) == 3) && field(1) != "":
		form = b.quote(args[0]) + "." + field(1)
		if name == "Element" {
			form += "[" + b.quote(args[2]) + "]"
		}
	case name == "Global" || name == "Field" || name == "Element":
		form = "the field itself, as in " + fieldForms[name]
	}
	b.fail(e.Fun.Pos(), "E_NAME", "%s is no function: write %s", name, form)
}

// nearest is the hint for a field that txn, global or app does not have.
func (u *unit) nearest(space, name string) string {
	if form := FieldForm(space, name); form != "" {
		if strings.HasPrefix(form, "txn.") && avm.Ops["txnas"].Types[form[len("txn."):]] != "" {
			form += "[i]"
		}
		return ": write " + form
	}
	if space == "app" && (name == "Balance" || name == "MinBalance") {
		return ": write " + name + "(app.Address)"
	}
	if form := fieldForms[name]; form != "" && FieldForm(space, name) == "" {
		return ": write " + form
	}
	for _, other := range []string{"txn", "global", "app"} {
		if form := FieldForm(other, name); other != space && form != "" {
			return ": write " + form
		}
	}
	return hint(strings.Replace(among(name, fields(space)), "it has", space+" has", 1))
}
