// Package fix rewrites sources of the TealGo preview, which name version=2 in
// their directive, and those with a form from before the release, to TealGo 0.9.
// It works on the tokens of a text, so that it can also rewrite a part of a
// source and keeps comments and layout.
package fix

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/scanner"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/front"
)

// Options choose what File rewrites.
type Options struct {
	// Strings also takes the strings of an ordinary Go file that have no
	// directive of their own, such as parts of a source in a test.
	Strings bool
	// Declared are names of the other files of a package.
	Declared map[string]bool
}

// File rewrites a source of the preview, the sources in the strings of an
// ordinary Go file, the blocks of Go code in a Markdown file, or the parts of
// sources in the cells of a table. A Go file can end in .go.txt. A text with
// nothing to do comes back as it is.
func File(name string, text []byte, options Options) ([]byte, error) {
	switch filepath.Ext(strings.TrimSuffix(name, ".txt")) {
	case ".md":
		return markdown(text, options)
	case ".csv":
		return table(text)
	case ".go":
		if versionOf(header(text)) != "" {
			return Source(text, options.Declared)
		}
		return goStrings(text, options)
	}
	return nil, errors.New("no Go file, Markdown file or table (.csv)")
}

// header is what stands before the package clause.
func header(text []byte) []byte {
	if at := regexp.MustCompile(`(?m)^package `).FindIndex(text); at != nil {
		return text[:at[0]]
	}
	return nil
}

var directive = regexp.MustCompile(`(?m)^[ \t]*//tealgo:(app|lsig|package)( version=[0-9]+)?\b`)

// versionOf returns the kind and version that the first directive of a text
// names, as in "app version=2", or "".
func versionOf(text []byte) string {
	m := directive.FindSubmatch(text)
	if m == nil {
		return ""
	}
	return string(m[1]) + string(m[2])
}

// refused is the error for a text of any other version than 2.
func refused(version string) error {
	switch _, n, named := strings.Cut(version, " version="); {
	case !named || n == "2":
		return nil
	case n == "1":
		return errors.New("version=1 is a language before TealGo " + front.Language + ", and nothing rewrites it: write the text in the forms of today")
	default:
		return fmt.Errorf("version=%s is not known: a file of TealGo %s names no version, and one of the preview names version=2", n, front.Language)
	}
}

// Source rewrites one complete source. One that names no version changes only if
// it still has a part of the old form, and keeps the names that have a capital
// letter already. Names that other files of its package declare are not built in.
func Source(text []byte, declared map[string]bool) ([]byte, error) {
	version := versionOf(text)
	if err := refused(version); version == "" || err != nil {
		return text, err
	}
	kind, preview := strings.CutSuffix(version, " version=2")
	list, old := edits(text, kind, preview, declared)
	if !preview && !old {
		return text, nil
	}
	out := apply(text, list)
	if _, err := parser.ParseFile(token.NewFileSet(), "", text, parser.SkipObjectResolution); err != nil {
		return out, nil // a build will tell
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "", out, parser.SkipObjectResolution); err != nil {
		return nil, fmt.Errorf("the result would be no Go source: %w", err)
	}
	return tidy(text, out), nil
}

// tidy formats the result if the text was formatted.
func tidy(before, after []byte) []byte {
	if was, err := format.Source(before); err == nil && bytes.Equal(was, before) {
		if now, err := format.Source(after); err == nil {
			return now
		}
	}
	return after
}

type edit struct {
	from, to int
	text     string
}

func apply(text []byte, list []edit) []byte {
	slices.SortStableFunc(list, func(a, b edit) int { return a.from - b.from })
	var out []byte
	at := 0
	for _, e := range list {
		if e.from < at {
			continue
		}
		out = append(append(out, text[at:e.from]...), e.text...)
		at = e.to
	}
	return append(out, text[at:]...)
}

type lexeme struct {
	tok      token.Token
	from, to int
	text     string
}

