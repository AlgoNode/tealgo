package compiler

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/AlgoNode/tealgo/compiler/front"
)

const (
	lib    = "//tealgo:package\npackage "
	app    = "//tealgo:app\npackage c\n"
	ending = "\n//tealgo:method\nfunc Run() uint64 { return %s }\n//tealgo:clear\nfunc Clear() bool { return true }\n"
)

// module makes the module example.com/m from pairs of a file name and a text.
func module(files ...string) *front.Module {
	all := fstest.MapFS{}
	for i := 0; i < len(files); i += 2 {
		all[files[i]] = &fstest.MapFile{Data: []byte(files[i+1])}
	}
	return &front.Module{Path: "example.com/m", Files: all}
}

// TestSplit moves every declaration without a directive of every contract here
// into a package. The programs must keep their bytes, and each instruction the
// text that it comes from.
func TestSplit(t *testing.T) {
	done := 0
	for _, name := range contracts(t) {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(src, []byte("\nimport ")) {
			continue
		}
		flat := string(src)
		// The name of a record is part of the selector of its event, so both forms
		// get the one that split would give it.
		for _, m := range regexp.MustCompile(`(?m)^type ([a-z]\w*) struct`).FindAllStringSubmatch(flat, -1) {
			flat = regexp.MustCompile(`\b`+m[1]+`\b`).ReplaceAllString(flat, "X_"+m[1])
		}
		first, err := Build("c.go", []byte(flat))
		if err != nil {
			t.Logf("%s is no source of one file: %v", name, err)
			continue
		}
		// State of a package needs an explicit reservation.
		directive := regexp.MustCompile(`(?m)^(//tealgo:app)(?: global=\d+,\d+)?(?: local=\d+,\d+)?`)
		g, l := first.App.Global.Reserved, first.App.Local.Reserved
		flat = directive.ReplaceAllString(flat, fmt.Sprintf("$1 global=%d,%d local=%d,%d", g[0], g[1], l[0], l[1]))
		contract, parts := split(t, flat)
		if !strings.Contains(contract, "parts.") {
			continue
		}
		done++
		for _, plain := range []bool{false, true} {
			a, err := BuildWith("c.go", []byte(flat), Options{Plain: plain})
			if err != nil {
				continue // too large without the optimizer
			}
			b, err := BuildWith("c.go", []byte(contract), Options{Plain: plain, Module: module("parts/parts.go", parts)})
			if err != nil {
				t.Errorf("%s: %v", name, err)
				break
			}
			for _, part := range []string{"approval", "clear", "program"} {
				if !bytes.Equal(a.Files[part+".bin"], b.Files[part+".bin"]) {
					t.Errorf("%s: another %s program, plain %t", name, part, plain)
				} else if x, y := origins(t, a, part), origins(t, b, part); x != y {
					t.Errorf("%s: other positions in %s, plain %t:\n%s", name, part, plain, difference(x, y))
				}
			}
		}
	}
	if done < 30 {
		t.Fatal("only", done, "contracts")
	}
}

func split(t *testing.T, src string) (contract, parts string) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, "", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	at := func(p token.Pos) int { return files.Position(p).Offset }
	type edit struct {
		from, to int
		text     string
	}
	apply := func(from, to int, edits []edit) string {
		out := ""
		for _, e := range edits {
			if e.from >= from && e.to <= to {
				out, from = out+src[from:e.from]+e.text, e.to
			}
		}
		return out + src[from:to]
	}
	var inner, outer, gone []edit
	moved := map[string]bool{}
	type part struct{ from, to int }
	var list []part
	for _, d := range file.Decls {
		var doc *ast.CommentGroup
		var names []*ast.Ident
		switch d := d.(type) {
		case *ast.FuncDecl:
			doc, names = d.Doc, []*ast.Ident{d.Name}
		case *ast.GenDecl:
			doc = d.Doc
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					names = append(names, s.Name)
				case *ast.ValueSpec:
					names = append(names, s.Names...)
				}
			}
		}
		from := d.Pos()
		if doc != nil {
			from = doc.Pos()
		}
		if text := src[at(from):at(d.End())]; !strings.Contains("\n"+text, "\n//tealgo:") {
			for _, id := range names {
				moved[id.Name] = true
			}
			list = append(list, part{at(from), at(d.End())})
			gone = append(gone, edit{at(from), at(d.End()), ""})
		}
	}
	exported := func(name string) string {
		if ast.IsExported(name) {
			return name
		}
		return "X_" + name
	}
	fields := map[ast.Expr]bool{} // in literals, whatever else has the same name
	ast.Inspect(file, func(n ast.Node) bool {
		if kv, ok := n.(*ast.KeyValueExpr); ok {
			fields[kv.Key] = true
		}
		id, ok := n.(*ast.Ident)
		if !ok || fields[id] || !moved[id.Name] || id.Obj == nil || file.Scope.Objects[id.Name] != id.Obj {
			return true
		}
		inner = append(inner, edit{at(id.Pos()), at(id.End()), exported(id.Name)})
		if !slices.ContainsFunc(list, func(p part) bool { return p.from <= at(id.Pos()) && at(id.Pos()) < p.to }) {
			outer = append(outer, edit{at(id.Pos()), at(id.End()), "parts." + exported(id.Name)})
		}
		return true
	})
	for _, p := range list {
		parts += apply(p.from, p.to, inner) + "\n\n"
	}
	outer = append(outer, gone...)
	slices.SortFunc(outer, func(a, b edit) int { return cmp.Compare(a.from, b.from) })
	end := at(file.Name.End())
	return src[:end] + "\nimport \"example.com/m/parts\"\n" + apply(end, len(src), outer), lib + "parts\n" + parts
}

