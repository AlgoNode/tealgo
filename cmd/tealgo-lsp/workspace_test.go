package main

import (
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/internal/cli"
	"github.com/owenrumney/go-lsp/document"
	"github.com/owenrumney/go-lsp/lsp"
)

// shop is a module with a contract and three packages. One has two files.
var shop = map[string]string{
	"go.mod": "module example.com/shop\n",
	"contracts/shop.go": `//tealgo:app global=1,0
package shop

import "example.com/shop/lib/prices"
import own "example.com/shop/lib/owner"

//tealgo:method
func Price(n uint64) prices.Row {
	own.Only()
	return prices.Of(n)
}

//tealgo:clear
func Clear() bool { return true }
`,
	"contracts/factory.go": `//tealgo:app extra=1
package factory

var till = Program("contracts/till.go")

//tealgo:method
func Open() { itxn.Submit(itxn.ApplicationCall{Program: till, Fee: 0}) }

//tealgo:clear
func Clear() bool { return true }
`,
	"contracts/till.go": `//tealgo:app
package till

import "example.com/shop/lib/numbers"

//tealgo:bare create NoOp
func Create() { Assert(numbers.Double(1) == 2, "sum") }

//tealgo:clear
func Clear() bool { return true }
`,
	"lib/prices/prices.go": `//tealgo:package
package prices

import "example.com/shop/lib/numbers"

// Of gives the price of n pieces. /* zażółć 😀 */
func Of(n uint64) Row { return row(numbers.Double(n) + Base.Must()) }
`,
	"lib/prices/rows.go": `//tealgo:package
package prices

/* ż😀 */ var Base = Global[uint64]("base")

type Row struct{ Price uint64 }

func row(n uint64) Row { return Row{Price: n} }
`,
	"lib/numbers/numbers.go": "//tealgo:package\npackage numbers\n\nfunc Double(n uint64) uint64 { return n + n }\n",
	"lib/owner/owner.go":     "//tealgo:package\npackage owner\n\nfunc Only() { Assert(txn.Sender == app.Creator, \"owner\") }\n",
}

type editor struct {
	*handler
	t   *testing.T
	dir string
}