// scan lists the tokens. A line that ends a statement ends with a semicolon.
func scan(text []byte) (list []lexeme) {
	file := token.NewFileSet().AddFile("", -1, len(text))
	var s scanner.Scanner
	s.Init(file, text, func(token.Position, string) {}, scanner.ScanComments)
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			return list
		}
		if lit == "" {
			lit = tok.String()
		}
		if tok == token.SEMICOLON && lit != ";" {
			lit = "" // one at the end of a line, with a comment before it
		}
		from := file.Offset(pos)
		list = append(list, lexeme{tok, from, min(from+len(lit), len(text)), lit})
	}
}

type rewriter struct {
	text     []byte
	all      []lexeme // without comments
	comments []lexeme
	list     []edit
	declared map[string]bool   // functions and types that hide a built-in
	remotes  map[string]bool   // interfaces of the text
	renamed  map[string]string // functions of the text
	taken    func(string) bool
	kind     string // app, lsig, package or empty for a part
	preview  bool   // the text names version=2
	old      bool   // the text has a name or a field of the preview
}

// edits finds what to change in a text and tells whether there is any code of
// the old form. A part of a source has no kind.
func edits(text []byte, kind string, preview bool, declared map[string]bool) (list []edit, old bool) {
	r := &rewriter{text: text, kind: kind, preview: preview, declared: map[string]bool{}, remotes: map[string]bool{}, renamed: map[string]string{}}
	for name := range declared {
		r.declared[name] = true
	}
	for _, t := range scan(text) {
		if t.tok == token.COMMENT {
			r.comments = append(r.comments, t)
		} else {
			r.all = append(r.all, t)
		}
	}
	occupied := front.Occupied(text)
	r.taken = func(name string) bool {
		for _, to := range r.renamed {
			if to == name {
				return true
			}
		}
		return occupied(name)
	}
	for i, t := range r.all {
		if t.tok == token.IDENT && (r.at(i-1).tok == token.FUNC || r.at(i-1).tok == token.TYPE) {
			r.declared[t.text] = true
			r.remotes[t.text] = r.at(i+1).tok == token.INTERFACE
		}
	}
	if m := regexp.MustCompile(`(?m)^[ \t]*//tealgo:(app|lsig|package)( version=2)\b`).FindSubmatchIndex(text); m != nil {
		r.change(m[4], m[5], "")
	}
	r.functions()
	r.interfaces()
	guard := r.guarded()
	for i := range r.all {
		r.members(i, guard)
		r.calls(i)
		r.fields(i)
		r.loops(i)
		r.templates(i)
	}
	r.complements()
	r.words()
	return r.list, r.old
}

// complements writes ^uint64(1) for ^1, which was one of a uint64 in the
// functions of the preview. A constant declaration had the meaning of today.
func (r *rewriter) complements() {
	for i := 0; r.preview && i < len(r.all); i++ {
		switch t := r.all[i]; t.tok {
		case token.CONST:
			if r.at(i+1).tok == token.LPAREN {
				i = max(i, r.closing(i+1))
			}
			for i < len(r.all) && r.all[i].tok != token.SEMICOLON {
				i++
			}
		case token.XOR:
			switch r.at(i - 1).tok {
			case token.IDENT, token.INT, token.CHAR, token.RPAREN, token.RBRACK:
				continue // between two values
			}
			if n := r.at(i + 1); n.tok == token.INT || n.tok == token.CHAR {
				r.change(n.from, n.to, "uint64("+n.text+")")
			}
		}
	}
}

func (r *rewriter) change(from, to int, text string) {
	if string(r.text[from:to]) != text {
		r.list = append(r.list, edit{from, to, text})
	}
}

func (r *rewriter) at(i int) lexeme {
	if i < 0 || i >= len(r.all) {
		return lexeme{tok: token.SEMICOLON, from: len(r.text), to: len(r.text)}
	}
	return r.all[i]
}

