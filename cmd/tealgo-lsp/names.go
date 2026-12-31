package main

import (
	"cmp"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/docs"
	"github.com/owenrumney/go-lsp/lsp"
)

type intrinsic struct{ signature, effect string }

// property describes a field of txn, global or app for the reader.
func property(space, name string) string {
	kind := front.Fields(space)[name]
	if kind == "" {
		return ""
	}
	of := map[string]string{"txn": "this transaction", "global": "the network and the group", "app": "this application"}[space]
	return "**" + space + "." + name + "** " + kind + "\n\nA field of " + of + ". [Fields](" + site + "TealGo.md#fields)"
}

// intrinsics is the signature table of docs/INTRINSICS.md by name.
var intrinsics = func() map[string]intrinsic {
	_, table, _ := strings.Cut(docs.Intrinsics, "\n## Signatures\n")
	table, _, _ = strings.Cut(table, "\n## ")
	table = strings.ReplaceAll(table, "](TealGo.md", "]("+site+"TealGo.md")
	index := map[string]intrinsic{}
	for _, row := range regexp.MustCompile("(?m)^\\| `([^`]+)` \\| (.*) \\| (.*) \\|$").FindAllStringSubmatch(table, -1) {
		for _, name := range strings.Fields(row[1]) {
			index[name] = intrinsic{row[2], row[3]}
			if strings.Contains(row[1], " ") {
				index[name] = intrinsic{row[2], row[3] + "\n\nThis row covers `" + row[1] + "`."}
			}
		}
	}
	return index
}()

// notation explains the letters of the signatures.
var notation = func() string {
	_, text, _ := strings.Cut(docs.Intrinsics, "\n- U means ")
	text, _, _ = strings.Cut(text, ". ")
	return "U means " + text + "."
}()

// parse keeps what it can of a broken text. Go's own resolver connects each
// name to its declaration, which is right for TealGo too. The one place where a
// name can hide another one, an else if, has the rule of Go.
func parse(src string) (*token.File, *ast.File) {
	files := token.NewFileSet()
	file, _ := parser.ParseFile(files, "", src, parser.ParseComments|parser.AllErrors)
	if file == nil || !file.FileStart.IsValid() {
		return nil, nil
	}
	return files.File(file.FileStart), file
}

// symbol is a name in the source with either its declaration or its intrinsic.
type symbol struct {
	id      *ast.Ident
	decl    *ast.Object
	builtin string
	field   string // the description of a field of txn, global or app
	at      *token.File
	src     string
	span    lsp.Range
	uri     lsp.DocumentURI // of the declaration, like pos, at and src
	pos     lsp.Range
	also    []*symbol // other methods of this name, if the type of the receiver is not clear
}

func (h *handler) symbol(p lsp.TextDocumentPositionParams) *symbol {
	doc, ok := h.open.Get(p.TextDocument.URI)
	if !ok {
		return nil
	}
	offset, err := doc.OffsetAt(p.Position)
	at, file := parse(doc.Text())
	if err != nil || file == nil {
		return nil
	}
	var id *ast.Ident
	var around []ast.Node
	ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
		if x, ok := n.(*ast.Ident); ok && at.Offset(x.Pos()) <= offset && offset <= at.Offset(x.End()) {
			id, around = x, slices.Clone(stack)
		}
		return true
	})
	if id == nil {
		return nil
	}
	s := &symbol{id: id, at: at, src: doc.Text(), uri: doc.URI(), span: span(doc, at.Offset(id.Pos()), at.Offset(id.End()))}
	if key, ok := around[len(around)-1].(*ast.KeyValueExpr); ok && key.Key == id {
		return nil // a field, whatever else has the same name
	}
	if s.decl = id.Obj; s.decl != nil {
		if start := s.decl.Pos(); start.IsValid() {
			s.pos = span(doc, at.Offset(start), at.Offset(start)+len(id.Name))
			return s
		}
		return nil
	}
	w := h.around(doc)
	if s.find(w, file, around) || s.method(doc, w, file, around) {
		return s
	}
	if x, ok := around[len(around)-1].(*ast.SelectorExpr); ok && x.Sel == id {
		if space, ok := x.X.(*ast.Ident); ok {
			if s.field = property(space.Name, id.Name); s.field != "" {
				return s
			}
		}
	}
	if s.builtin = called(id, around); s.builtin == "" {
		return nil
	}
	return s
}

// called names the intrinsic whose call contains id as its function. Elsewhere
// the same name can be a field of a record or transaction.
func called(id *ast.Ident, around []ast.Node) string {
	name, callee, generic := id.Name, ast.Expr(id), false
	parent := func() ast.Node { return around[len(around)-1] }
	if x, ok := parent().(*ast.SelectorExpr); ok {
		space, ok := x.X.(*ast.Ident)
		if !ok || x.Sel != id {
			return ""
		}
		name, callee, around = front.Members(space.Name)[name], x, around[:len(around)-1]
	}
	if x, ok := parent().(*ast.IndexExpr); ok && x.X == callee {
		callee, generic, around = x, true, around[:len(around)-1]
	}
	x, ok := parent().(*ast.CallExpr)
	if !ok || x.Fun != callee || generic && name == "Global" { // a storage descriptor
		return ""
	}
	if _, ok := intrinsics[name]; !ok {
		return ""
	}
	return name
}