func startShop(t *testing.T) editor {
	e := editor{&handler{open: document.NewStore()}, t, filepath.Join(t.TempDir(), "my shop")} // the blank is escaped in a URI
	for name, text := range shop {
		file := filepath.Join(e.dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func (e editor) uri(name string) lsp.DocumentURI {
	return lsp.DocumentURI((&url.URL{Scheme: "file", Path: filepath.Join(e.dir, name)}).String())
}

func (e editor) edit(name, text string) {
	e.t.Helper()
	e.open.Close(&lsp.DidCloseTextDocumentParams{TextDocument: lsp.TextDocumentIdentifier{URI: e.uri(name)}})
	if _, err := e.open.Open(&lsp.DidOpenTextDocumentParams{TextDocument: lsp.TextDocumentItem{URI: e.uri(name), Version: 1, Text: text}}); err != nil {
		e.t.Fatal(err)
	}
}

func (e editor) check(name string) []lsp.Diagnostic {
	e.t.Helper()
	doc, ok := e.open.Get(e.uri(name))
	if !ok {
		e.edit(name, shop[name])
		doc, _ = e.open.Get(e.uri(name))
	}
	list, err := e.Diagnose(e.t.Context(), doc)
	if err != nil {
		e.t.Fatal(err)
	}
	return list
}

func TestDiagnosticsAcrossFiles(t *testing.T) {
	const contract, prices, rows, numbers = "contracts/shop.go", "lib/prices/prices.go", "lib/prices/rows.go", "lib/numbers/numbers.go"
	const factory, till, program = "contracts/factory.go", "contracts/till.go", `"contracts/till.go"`
	e := startShop(t)
	for name := range shop {
		if name != "go.mod" {
			if list := e.check(name); len(list) != 0 {
				t.Errorf("%s: %+v", name, list)
			}
		}
	}
	// Each problem stands in the unsaved text of one file and shows in all that
	// need it: at the place itself, or at the import or
	// embedded program that leads there.
	for _, c := range []struct {
		file, old, new, mark, reason string            // the mark is where the problem starts
		at                           map[string]string // import or path by file
	}{
		{prices, "Base.Must()", "true", "row(numbers", "operator +", map[string]string{contract: `"example.com/shop/lib/prices"`}},
		{numbers, "n + n", "m", "m }", "m is not declared", map[string]string{prices: `"example.com/shop/lib/numbers"`, contract: `"example.com/shop/lib/prices"`, till: `"example.com/shop/lib/numbers"`, factory: program}},
		{till, "== 2", "== true", "Double(1)", "operator ==", map[string]string{factory: program}},
	} {
		text := strings.Replace(shop[c.file], c.old, c.new, 1)
		e.edit(c.file, text)
		for file, mark := range c.at {
			list := e.check(file)
			if len(list) != 1 || list[0].Range.Start != at(t, shop[file], mark, 0) || !strings.HasPrefix(list[0].Message, c.file+":") || !strings.Contains(list[0].Message, c.reason) {
				t.Errorf("%s in %s: %+v", c.file, file, list)
				continue
			}
			related := list[0].RelatedInformation
			if len(related) != 1 || related[0].Location.URI != e.uri(c.file) || related[0].Location.Range.Start.Line != at(t, text, c.mark, 0).Line {
				t.Errorf("%+v", related)
			}
		}
		if list := e.check(c.file); len(list) != 1 || len(list[0].RelatedInformation) != 0 || strings.Contains(list[0].Message, c.file) || list[0].Range.Start.Line != at(t, text, c.mark, 0).Line {
			t.Errorf("%s: %+v", c.file, list)
		}
		e.edit(c.file, shop[c.file])
	}
	// A renamed function is missed at its use.
	const owner = "lib/owner/owner.go"
	e.edit(owner, strings.Replace(shop[owner], "func Only", "func only", 1))
	if list := e.check(contract); len(list) != 1 || list[0].Range.Start != at(t, shop[contract], "Only()", 0) || list[0].Message != "package example.com/shop/lib/owner has no Only" {
		t.Errorf("%+v", list)
	}
	e.edit(owner, shop[owner])
	// A file without imports shows the problem of another file of its package at
	// its start.
	e.edit(prices, strings.Replace(shop[prices], "Base.Must()", "true", 1))
	if list := e.check(rows); len(list) != 1 || list[0].Range != (lsp.Range{}) || !strings.HasPrefix(list[0].Message, prices+":7:") {
		t.Errorf("%+v", list)
	}
	e.edit(prices, shop[prices])

	// Saved files give what a build prints.
	broken := strings.Replace(shop[rows], "return Row{Price: n}", "return Row{Prize: n}", 1)
	if err := os.WriteFile(filepath.Join(e.dir, rows), []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	e.edit(rows, broken)
	err := cli.Build(filepath.Join(e.dir, contract), filepath.Join(e.dir, "out"), compiler.Options{}, cli.Mode{}, io.Discard)
	if err == nil || err.Error() != lines(t, rows, broken, e.check(rows)) {
		t.Errorf("%v, not %s", err, lines(t, rows, broken, e.check(rows)))
	}
}

func TestPackageOutsideModule(t *testing.T) {
	h := opened(t, "//tealgo:package\npackage a\n")
	if list := diagnose(t, h); len(list) != 1 || !strings.Contains(list[0].Message, "no directory above has a go.mod") || list[0].Range.Start != (lsp.Position{}) {
		t.Fatalf("%+v", list)
	}
}

func TestNamesAcrossFiles(t *testing.T) {
	const contract, prices, rows = "contracts/shop.go", "lib/prices/prices.go", "lib/prices/rows.go"
	e := startShop(t)
	for name, text := range shop {
		if name != "go.mod" {
			e.edit(name, text)
		}
	}
	// Only the open text has this declaration, on another line than the file.
	moved := strings.Replace(shop[rows], "/* ż😀 */ var", "// Base is the lowest price.\n\n/* ż😀 */ var", 1)
	e.edit(rows, moved)
	text := func(name string) string {
		if name == rows {
			return moved
		}
		return shop[name]
	}
	for _, c := range []struct {
		file, mark string
		skip       int
		hover      string
		to, def    string
	}{
		{contract, "prices.Of", 8, "```go\nfunc Of(n uint64) Row\n```\n\nOf gives", prices, "Of(n"},
		{contract, "prices.Row", 9, "```go\ntype Row struct{ Price uint64 }", rows, "Row struct"},
		{contract, "own.Only", 5, "```go\nfunc Only()", "lib/owner/owner.go", "Only()"},
		{contract, "Price(n", 1, "```go\nfunc Price(n uint64) prices.Row", contract, "Price(n"},
		{contract, "own.Only", 1, "", "", ""},
		{prices, "row(numbers", 1, "```go\nfunc row(n uint64) Row", rows, "row(n"},
		{prices, "Base", 1, "```go\nvar Base = Global[uint64](\"base\")", rows, "Base ="},
		{prices, "Double", 1, "```go\nfunc Double(n uint64) uint64", "lib/numbers/numbers.go", "Double(n"},
		{prices, "Must", 1, "", "", ""},
		{"contracts/factory.go", "contracts/till.go", 3, "", "contracts/till.go", "//tealgo:app"},
		{"contracts/factory.go", "Program: till", 10, "```go\nvar till = Program(\"contracts/till.go\")", "contracts/factory.go", "till ="},
	} {
		p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: e.uri(c.file)}, Position: at(t, text(c.file), c.mark, c.skip)}
		hover, err := e.Hover(t.Context(), &lsp.HoverParams{TextDocumentPositionParams: p})
		if err != nil {
			t.Fatal(err)
		}
		if (hover == nil) != (c.hover == "") || hover != nil && !strings.HasPrefix(hover.Contents.Markup.Value, c.hover) {
			t.Errorf("%s %s: %+v", c.file, c.mark, hover)
		}
		to, err := e.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: p})
		if err != nil || (len(to) == 0) != (c.to == "") {
			t.Fatal(c.mark, to, err)
		}
		if c.to != "" && (to[0].URI != e.uri(c.to) || to[0].Range.Start != at(t, text(c.to), c.def, 0)) {
			t.Errorf("%s: %+v", c.mark, to[0])
		}
	}

	labels := func(name, mark string, skip int) []string {
		list, err := e.Completion(t.Context(), &lsp.CompletionParams{TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: e.uri(name)}, Position: at(t, text(name), mark, skip)}})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, item := range list.Items {
			out = append(out, item.Label)
		}
		return out
	}
	if got := labels(contract, "prices.Of", 7); !slices.Equal(got, []string{"Base", "Of", "Row"}) {
		t.Error(got)
	}
	if got := labels(contract, "own.Only", 4); !slices.Equal(got, []string{"Only"}) {
		t.Error(got)
	}
	if got := labels(contract, "return prices", 7); !slices.Contains(got, "own") || !slices.Contains(got, "prices") || !slices.Contains(got, "Price") || slices.Contains(got, "Of") || !slices.Contains(got, "MulDiv") {
		t.Error(got)
	}
	if got := labels(prices, "return row", 7); !slices.Contains(got, "row") || !slices.Contains(got, "Base") || !slices.Contains(got, "numbers") {
		t.Error(got)
	}
}