// closing returns the place of the bracket that belongs to the one at i.
func (r *rewriter) closing(i int) int {
	depth := 0
	for ; i < len(r.all); i++ {
		switch r.all[i].tok {
		case token.LPAREN, token.LBRACK, token.LBRACE:
			depth++
		case token.RPAREN, token.RBRACK, token.RBRACE:
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// opening is closing in the other direction.
func (r *rewriter) opening(i int) int {
	depth := 0
	for ; i >= 0; i-- {
		switch r.all[i].tok {
		case token.RPAREN, token.RBRACK, token.RBRACE:
			depth++
		case token.LPAREN, token.LBRACK, token.LBRACE:
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

var routed = regexp.MustCompile(`^//tealgo:(method|readonly|create|bare|clear|sign|router|wire| _ )`)
var methods = regexp.MustCompile(`^//tealgo:(method|readonly|create)\b`)

// doc returns the comments between a token and the one before it, without one
// that ends the line of that.
func (r *rewriter) doc(i int) (list []lexeme) {
	before := i - 1
	for before >= 0 && (r.all[before].tok == token.SEMICOLON && r.all[before].text == "" || r.all[before].text == "_") {
		before-- // the end of a line, or what goStrings does not know
	}
	after := 0
	if before >= 0 {
		after = r.all[before].to
	}
	first, _ := slices.BinarySearchFunc(r.comments, after, func(c lexeme, at int) int { return c.from - at })
	for _, c := range r.comments[first:] {
		if c.from >= r.all[i].from {
			break
		}
		if before >= 0 && !strings.HasPrefix(c.text, "//tealgo:") && !bytes.Contains(r.text[after:c.from], []byte("\n")) {
			continue
		}
		list = append(list, c)
	}
	return list
}

func exported(name string) bool { return token.IsExported(name) }

// functions renames the entry points and, in a contract, the other functions
// with a capital letter.
func (r *rewriter) functions() {
	type entry struct{ at, name int }
	var open []entry // closed ones first, so that no new name takes theirs
	for i, t := range r.all {
		if t.tok != token.FUNC || r.at(i+1).tok != token.IDENT {
			continue
		}
		name := r.all[i+1]
		var marks []lexeme
		for _, c := range r.doc(i) {
			if routed.MatchString(c.text) {
				marks = append(marks, c)
			}
		}
		if len(marks) == 0 {
			if (r.kind == "app" || r.kind == "lsig") && exported(name.text) {
				open = append(open, entry{i, i + 1})
			}
			continue
		}
		method := methods.MatchString(marks[0].text)
		given := method && strings.Contains(marks[0].text, " name=")
		to, needs := name.text, false
		if !exported(name.text) {
			r.old = true
			to, needs = front.SourceName(name.text, func(to string) bool {
				return to != r.renamed[name.text] && r.taken(to) // a part of a document can have one twice
			})
		} else if r.preview {
			needs = true // the preview gave clients the capital letter
			if back, again := front.SourceName(name.text, func(string) bool { return false }); again {
				to = back
			}
		}
		r.renamed[name.text] = to
		if needs && method && !given {
			for _, m := range marks {
				r.change(m.from, m.to, front.NamedDirective(strings.TrimRight(m.text, "\r"), name.text))
			}
		}
	}
	for _, e := range open {
		name := r.all[e.name].text
		r.renamed[name] = front.PrivateName(name, r.taken)
	}
	for i, t := range r.all {
		to, ok := r.renamed[t.text]
		if !ok || t.tok != token.IDENT || r.at(i-1).tok == token.PERIOD {
			continue
		}
		called := r.at(i+1).tok == token.LPAREN || r.at(i+1).tok == token.LBRACK
		named := r.at(i-1).tok == token.LPAREN && r.at(i-2).text == "Selector" && r.at(i+1).tok == token.RPAREN
		if r.at(i-1).tok == token.FUNC || named || called && r.at(i-1).tok != token.RPAREN {
			r.change(t.from, t.to, to)
		}
	}
}

// interfaces renames the methods of the interfaces for typed calls.
func (r *rewriter) interfaces() {
	for i, t := range r.all {
		if t.tok != token.INTERFACE || r.at(i+1).tok != token.LBRACE {
			continue
		}
		end := r.closing(i + 1)
		if end < 0 {
			end = len(r.all)
		}
		for k := i + 2; k < end; k++ {
			if x := r.all[k].tok; x == token.LPAREN || x == token.LBRACK || x == token.LBRACE {
				if k = r.closing(k); k < 0 {
					return
				}
				continue
			}
			name := r.all[k]
			if before := r.at(k - 1).tok; name.tok != token.IDENT || r.at(k+1).tok != token.LPAREN || before != token.LBRACE && before != token.SEMICOLON {
				continue
			}
			to, needs := front.SourceName(name.text, nothing)
			doc := r.doc(k)
			if exported(name.text) && !r.preview {
				needs = false
			}
			r.old = r.old || !exported(name.text)
			if slices.ContainsFunc(doc, func(c lexeme) bool { return methods.MatchString(c.text) }) {
				needs = false
			}
			for _, c := range doc { // a comment starts with the name
				r.leading(c, name.text, to)
			}
			if needs {
				start := bytes.LastIndexByte(r.text[:name.from], '\n') + 1
				indent, line := string(r.text[start:name.from]), "//tealgo:method name="+name.text+"\n"
				if strings.TrimSpace(indent) != "" {
					indent, line = "", "\n"+line
				}
				to = line + indent + to
			}
			r.change(name.from, name.to, to)
		}
	}
}

func nothing(string) bool { return false }

// calls renames the method of a typed call and of Selector(Vault.deposit).
func (r *rewriter) calls(i int) {
	name := r.all[i]
	if name.tok != token.IDENT || r.at(i-1).tok != token.PERIOD {
		return
	}
	to, _ := front.SourceName(name.text, nothing)
	if r.at(i-2).tok == token.IDENT && r.at(i+1).tok == token.RPAREN {
		k := i - 3
		if r.at(k).tok == token.PERIOD {
			k -= 2
		}
		if r.at(k).tok == token.LPAREN && (r.at(k-1).text == "Selector") {
			r.change(name.from, name.to, to)
		}
		return
	}
	if r.at(i-2).tok != token.RBRACE || r.at(i+1).tok != token.LPAREN {
		return
	}
	from := r.opening(i - 2)
	if from < 1 || r.all[from-1].tok != token.IDENT {
		return
	}
	keys := map[string]bool{}
	for k := from + 1; k < i-2; k++ {
		if x := r.all[k].tok; x == token.LPAREN || x == token.LBRACK || x == token.LBRACE {
			if k = r.closing(k); k < 0 {
				return
			}
			continue
		}
		if r.all[k].tok == token.IDENT && r.at(k+1).tok == token.COLON {
			keys[r.all[k].text] = true
		}
	}
	if r.remotes[r.all[from-1].text] || keys["ApplicationID"] || keys["Program"] || keys["Fee"] && keys["ApprovalProgram"] {
		r.change(name.from, name.to, to)
	}
}

// fields replaces the calls that read a field.
func (r *rewriter) fields(i int) {
	t := r.all[i]
	if t.tok != token.IDENT {
		return
	}
	space, name, open, form := "", t.text, i+1, ""
	switch before := r.at(i - 1).tok; {
	case before == token.PERIOD && r.at(i-2).text == "avm" && r.at(i-3).tok != token.PERIOD:
		t.from = r.at(i - 2).from
	case before == token.PERIOD, before == token.FUNC, before == token.RPAREN && r.at(i-1).to != t.from && r.at(i+1).tok == token.LPAREN && r.isMethod(i):
		return
	case r.at(i+1).tok == token.PERIOD && (t.text == "txn" || t.text == "global" || t.text == "app"):
		space, name, open = t.text, r.at(i+2).text, i+3
	case r.declared[t.text]:
		return
	}
	if r.at(open).tok != token.LPAREN {
		return
	}
	end := r.closing(open)
	if form = front.FieldForm(space, name); form == "" || end < 0 {
		return
	}
	r.old = true
	last := end - 1 // of the arguments, without a comma behind them
	for last > open && (r.all[last].tok == token.COMMA || r.all[last].tok == token.SEMICOLON) {
		last--
	}
	var commas []int
	for k := open + 1; k <= last; k++ {
		switch r.all[k].tok {
		case token.LPAREN, token.LBRACK, token.LBRACE:
			k = r.closing(k)
		case token.COMMA:
			commas = append(commas, k)
		}
	}
	args := len(commas) + 1
	if last == open {
		args = 0
	}
	single := func(from, to int) bool { return from == to && r.all[from].tok == token.IDENT }
	switch {
	case space == "" && name == "Global":
		if args != 1 || !single(open+1, last) {
			return
		}
		if form = front.FieldForm("global", r.all[last].text); form != "" {
			r.change(t.from, r.all[end].to, form)
		}
	case space == "" && name == "Field":
		if args != 2 || !single(commas[0]+1, last) {
			return
		}
		r.change(t.from, r.all[open+1].from, "")
		r.change(r.all[commas[0]-1].to, r.all[end].to, "."+r.all[last].text)
	case space == "" && name == "Element":
		if args != 3 || !single(commas[0]+1, commas[1]-1) {
			return
		}
		r.change(t.from, r.all[open+1].from, "")
		r.change(r.all[commas[0]-1].to, r.all[commas[1]+1].from, "."+r.all[commas[0]+1].text+"[")
		r.change(r.all[last].to, r.all[end].to, "]")
	case form == "txn.ApplicationArgs":
		if args != 1 {
			return
		}
		r.change(t.from, r.all[open+1].from, form+"[")
		r.change(r.all[last].to, r.all[end].to, "]")
	case args == 0:
		r.change(t.from, r.all[end].to, form)
	}
}

// loops rewrites for _ := range x, which declares nothing.
func (r *rewriter) loops(i int) {
	if r.all[i].tok == token.RANGE && r.at(i-1).tok == token.DEFINE && r.at(i-2).text == "_" && r.at(i-3).tok == token.FOR {
		r.old = true
		r.change(r.all[i-2].from, r.all[i].from, "")
	}
}

// templates moves the type of a template to its call: const fee uint64 =
// Template("FEE") of TealGo before 0.9 is const fee = Template[uint64]("FEE").
func (r *rewriter) templates(i int) {
	if r.all[i].tok != token.CONST {
		return
	}
	from, end := i+1, len(r.all)
	if r.at(from).tok == token.LPAREN {
		if last := r.closing(from); last > 0 {
			end = last
		}
		from++
	}
	for from < end {
		to := from // the end of this line of the group
		for to < end && r.all[to].tok != token.SEMICOLON {
			switch r.all[to].tok {
			case token.LPAREN, token.LBRACK, token.LBRACE:
				if to = r.closing(to); to < 0 {
					return
				}
			}
			to++
		}
		r.template(from, to)
		if from = to + 1; r.at(i+1).tok != token.LPAREN {
			return
		}
	}
}

// template rewrites one line if it has a type and each of its values is a
// template.
func (r *rewriter) template(from, to int) {
	kind := from + 1 // where the type starts, behind the names
	for r.at(kind).tok == token.COMMA {
		kind += 2
	}
	equals := kind
	for equals < to && r.all[equals].tok != token.ASSIGN {
		equals++
	}
	if equals == kind || equals >= to {
		return
	}
	var calls []int // the places of the brackets
	for k := equals + 1; k < to; k++ {
		if r.at(k).text == "avm" && r.at(k+1).tok == token.PERIOD {
			k += 2
		}
		if r.at(k).text != "Template" || r.at(k+1).tok != token.LPAREN || r.at(k+2).tok != token.STRING || r.at(k+3).tok != token.RPAREN {
			return
		}
		calls = append(calls, k+1)
		if k += 4; k < to && r.all[k].tok != token.COMMA {
			return
		}
	}
	of := string(r.text[r.all[kind].from:r.all[equals-1].to])
	r.old = true
	r.change(r.all[kind].from, r.all[equals].from, "")
	for _, k := range calls {
		r.change(r.all[k].from, r.all[k].from, "["+of+"]")
	}
}

// isMethod tells whether an identifier is the name in func (p T) Name().
func (r *rewriter) isMethod(i int) bool {
	from := r.opening(i - 1)
	return from > 0 && r.all[from-1].tok == token.FUNC
}

// leading renames the first word of a comment.
func (r *rewriter) leading(c lexeme, from, to string) {
	at := len(c.text) - len(strings.TrimLeft(c.text, "/* \t"))
	rest := c.text[at:]
	if strings.HasPrefix(rest, from) && !inName(rest[len(from):]) && !strings.HasPrefix(c.text, "//tealgo:") {
		r.change(c.from+at, c.from+at+len(from), to)
	}
}

func inName(s string) bool {
	return s != "" && (s[0] == '_' || s[0] >= '0' && s[0] <= '9' || s[0]|0x20 >= 'a' && s[0]|0x20 <= 'z')
}

var word = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// words follows the new names and forms in comments. A name that is also a word
// of English counts only at the start of the comment of its function, before a
// parenthesis or in quotes.
func (r *rewriter) words() {
	for i, t := range r.all {
		if t.tok != token.FUNC || r.at(i+1).tok != token.IDENT {
			continue
		}
		if to, ok := r.renamed[r.all[i+1].text]; ok {
			if doc := r.doc(i); len(doc) > 0 {
				first := 0
				for k := len(doc) - 1; k > 0 && bytes.Count(r.text[doc[k-1].to:doc[k].from], []byte("\n")) == 1; k-- {
					first = k - 1
				}
				if len(doc) == 1 || first < len(doc) {
					r.leading(doc[first], r.all[i+1].text, to)
				}
			}
		}
	}
	for _, c := range r.comments {
		if strings.HasPrefix(c.text, "//tealgo:") {
			continue
		}
		for _, m := range word.FindAllStringIndex(c.text, -1) {
			name := c.text[m[0]:m[1]]
			to, ok := r.renamed[name]
			if ok && front.IsName(c.text, m[0], m[1]) {
				r.change(c.from+m[0], c.from+m[1], to)
			}
		}
		for _, e := range prose(c.text) {
			r.change(c.from+e.from, c.from+e.to, e.text)
		}
	}
}

var spoken = regexp.MustCompile(`\b(txn|global|app)\.([A-Z][A-Za-z]*)\(([^()]*)\)|\bGlobal\(([A-Z][A-Za-z]*)\)`)

var versioned = regexp.MustCompile(`//tealgo:(?:app|lsig|package)( version=2)\b`)

// prose finds the forms of fields and the directives in a text that is no code.
func prose(text string) (list []edit) {
	for _, m := range versioned.FindAllStringSubmatchIndex(text, -1) {
		list = append(list, edit{m[2], m[3], ""})
	}
	for _, m := range spoken.FindAllStringSubmatchIndex(text, -1) {
		if m[2] < 0 {
			if form := front.FieldForm("global", text[m[8]:m[9]]); form != "" {
				list = append(list, edit{m[0], m[1], form})
			}
			continue
		}
		form, argument := front.FieldForm(text[m[2]:m[3]], text[m[4]:m[5]]), text[m[6]:m[7]]
		switch {
		case form == "":
			continue
		case form == "txn.ApplicationArgs" && argument != "":
			form += "[" + argument + "]"
		case argument != "":
			continue
		}
		list = append(list, edit{m[0], m[1], form})
	}
	return list
}

// Declared returns the functions and types of another file of the same package.
func Declared(text, other []byte) map[string]bool {
	isPackage := func(text []byte) bool { return strings.HasPrefix(versionOf(header(text)), "package") }
	if !isPackage(text) || !isPackage(other) {
		return nil
	}
	names := map[string]bool{}
	file, err := parser.ParseFile(token.NewFileSet(), "", other, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	for _, d := range file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				names[d.Name.Name] = true
			}
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					names[s.Name.Name] = true
				case *ast.ValueSpec:
					for _, id := range s.Names {
						names[id.Name] = true
					}
				}
			}
		}
	}
	return names
}