// origins lists the source text behind each instruction without the names that
// split has changed.
func origins(t *testing.T, a *Artifact, part string) string {
	var m struct {
		Instructions []struct {
			PC         [2]int
			Start, End int
			Synthetic  string
		}
	}
	data := a.Files[part+".map.json"]
	if data == nil {
		return ""
	}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	out := ""
	for _, in := range m.Instructions {
		if in.Synthetic != "" {
			continue // of the package clause, which stands elsewhere, or of a shared routine
		}
		s := a.App.Source(in.Start)
		out += fmt.Sprintln(in.PC, strings.NewReplacer("parts.", "", "X_", "").Replace(string(s.Text[in.Start-s.Start:in.End-s.Start])))
	}
	return out
}

func difference(a, b string) string {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range x {
		if i >= len(y) || x[i] != y[i] {
			return strings.Join(append(x[i:min(i+3, len(x))], y[min(i, len(y)):min(i+3, len(y))]...), "\n")
		}
	}
	return ""
}

func TestImportErrors(t *testing.T) {
	use := func(path, expr string) string {
		return app + "import \"" + path + "\"" + fmt.Sprintf(ending, expr)
	}
	const a = "example.com/m/a"
	twice := lib + "a\nconst A uint64 = 1\n"
	for _, c := range []struct {
		name, want string // all messages, each up to the text given here
		contract   string
		files      []string
	}{
		{"unexported", `c.go:5:30: E_NAME: hidden is not exported by package example.com/m/a`, use(a, "a.hidden()"), []string{"a/a.go", lib + "a\nfunc hidden() uint64 { return 1 }\n"}},
		{"unexported constant", `c.go:5:30: E_NAME: k is not exported`, use(a, "a.k"), []string{"a/a.go", lib + "a\nconst k uint64 = 1\n"}},
		{"unexported state", `c.go:5:30: E_NAME: s is not exported`, use(a, "a.s.Must()"), []string{"a/a.go", lib + "a\nvar s = Global[uint64](\"s\")\n"}},
		{"missing", `c.go:5:30: E_NAME: package example.com/m/a has no Gone`, use(a, "a.Gone"), []string{"a/a.go", twice}},
		{"unused", `c.go:3:8: E_NAME: package a is imported and not used`, use(a, "1"), []string{"a/a.go", twice}},
		{"twice", `c.go:4:8: E_NAME: a is already imported`, app + "import \"" + a + "\"\nimport \"" + a + "\"" + fmt.Sprintf(ending, "a.A"), []string{"a/a.go", twice}},
		{"two packages of one name", `c.go:4:8: E_NAME: a is already imported`, app + "import \"" + a + "\"\nimport \"example.com/m/b/a\"" + fmt.Sprintf(ending, "a.A"), []string{"a/a.go", twice, "b/a/a.go", twice}},
		{"twice in a group", `c.go:5:1: E_NAME: a is already imported`, app + "import (\n\"" + a + "\"\n\"" + a + "\"\n)" + fmt.Sprintf(ending, "a.A"), []string{"a/a.go", twice}},
		{"blank", `c.go:3:8: E_SYNTAX: an import cannot be blank`, app + "import _ \"" + a + "\"" + fmt.Sprintf(ending, "1"), []string{"a/a.go", twice}},
		{"unqualified", `c.go:3:8: E_SYNTAX: an import cannot be blank or unqualified`, app + "import . \"" + a + "\"" + fmt.Sprintf(ending, "A"), []string{"a/a.go", twice}},
		{"empty group", `c.go:3:1: E_SYNTAX: a group needs a package`, app + "import ()" + fmt.Sprintf(ending, "1"), []string{"a/a.go", twice}},
		{"reserved name", `c.go:3:8: E_NAME: app cannot be declared`, app + "import app \"" + a + "\"" + fmt.Sprintf(ending, "app.A"), []string{"a/a.go", twice}},

		{"name of a function", `c.go:4:6: E_NAME: a is already declared`, app + "import \"" + a + "\"\nfunc a() uint64 { return a.A }" + fmt.Sprintf(ending, "1"), []string{"a/a.go", twice}},
		{"name of a parameter", `c.go:4:8: E_NAME: parameter a conflicts with another name`, app + "import \"" + a + "\"\nfunc f(a uint64) uint64 { return a }" + fmt.Sprintf(ending, "a.A"), []string{"a/a.go", twice}},
		{"name of a local", `c.go:4:12: E_NAME: a conflicts with another name`, app + "import \"" + a + "\"\nfunc f() { a := 1 }" + fmt.Sprintf(ending, "a.A"), []string{"a/a.go", twice}},
		{"package as a value", `c.go:5:34: E_TYPE: a is not a value`, use(a, "a.A + a"), []string{"a/a.go", twice}},
		{"clash in a package", `a/b.go:3:7: E_NAME: A is already declared`, use(a, "a.A"), []string{"a/a.go", twice, "a/b.go", twice}},
		{"private name of the contract", `a/a.go:3:26: E_NAME: secret is not declared`, app + "import \"" + a + "\"\nconst secret uint64 = 1" + fmt.Sprintf(ending, "a.F()"), []string{"a/a.go", lib + "a\nfunc F() uint64 { return secret }\n"}},
		{"import of another file", `a/b.go:3:26: E_TYPE: b is not a value`, use(a, "a.F() + a.G()"), []string{"a/a.go", lib + "a\nimport \"example.com/m/b\"\nfunc G() uint64 { return b.B }", "a/b.go", lib + "a\nfunc F() uint64 { return b }\n", "b/b.go", lib + "b\nconst B uint64 = 1\n"}},

		{"method over a field", `c.go:5:16: E_NAME: Chair has a field N`, app + "import \"" + a + "\"\ntype Chair a.Seat\nfunc (c Chair) N() uint64 { return 1 }" + fmt.Sprintf(ending, "Chair{N: 1}.N"), []string{"a/a.go", lib + "a\ntype Seat Leg\ntype Leg struct { N uint64 }"}},

		{"import cycle", `b/b.go:3:8: E_CYCLE: package example.com/m/a imports itself`, use(a, "a.A"), []string{"a/a.go", lib + "a\nimport \"example.com/m/b\"\nconst A uint64 = 1\nfunc F() uint64 { return b.B }", "b/b.go", lib + "b\nimport \"example.com/m/a\"\nconst B uint64 = 1\nfunc F() uint64 { return a.A }"}},
		{"own import", `a/a.go:3:8: E_CYCLE: package example.com/m/a imports itself`, use(a, "a.A"), []string{"a/a.go", lib + "a\nimport \"example.com/m/a\"\nconst A uint64 = 1\nfunc F() uint64 { return a.A }"}},
		{"call cycle", `a/a.go:3:6: E_CYCLE: a.F calls itself`, use(a, "a.F()"), []string{"a/a.go", lib + "a\nfunc F() uint64 { return F() }"}},

		{"no module", `c.go:3:8: E_INPUT: cannot import example.com/m/a: no directory above`, use(a, "a.A"), nil},
		{"standard library", `c.go:3:8: E_INPUT: cannot import strings: only packages below example.com/m/ can be imported`, use("strings", "strings.A"), []string{"a/a.go", twice}},
		{"another module", `c.go:3:8: E_INPUT: cannot import example.com/more: only packages below`, use("example.com/more", "more.A"), []string{"a/a.go", twice}},
		{"relative", `c.go:3:8: E_INPUT: cannot import ./a: only packages below`, use("./a", "a.A"), []string{"a/a.go", twice}},
		{"escape", `c.go:3:8: E_INPUT: cannot import example.com/m/../a: only packages below`, use("example.com/m/../a", "a.A"), []string{"a/a.go", twice}},
		{"second spelling", `c.go:3:8: E_INPUT: cannot import example.com/m/b/../a: only packages below`, use("example.com/m/b/../a", "a.A"), []string{"a/a.go", twice}},
		{"root", `c.go:3:8: E_INPUT: cannot import example.com/m: only packages below`, use("example.com/m", "m.A"), []string{"m.go", twice}},
		{"root by a dot", `c.go:3:8: E_INPUT: cannot import example.com/m/.: only packages below`, use("example.com/m/.", "m.A"), []string{"m.go", twice}},
		{"missing directory", `c.go:3:8: E_INPUT: cannot import example.com/m/a: cannot read a: `, use(a, "a.A"), []string{"b/b.go", twice}},
		{"a file", `c.go:3:8: E_INPUT: cannot import example.com/m/a/a.go: cannot read a/a.go: `, use(a+"/a.go", "a.A"), []string{"a/a.go", twice}},
		{"only tests", `c.go:3:8: E_INPUT: cannot import example.com/m/a: a has no .go file`, use(a, "a.A"), []string{"a/a_test.go", twice, "a/_b.go", twice, "a/.#c.go", twice, "a/read.me", ""}},

		{"no directive", `a/a.go:1:1: E_DIRECTIVE: missing //tealgo:package before the package clause`, use(a, "a.A"), []string{"a/a.go", "package a\nconst A uint64 = 1\n"}},
		{"no directive in one file", `a/b.go:1:1: E_DIRECTIVE: missing //tealgo:package before the package clause`, use(a, "a.A"), []string{"a/a.go", twice, "a/b.go", "package a\n"}},
		{"contract", `a/a.go:1:1: E_DIRECTIVE: a contract cannot be imported`, use(a, "a.A"), []string{"a/a.go", "//tealgo:app\npackage a\nconst A uint64 = 1\n"}},
		{"odd directive", `a/a.go:1:1: E_DIRECTIVE: this compiler builds TealGo 0.9, which names no version, and not version 3`, use(a, "a.A"), []string{"a/a.go", "//tealgo:package version=3\npackage a\nconst A uint64 = 1\n"}},
		{"two directives", `a/a.go:1:1: E_DIRECTIVE: expected one`, use(a, "a.A"), []string{"a/a.go", "//tealgo:package\n" + twice}},
		{"entry in a package", `a/a.go:3:1: E_DIRECTIVE: a package has no entry points`, use(a, "a.A()"), []string{"a/a.go", lib + "a\n//tealgo:method\nfunc A() uint64 { return 1 }\n"}},
		{"clear in a package", `a/a.go:3:1: E_DIRECTIVE: a package has no entry points`, use(a, "a.A()"), []string{"a/a.go", lib + "a\n//tealgo:clear\nfunc Clear() bool { return true }\nfunc A() uint64 { return 1 }\n"}},
		{"detached directive", `a/a.go:3:1: E_DIRECTIVE: directive is not attached`, use(a, "a.A"), []string{"a/a.go", lib + "a\n//tealgo:method\nconst A uint64 = 1\n"}},
		{"package as a contract", `c.go:1:1: E_DIRECTIVE: a package is built with a contract that imports it`, twice, nil},
		{"two names", `a/b.go:2:9: E_NAME: package example.com/m/a is called a in another file`, use(a, "a.A"), []string{"a/a.go", twice, "a/b.go", lib + "b\n"}},
		{"syntax", `a/a.go:3:11: E_PARSE: `, use(a, "a.A"), []string{"a/a.go", lib + "a\nconst A = = 1\n"}},
		{"grammar", `a/a.go:3:6: E_SYNTAX: `, use(a, "a.A"), []string{"a/a.go", lib + "a\ntype A func()\n"}},
		{"build constraint", `a/a.go:1:1: E_SYNTAX: build constraints`, use(a, "a.A"), []string{"a/a.go", "//go:build linux\n\n" + twice}},
		{"encoding", `a/a.go:1:1: E_INPUT: source is not valid UTF-8`, use(a, "a.A"), []string{"a/a.go", twice + "// \xff"}},
		{"unused function", `a/a.go:4:19: E_TYPE: `, use(a, "a.A"), []string{"a/a.go", twice + "func F() uint64 { return true }\n"}},
		{"two files", "a/a.go:4:19: E_TYPE: \nc.go:5:32: E_TYPE: ", use(a, "a.A + true"), []string{"a/a.go", twice + "func F() uint64 { return true }\n"}},

		{"state", `c.go:1:1: E_SCHEMA: package example.com/m/a declares global state, so the contract needs an explicit reservation of at least global=1,1`, use(a, "a.S.Must()"), []string{"a/a.go", lib + "a\nvar S = Global[uint64](\"s\")\nvar T = Global[bytes](\"t\")\n"}},
		{"map", `c.go:1:1: E_SCHEMA: package example.com/m/a declares local state`, use(a, "a.S.Must(txn.Sender, 1)"), []string{"a/a.go", lib + "a\nvar S = LocalMap[uint64, uint64](\"s\")\n"}},
		{"key clash", `c.go:4:24: E_SCHEMA: another global descriptor already has this key`, strings.Replace(app, ":app", ":app global=2,0", 1) + "import \"" + a + "\"\nvar S = Global[uint64](\"s\")" + fmt.Sprintf(ending, "a.S.Must()"), []string{"a/a.go", lib + "a\nvar S = Global[uint64](\"s\")\n"}},
		{"template clash", `c.go:4:11: E_NAME: template T is already used by a.T`, app + "import \"" + a + "\"\nconst T = Template[uint64](\"T\")" + fmt.Sprintf(ending, "a.T"), []string{"a/a.go", lib + "a\nconst T = Template[uint64](\"T\")\n"}},
		{"names in the interface", `c.go:4:9: E_SCHEMA: the interface cannot describe both a.S and S, rename one`, strings.Replace(app, ":app", ":app global=2,0", 1) + "import \"" + a + "\"\nvar S = Global[uint64](\"t\")" + fmt.Sprintf(ending, "a.S.Must()"), []string{"a/a.go", lib + "a\nvar S = Global[uint64](\"s\")\n"}},
		{"records in the interface", `c.go:4:6: E_ABI: the interface cannot describe both a.R and R, rename one`, app + "import \"" + a + "\"\ntype R struct{ A uint64 }\n//tealgo:method\nfunc F(x a.R, y R) {}" + fmt.Sprintf(ending, "1"), []string{"a/a.go", lib + "a\ntype R struct{ A bool }\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			options := Options{Module: module(c.files...)}
			if c.name == "no module" {
				options.Module = nil
			}
			if strings.Contains(c.contract, `Template[uint64]("T")`) {
				options.Templates = map[string]string{"T": "1"}
			}
			out, err := BuildWith("dir/c.go", []byte(c.contract), options)
			var list front.Errors
			if !errors.As(err, &list) || out != nil {
				t.Fatal(err)
			}
			want := strings.Split(c.want, "\n")
			if len(list) != len(want) {
				t.Fatal(err)
			}
			for i, d := range list {
				if !strings.HasPrefix(d.String(), want[i]) {
					t.Errorf("got %s, want %s", d, want[i])
				}
			}
		})
	}
}