// Methods of an imported package need a capital letter. In the package itself
// they can stand in another file.
func TestMethodsAcrossFiles(t *testing.T) {
	const rows = "lib/prices/rows.go"
	e := startShop(t)
	text := shop[rows] + "\n// Half is one of two parts.\nfunc (r Row) Half() uint64 { return r.less() }\n\nfunc (r Row) less() uint64 { return r.Price / 2 }\n"
	e.edit(rows, text)
	contract := strings.Replace(shop["contracts/shop.go"], "return prices.Of(n)", "row := prices.Row{Price: n}\n\tLog(Itob(row.Half()))\n\treturn row", 1)
	e.edit("contracts/shop.go", contract)
	if found := e.check("contracts/shop.go"); len(found) != 0 {
		t.Fatal(found)
	}
	p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: e.uri("contracts/shop.go")}, Position: at(t, contract, "Half()", 1)}
	hover, err := e.Hover(t.Context(), &lsp.HoverParams{TextDocumentPositionParams: p})
	if err != nil || hover == nil || hover.Contents.Markup.Value != "```go\nfunc (r Row) Half() uint64\n```\n\nHalf is one of two parts.\n" {
		t.Fatal(hover, err)
	}
	to, err := e.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: p})
	if err != nil || len(to) != 1 || to[0].URI != e.uri(rows) || to[0].Range.Start != at(t, text, "Half() uint64", 0) {
		t.Fatal(to, err)
	}
	for name, want := range map[string]string{"contracts/shop.go": "Half", "lib/prices/prices.go": "Half less"} {
		src := contract
		if name != "contracts/shop.go" {
			src = strings.Replace(shop[name], "return row(", "x := row(n)\n\t_ = x.Half()\n\treturn row(", 1)
			e.edit(name, src)
		}
		list, err := e.Completion(t.Context(), &lsp.CompletionParams{TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: e.uri(name)}, Position: at(t, src, ".Half", 1)}})
		if err != nil {
			t.Fatal(err)
		}
		var labels []string
		for _, x := range list.Items {
			labels = append(labels, x.Label)
		}
		if got := strings.Join(labels, " "); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// A file that was never saved belongs to its package and can be embedded, also