func (h *handler) Hover(_ context.Context, p *lsp.HoverParams) (*lsp.Hover, error) {
	s := h.symbol(p.TextDocumentPositionParams)
	if s == nil {
		return nil, nil
	}
	text := ""
	if s.field != "" {
		text = s.field
	} else if s.builtin != "" {
		x := intrinsics[s.builtin]
		text = "**" + s.builtin + "** " + x.signature + "\n\n" + x.effect + "\n\n" + notation +
			" [Built-ins](" + site + "INTRINSICS.md#signatures)"
	} else if text = s.declaration(); text == "" {
		return nil, nil
	}
	for _, other := range s.also {
		text += "\n\n" + other.declaration()
	}
	return &lsp.Hover{Contents: lsp.NewHoverContents(lsp.Markdown, text), Range: &s.span}, nil
}

// declaration quotes the source. The type of a local variable is not there.
func (s *symbol) declaration() string {
	var from, to token.Pos
	before, doc := "", ""
	switch d := s.decl.Decl.(type) {
	case *ast.FuncDecl:
		from, to, doc = d.Pos(), d.Type.End(), d.Doc.Text()
	case *ast.TypeSpec:
		from, to, before = d.Pos(), d.End(), "type "
	case *ast.ValueSpec:
		from, to, before = d.Pos(), d.End(), s.decl.Kind.String()+" "
	case *ast.Field:
		from, to = d.Pos(), d.End()
	default:
		return ""
	}
	return "```go\n" + before + s.src[s.at.Offset(from):s.at.Offset(to)] + "\n```\n\n" + doc
}

// program opens the file whose path stands at a position.
func (h *handler) program(p lsp.TextDocumentPositionParams) *lsp.Location {
	doc, ok := h.open.Get(p.TextDocument.URI)
	if !ok {
		return nil
	}
	offset, err := doc.OffsetAt(p.Position)
	at, file := parse(doc.Text())
	if err != nil || file == nil {
		return nil
	}
	for _, lit := range embedded(file) {
		if at.Offset(lit.Pos()) <= offset && offset <= at.Offset(lit.End()) {
			w := h.around(doc)
			name, _ := strconv.Unquote(lit.Value)
			if text, err := w.module.Program(name); err == nil {
				place := w.located(name, string(text), 0, 0)
				return &place
			}
		}
	}
	return nil
}

func (h *handler) Definition(_ context.Context, p *lsp.DefinitionParams) ([]lsp.Location, error) {
	if place := h.program(p.TextDocumentPositionParams); place != nil {
		return []lsp.Location{*place}, nil
	}
	s := h.symbol(p.TextDocumentPositionParams)
	if s == nil || s.decl == nil || s.uri == "" {
		return nil, nil
	}
	places := []lsp.Location{{URI: s.uri, Range: s.pos}}
	for _, other := range s.also {
		places = append(places, lsp.Location{URI: other.uri, Range: other.pos})
	}
	return places, nil
}

// Completion offers the intrinsics, the declarations of the package and the
// imports, or after a namespace or an import its members. The editor filters by what is already typed.
func (h *handler) Completion(_ context.Context, p *lsp.CompletionParams) (*lsp.CompletionList, error) {
	doc, ok := h.open.Get(p.TextDocument.URI)
	if !ok {
		return nil, nil
	}
	offset, err := doc.OffsetAt(p.Position)
	if err != nil {
		return nil, nil
	}
	before := tokens([]byte(doc.Text()))
	before = slices.DeleteFunc(before, func(t lexeme) bool { return t.from >= offset })
	if n := len(before); n > 0 && before[n-1].end >= offset {
		if t := before[n-1].tok; t == token.COMMENT || t.IsLiteral() && t != token.IDENT {
			return nil, nil
		} else if t != token.PERIOD {
			before = before[:n-1] // the word being typed
		}
	}
	space, qualified, start := "avm", false, -1
	if n := len(before); n > 0 && before[n-1].tok == token.PERIOD {
		qualified = true
		if space = ""; n > 1 {
			space, start = before[n-2].text, before[n-2].from
		}
	}
	list := &lsp.CompletionList{Items: []lsp.CompletionItem{}}
	add := func(label, detail string, kind lsp.CompletionItemKind) {
		list.Items = append(list.Items, lsp.CompletionItem{Label: label, Detail: detail, Kind: &kind})
	}
	declared := map[string]*ast.Object{}
	if at, file := parse(doc.Text()); file != nil && file.Scope != nil {
		w := h.around(doc)
		declared = w.visible(file, space, qualified)
		if len(declared) == 0 && qualified && front.Members(space) == nil {
			declared = w.behind(at, file, start)
		}
	}
	for name, object := range declared {
		kinds := map[ast.ObjKind]lsp.CompletionItemKind{ast.Fun: lsp.CompletionItemKindFunction, ast.Con: lsp.CompletionItemKindConstant,
			ast.Typ: lsp.CompletionItemKindStruct, ast.Var: lsp.CompletionItemKindVariable, ast.Pkg: lsp.CompletionItemKindModule}
		detail := ""
		if f, ok := object.Decl.(*ast.FuncDecl); ok && f.Recv != nil {
			detail = "method of " + owner(f)
		}
		add(name, detail, kinds[object.Kind])
	}
	members := front.Members(space)
	for name, kind := range front.Fields(space) {
		add(name, kind, lsp.CompletionItemKindField)
	}
	if !qualified {
		add("Global", "[T](key), a value in the global state", lsp.CompletionItemKindFunction)
	}
	for name, target := range members {
		if declared[name] == nil {
			add(name, strings.ReplaceAll(intrinsics[target].signature, "`", ""), lsp.CompletionItemKindFunction)
		}
	}
	slices.SortFunc(list.Items, func(a, b lsp.CompletionItem) int { return cmp.Compare(a.Label, b.Label) })
	return list, nil
}