// Names of one package never reach another one, and a qualified name works in
// every place where a name of the contract does.
func TestImportScopes(t *testing.T) {
	const parts = lib + `p
import "example.com/m/other/p"
const Limit uint64 = 3
const Key bytes = "k"
type Row struct { Count uint64; Who address }
type Remote interface { Ping(row Row) uint64 }
var State = Global[uint64](Key)
var Rows = BoxMap[uint64, Row]("r")
// Itob hides the operation in this package only.
func Itob(n uint64) uint64 { return p.Double(n) }
func Selector(n uint64) uint64 { return Itob(n) + price(1) }
func price(size uint64) uint64 { return size }
func Size(b bytes) uint64 { return Len(b) }
func First() uint64 { return Group(0).Amount }
func Bump(row Row) Row { row.Count = row.Count + Limit; return row }
`
	const deep = lib + "p\nfunc Double(n uint64) uint64 { return n + n }\nfunc Itob(n uint64) bytes { return avm.Itob(n) }"
	const contract = `//tealgo:app global=1,0
package c
import "example.com/m/p"
import q "example.com/m/other/p"
type Row struct { Count uint64 }
func price() uint64 { return 5 }
func doLen(x uint64) uint64 { return x }
func group(x uint64) uint64 { return x }
//tealgo:method
func Run(row p.Row, id uint64, peer uint64) p.Row {
	for i := 0; i < p.Limit; i++ { row = p.Bump(row) }
	for i := range p.Limit { row.Count = row.Count + i }
	switch id {
	case p.Limit: p.State.Set(price())
	default: p.State.Set(p.Selector(id) + q.Double(id) + doLen(1) + p.Size(p.Key) + group(id) + p.First())
	}
	list := [2]p.Row{row, p.Row{Count: p.State.Must(), Who: row.Who}}
	p.Rows.Set(id, list[1])
	p.Rows.Part(id).Count = p.Limit
	got := p.Remote{ApplicationID: peer, Fee: 0}.Ping(list[0])
	Log(Itob(got) + q.Itob(got) + GMust[bytes](p.Key))
	return p.Rows.Must(id)
}
//tealgo:method
func Own(row Row) Row { return row }
//tealgo:clear
func Clear() bool { return true }
`
	// The same in one file. Only names differ.
	const flat = `//tealgo:app global=1,0
package c
const Limit uint64 = 3
const Key bytes = "k"
type Row struct { Count uint64; Who address }
type Remote interface { Ping(row Row) uint64 }
var State = Global[uint64](Key)
var Rows = BoxMap[uint64, Row]("r")
type Plain struct { Count uint64 }
func double(n uint64) uint64 { return n + n }
func itob(n uint64) uint64 { return double(n) }
func selector(n uint64) uint64 { return itob(n) + price1(1) }
func price1(size uint64) uint64 { return size }
func long(b bytes) uint64 { return Len(b) }
func first() uint64 { return Group(0).Amount }
func bump(row Row) Row { row.Count = row.Count + Limit; return row }
func text(n uint64) bytes { return Itob(n) }
func price() uint64 { return 5 }
func same(x uint64) uint64 { return x }
func again(x uint64) uint64 { return x }
//tealgo:method
func Run(row Row, id uint64, peer uint64) Row {
	for i := 0; i < Limit; i++ { row = bump(row) }
	for i := range Limit { row.Count = row.Count + i }
	switch id {
	case Limit: State.Set(price())
	default: State.Set(selector(id) + double(id) + same(1) + long(Key) + again(id) + first())
	}
	list := [2]Row{row, Row{Count: State.Must(), Who: row.Who}}
	Rows.Set(id, list[1])
	Rows.Part(id).Count = Limit
	got := Remote{ApplicationID: peer, Fee: 0}.Ping(list[0])
	Log(Itob(got) + text(got) + GMust[bytes](Key))
	return Rows.Must(id)
}
//tealgo:method
func Own(row Plain) Plain { return row }
//tealgo:clear
func Clear() bool { return true }
`
	options := Options{Module: module("p/p.go", parts, "other/p/p.go", deep)}
	for _, plain := range []bool{true, false} {
		options.Plain = plain
		a, err := BuildWith("c.go", []byte(contract), options)
		if err == nil {
			t.Fatal("two records of one name in the interface")
		}
		renamed := strings.NewReplacer("type Row struct { Count uint64 }", "type Plain struct { Count uint64 }", "Own(row Row) Row", "Own(row Plain) Plain").Replace(contract)
		if a, err = BuildWith("c.go", []byte(renamed), options); err != nil {
			t.Fatal(err)
		}
		b, err := BuildWith("c.go", []byte(flat), Options{Plain: plain})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a.Files["approval.bin"], b.Files["approval.bin"]) || !bytes.Equal(a.Files["contract.arc56.json"], b.Files["contract.arc56.json"]) {
			t.Error("the programs or interfaces differ\n", string(a.Files["contract.arc56.json"]), string(b.Files["contract.arc56.json"]))
		}
	}
}