// in a directory that does not exist yet.
func TestUnsavedFiles(t *testing.T) {
	e := startShop(t)
	report := func(name, want string) {
		t.Helper()
		got := e.check(name)
		if want == "" && len(got) > 0 || want != "" && (len(got) != 1 || !strings.Contains(got[0].Message, want)) {
			t.Errorf("%s: want %q, got %+v", name, want, got)
		}
	}
	const head = "//tealgo:package\npackage numbers\n\n"
	e.edit("lib/numbers/new.go", head+"func More() uint64 { return missing }\n")
	report("lib/numbers/new.go", "missing is not declared")
	report("lib/prices/prices.go", "lib/numbers/new.go:4:29: missing is not declared")
	// The two files see each other, whichever is open.
	e.edit("lib/numbers/new.go", head+"func More() uint64 { return Double(2) }\n")
	report("lib/numbers/new.go", "")
	user := strings.Replace(shop["contracts/till.go"], "numbers.Double(1)", "numbers.More() - 2", 1)
	e.edit("contracts/till.go", user)
	report("contracts/till.go", "")
	e.edit("lib/numbers/new.go", head+"func Double(n uint64) uint64 { return n }\n")
	if len(e.check("lib/numbers/new.go")) == 0 {
		t.Error("a second Double goes unnoticed")
	}
	// Test files and hidden files count as little as saved ones.
	e.edit("lib/numbers/new.go", head)
	e.edit("lib/numbers/new_test.go", "package other\n")
	e.edit("lib/numbers/.new.go", "package other\n")
	report("lib/prices/prices.go", "")

	e.edit("lib/fresh/a.go", strings.Replace(head, "numbers", "fresh", 1)+"func One() uint64 { return two }\n")
	report("lib/fresh/a.go", "two is not declared")
	e.edit("lib/fresh/b.go", strings.Replace(head, "numbers", "fresh", 1)+"const two uint64 = 2\n")
	report("lib/fresh/a.go", "")

	e.edit("stalls/new.go", strings.Replace(shop["contracts/till.go"], "package till", "package stall", 1))
	e.edit("contracts/factory.go", strings.Replace(shop["contracts/factory.go"], "contracts/till.go", "stalls/new.go", 1))
	report("contracts/factory.go", "")
	e.edit("contracts/factory.go", strings.Replace(shop["contracts/factory.go"], "contracts/till.go", "stalls/none.go", 1))
	report("contracts/factory.go", "cannot read stalls/none.go: file does not exist")
}