// TestModule uses real directories: the module is the nearest one, no link
// leads out of it, and the place of the module does not change a build.
func TestModule(t *testing.T) {
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	base := t.TempDir()
	const contract = app + "import \"example.com/m/lib/a\"\n//tealgo:method\nfunc Run() uint64 { return a.A() }\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	const text = lib + "a\nfunc A() uint64 {\n\tAssert(txn.GroupIndex == 0, \"first\")\n\treturn 7\n}\n"
	build := func(root string) (*Artifact, error) {
		file := filepath.Join(root, "contracts", "c.go")
		return BuildWith(file, []byte(contract), Options{Module: ModuleOf(file)})
	}
	var first *Artifact
	for i, header := range []string{"module example.com/m\n", "// A comment.\nmodule\texample.com/m // more\r\n\ngo 1.24\n"} {
		root := filepath.Join(base, "deep/er"[:4+3*i], "m")
		write(filepath.Join(root, "go.mod"), header)
		write(filepath.Join(root, "lib/a/a.go"), text)
		a, err := build(root)
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = a
		}
		if !maps.EqualFunc(a.Files, first.Files, bytes.Equal) {
			t.Fatal("the place of the module changes the build")
		}
		for name, data := range a.Files {
			if bytes.Contains(data, []byte(base)) {
				t.Fatal(name, "names a directory of this machine")
			}
		}
	}
	var m struct {
		Input   struct{ Name, SHA256 string }
		Imports []struct {
			Name, Package, SHA256 string
			Start                 int
		}
	}
	if err := json.Unmarshal(first.Files["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	if m.Input.Name != "c.go" || m.Input.SHA256 != digest([]byte(contract)) || len(m.Imports) != 1 || m.Imports[0].Name != "lib/a/a.go" ||
		m.Imports[0].Package != "example.com/m/lib/a" || m.Imports[0].SHA256 != digest([]byte(text)) || m.Imports[0].Start != len(contract)+1 {
		t.Fatal(string(first.Files["manifest.json"]))
	}
	if !strings.Contains(string(first.Files["approval.map.json"]), fmt.Sprintf(`"start":%d}`, len(contract)+1+strings.Index(text, "Assert"))) {
		t.Fatal(string(first.Files["approval.map.json"]))
	}

	refused := func(name, want string, change func(root string)) {
		t.Helper()
		root := filepath.Join(base, name)
		write(filepath.Join(root, "go.mod"), "module example.com/m\n")
		write(filepath.Join(root, "lib/b/b.go"), text)
		change(root)
		if _, err := build(root); err == nil || !strings.Contains(err.Error(), "c.go:3:8: E_INPUT: cannot import example.com/m/lib/a: "+want) || strings.Contains(err.Error(), base) {
			t.Errorf("%s: %v", name, err)
		}
	}
	link := func(from, to string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(from), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, from); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(base, "outside")
	write(filepath.Join(outside, "a.go"), text)
	refused("linked directory", "cannot read lib/a: ", func(root string) { link(filepath.Join(root, "lib/a"), outside) })
	refused("relative link", "cannot read lib/a: ", func(root string) { link(filepath.Join(root, "lib/a"), "../../outside") })
	refused("linked parent", "cannot read lib/a: ", func(root string) {
		write(filepath.Join(base, "outer/a/a.go"), text)
		if err := os.RemoveAll(filepath.Join(root, "lib")); err != nil {
			t.Fatal(err)
		}
		link(filepath.Join(root, "lib"), filepath.Join(base, "outer"))
	})
	refused("linked file", "lib/a/a.go is not a regular file", func(root string) { link(filepath.Join(root, "lib/a/a.go"), filepath.Join(outside, "a.go")) })
	refused("directory as a file", "lib/a/a.go is not a regular file", func(root string) { write(filepath.Join(root, "lib/a/a.go/x.go"), text) })
	refused("no module line", "no directory above", func(root string) { write(filepath.Join(root, "go.mod"), "module \"example.com/m\"\n") })
	refused("nearer module", "no directory above", func(root string) {
		write(filepath.Join(root, "lib/a/a.go"), text)
		write(filepath.Join(root, "contracts/go.mod"), "go 1.24\n")
	})
	// A link inside the module is fine.
	inside := filepath.Join(base, "inside")
	write(filepath.Join(inside, "go.mod"), "module example.com/m\n")
	write(filepath.Join(inside, "lib/b/b.go"), text)
	link(filepath.Join(inside, "lib/a"), "b")
	if _, err := build(inside); err != nil {
		t.Error(err)
	}
	// Without an import nothing of a module is read or needed.
	if ModuleOf(filepath.Join(base, "x.go")) != nil {
		t.Skip("the scratch directory lies in a module")
	}
}

// A signature program can share functions, but not state.
func TestImportInSignature(t *testing.T) {
	const contract = "//tealgo:lsig\npackage c\nimport \"example.com/m/a\"\n//tealgo:sign pay allow=rekey,close,fee\nfunc Ok() bool { return a.Small() }\n"
	out, err := BuildWith("c.go", []byte(contract), Options{Module: module("a/a.go", lib+"a\nfunc Small() bool { return txn.Amount < 5 }")})
	if err != nil || !strings.Contains(string(out.Files["manifest.json"]), `"imports":[{"name":"a/a.go","package":"example.com/m/a","sha256":"`) {
		t.Fatal(err)
	}
	_, err = BuildWith("c.go", []byte(contract), Options{Module: module("a/a.go", lib+"a\nvar S = Global[uint64](\"s\")\nfunc Small() bool { return S.Must() < 5 }")})
	if err == nil || !strings.HasPrefix(err.Error(), "a/a.go:3:9: E_TARGET: a signature program has no storage") {
		t.Fatal(err)
	}
	_, err = BuildWith("c.go", []byte(contract), Options{Module: module("a/a.go", lib+"a\nfunc Small() bool { return Balance(txn.Sender) < 5 }")})
	if err == nil || !strings.HasPrefix(err.Error(), "a/a.go:3:28: E_TARGET: ") {
		t.Fatal(err)
	}
}

// Two packages can name a record alike. An event of both would have one place
// in the interface, with the field names of one of them.
func TestSharedEvents(t *testing.T) {
	event := func(name, fields string) string {
		values := regexp.MustCompile(` uint\d+(;?)`).ReplaceAllString(fields, ": 1$1")
		return lib + name + "\ntype Moved struct { " + fields + " }\nfunc Record() { Emit(Moved{" + strings.ReplaceAll(values, ";", ",") + "}) }\n"
	}
	const contract = app + "import \"example.com/m/debit\"\nimport \"example.com/m/credit\"\n//tealgo:method\nfunc Move() {\ndebit.Record()\ncredit.Record()\ndebit.Record()\n}\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	const first = "From uint64; To uint64"
	for second, good := range map[string]bool{"To uint64; From uint64": false, first: false, "From uint64; To uint32": true} {
		_, err := BuildWith("c.go", []byte(contract), Options{Module: module("debit/d.go", event("debit", first), "credit/c.go", event("credit", second))})
		if good && err != nil || !good && (err == nil || !strings.Contains(err.Error(), "E_ABI: the interface cannot describe both")) {
			t.Errorf("%s: %v", second, err)
		}
	}
}

// The manifest of a factory lists the packages of the programs inside, each
// file with its own digest and place.
func TestEmbeddedImports(t *testing.T) {
	files := []string{lib + "shared\nfunc Value() uint64 { return amount }\n", lib + "shared\nconst amount uint64 = 7\n"}
	const child = app + "import \"example.com/m/shared\"\n//tealgo:bare create NoOp\nfunc Start() {}\n//tealgo:method\nfunc Value() uint64 { return shared.Value() }\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	const factory = app + "var target = Program(\"child.go\")\n//tealgo:method\nfunc Deploy() { itxn.Submit(itxn.ApplicationCall{Program: target, Fee: 0}) }\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	a, err := BuildWith("factory.go", []byte(factory), Options{Module: module("shared/a.go", files[0], "shared/b.go", files[1], "child.go", child)})
	if err != nil {
		t.Fatal(err)
	}
	type file struct {
		Name, SHA256 string
		Start        int
	}
	var m struct {
		Embeds []struct {
			Name, SHA256 string
			Imports      []file
		}
	}
	if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	at := len(child) + 1
	want := []file{{"shared/a.go", digest([]byte(files[0])), at}, {"shared/b.go", digest([]byte(files[1])), at + len(files[0]) + 1}}
	if len(m.Embeds) != 1 || m.Embeds[0].SHA256 != digest([]byte(child)) || !slices.Equal(m.Embeds[0].Imports, want) {
		t.Fatalf("got %+v, want %+v", m.Embeds, want)
	}
}

// A group of imports is the same as one declaration for each.
func TestImportGroup(t *testing.T) {
	files := module("a/a.go", lib+"a\nconst A uint64 = 1\n", "b/b.go", lib+"b\nimport (\n\t\"example.com/m/a\"\n)\nfunc B() uint64 { return a.A + 1 }\n")
	var made [2][]byte
	for i, imports := range []string{"import \"example.com/m/a\"\nimport two \"example.com/m/b\"\n", "import (\n\t\"example.com/m/a\"\n\n\ttwo \"example.com/m/b\" // counts\n)\n"} {
		out, err := BuildWith("c.go", []byte(app+imports+fmt.Sprintf(ending, "a.A + two.B()")), Options{Module: files})
		if err != nil {
			t.Fatal(err)
		}
		made[i] = out.Files["approval.bin"]
	}
	if !bytes.Equal(made[0], made[1]) {
		t.Error("another program")
	}
}
