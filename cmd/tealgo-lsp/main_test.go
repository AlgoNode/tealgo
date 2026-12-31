package main

import (
	"context"
	"encoding/json"
	"fmt"
	"go/format"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/internal/cli"
	_ "github.com/AlgoNode/tealgo/internal/nofallback"
	"github.com/owenrumney/go-lsp/client"
	"github.com/owenrumney/go-lsp/document"
	"github.com/owenrumney/go-lsp/lsp"
)

const uri = lsp.DocumentURI("file:///work/contract.go")

func read(t testing.TB, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../..", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// column counts UTF-16 units independently of the library.
func column(text string) int { return len(utf16.Encode([]rune(text))) }

func position(src string, offset int) lsp.Position {
	before := src[:offset]
	return lsp.Position{Line: strings.Count(before, "\n"), Character: column(before[strings.LastIndex(before, "\n")+1:])}
}

// at finds the position of a mark, advanced by skip bytes.
func at(t testing.TB, src, mark string, skip int) lsp.Position {
	t.Helper()
	i := strings.Index(src, mark)
	if i < 0 {
		t.Fatalf("no %q in the source", mark)
	}
	return position(src, i+skip)
}

func offsetOf(t testing.TB, src string, p lsp.Position) int {
	t.Helper()
	lines := strings.SplitAfter(src, "\n")
	offset := 0
	for _, line := range lines[:p.Line] {
		offset += len(line)
	}
	for i := range lines[p.Line] {
		if column(lines[p.Line][:i]) == p.Character {
			return offset + i
		}
	}
	return offset + len(lines[p.Line])
}

func apply(t testing.TB, src string, edits []lsp.TextEdit) string {
	t.Helper()
	if len(edits) > 1 {
		t.Fatal("more than one edit")
	}
	for _, e := range edits {
		src = src[:offsetOf(t, src, e.Range.Start)] + e.NewText + src[offsetOf(t, src, e.Range.End):]
	}
	return src
}

func opened(t testing.TB, src string) *handler {
	t.Helper()
	h := &handler{open: document.NewStore()}
	if _, err := h.open.Open(&lsp.DidOpenTextDocumentParams{TextDocument: lsp.TextDocumentItem{URI: uri, Version: 1, Text: src}}); err != nil {
		t.Fatal(err)
	}
	return h
}

func diagnose(t testing.TB, h *handler) []lsp.Diagnostic {
	t.Helper()
	doc, _ := h.open.Get(uri)
	list, err := h.Diagnose(t.Context(), doc)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// lines prints diagnostics like tealgo build, from their protocol positions.
func lines(t testing.TB, file, src string, list []lsp.Diagnostic) string {
	t.Helper()
	var out []string
	for _, d := range list {
		var id string
		if err := json.Unmarshal(d.Code, &id); err != nil {
			t.Fatal(err)
		}
		before := src[:offsetOf(t, src, d.Range.Start)]
		out = append(out, fmt.Sprintf("%s:%d:%d: %s: %s", file, strings.Count(before, "\n")+1, len(before)-strings.LastIndex(before, "\n"), id, d.Message))
	}
	return strings.Join(out, "\n")
}

// Every tenth token of every fixture is removed or doubled. Comments with
// characters of two and four bytes stand before the tokens of each line.
func TestSameAsBuild(t *testing.T) {
	files, _ := filepath.Glob("../../m1/testdata/*.go")
	ports, _ := filepath.Glob("../../contracts/*/*/*.go") // not in the public tree
	for _, name := range ports {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		if text, err := os.ReadFile(name); err != nil {
			t.Fatal(err)
		} else if !strings.Contains(string(text), "tealgo/contracts/") { // whole contracts
			files = append(files, name)
		}
	}
	more, _ := filepath.Glob("../../examples/testdata/*.go")
	if len(files) < 25 || len(more) < 3 {
		t.Fatal(files, more)
	}
	cases, multiple, wide := 0, 0, 0
	dir := t.TempDir()
	same := func(what, text string) {
		t.Helper()
		file := filepath.Join(dir, "contract.go")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		want := ""
		out := filepath.Join(dir, "out")
		if err := cli.Build(file, out, compiler.Options{}, cli.Mode{}, io.Discard); err != nil {
			want = err.Error()
		} else if err := os.RemoveAll(out); err != nil {
			t.Fatal(err)
		}
		found := diagnose(t, opened(t, text))
		if got := lines(t, "contract.go", text, found); got != want {
			t.Fatalf("%s:\n%s\nwant:\n%s", what, got, want)
		}
		for _, d := range found {
			if d.Range.End.Line != d.Range.Start.Line || d.Range.End.Character < d.Range.Start.Character {
				t.Fatal("bad range", d.Range)
			}
			if d.Range.Start.Character > 13 {
				wide++
			}
		}
		cases++
		if len(found) > 1 {
			multiple++
		}
	}
	for _, name := range append(files, more...) {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		list := tokens(src)
		for i := 7; i < len(list); i += max(10, len(list)/12) {
			x := list[i]
			middle := ""
			if cases%2 == 0 {
				middle = x.text + " " + x.text
			}
			changed := string(src[:x.from]) + middle + string(src[x.end:])
			text := ""
			for line := range strings.Lines(changed) {
				if !strings.HasPrefix(line, "//") {
					line = "/* zażółć 😀 */" + line
				}
				text += line
			}
			same(fmt.Sprintf("%s without token %d", name, i), text)
		}
	}
	// Types and entries that no token alone breaks.
	const app = "//tealgo:app\npackage p\n\n"
	const create = "//tealgo:create\nfunc Create() {}\n\n"
	const clear = "//tealgo:clear\nfunc Clear() bool { return true }\n"
	for _, text := range []string{
		app,
		app + clear,
		app + create,
		app + "const one uint64 = (1)\n\n" + create + clear,
		app + create + "func f(x Missing) {}\n\n" + clear,
		app + create + "func f(x 3) {}\n\n" + clear,
		app + create + "func f(x error) {}\n\n" + clear,
		app + create + "func f(x p.T) {}\n\n" + clear,
		app + create + "func f(x [2]Raw[uint64]) {}\n\n" + clear,
		app + "var g = Global[3](\"g\")\n\n" + create + clear,
		app + "var one uint64 = 1\n\n" + create + clear,
	} {
		same(text, text)
	}
	if cases < 200 || multiple < 5 || wide < 100 {
		t.Fatalf("only %d cases, %d with several diagnostics, %d behind wide characters", cases, multiple, wide)
	}
}

// The declarations of Go are shown like all others, with their errors.
func TestDeclarations(t *testing.T) {
	src := "//tealgo:app\npackage p\n\ntype State uint64\n\nconst (\n\tIdle State = iota\n\tBusy\n)\n\n//tealgo:method\nfunc Run(x uint64) (next State) {\n\tif x == 0 {\n\t\treturn\n\t}\n\tnext = Busy\n\tpanic(\"no\")\n}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	h := opened(t, src)
	if found := diagnose(t, h); len(found) != 0 {
		t.Fatal(lines(t, "p.go", src, found))
	}
	for _, tc := range [][3]string{{"State) {", "type State uint64", "State uint64"}, {"Busy\n\tpanic", "const Busy", "Busy\n)"}, {"next = ", "next State", "next State"}, {"panic(", "**panic** message literal", ""}} {
		p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, tc[0], 1)}
		hover, err := h.Hover(t.Context(), &lsp.HoverParams{TextDocumentPositionParams: p})
		if err != nil || hover == nil || !strings.Contains(hover.Contents.Markup.Value, tc[1]) {
			t.Error(tc[0], hover, err)
		}
		to, err := h.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: p})
		if err != nil || (len(to) == 1) != (tc[2] != "") || len(to) == 1 && to[0].Range.Start != at(t, src, tc[2], 0) {
			t.Error(tc[0], to, err)
		}
	}
	src = strings.Replace(src, "next = Busy", "next = State(uint8(x))", 1)
	if got := lines(t, "p.go", src, diagnose(t, opened(t, src))); got != "p.go:16:21: E_TYPE: uint8(x) does not change the width of a uint64, write Narrow[uint8](x), which fails if the value does not fit" {
		t.Error(got)
	}
}

// Storage that is read and written by name leads to its descriptor.
func TestStorageNames(t *testing.T) {
	src := "//tealgo:app\npackage p\n\nvar funds = BoxMap[address, uint64](\"f\")\n\n//tealgo:method\nfunc Run(who address, x uint64) {\n\tAssert(txn.Sender == app.Creator)\n\tfunds[who] += x\n\tif v, ok := funds[txn.Sender]; ok && v > x {\n\t\tdelete(funds, who)\n\t}\n}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	h := opened(t, src)
	if found := diagnose(t, h); len(found) != 0 {
		t.Fatal(lines(t, "p.go", src, found))
	}
	const descriptor = "var funds = BoxMap[address, uint64](\"f\")"
	for _, tc := range [][3]string{{"funds[who]", descriptor, "funds = "}, {"funds[txn", descriptor, "funds = "}, {"funds, who", descriptor, "funds = "}, {"delete(", "**delete** map in storage", ""}, {"who] +=", "who address", "who address"}} {
		p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, tc[0], 1)}
		hover, err := h.Hover(t.Context(), &lsp.HoverParams{TextDocumentPositionParams: p})
		if err != nil || hover == nil || !strings.Contains(hover.Contents.Markup.Value, tc[1]) {
			t.Error(tc[0], hover, err)
		}
		to, err := h.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: p})
		if err != nil || (len(to) == 1) != (tc[2] != "") || len(to) == 1 && to[0].Range.Start != at(t, src, tc[2], 0) {
			t.Error(tc[0], to, err)
		}
	}
	src = strings.Replace(src, "funds[who] += x", "x = funds", 1)
	if got := lines(t, "p.go", src, diagnose(t, opened(t, src))); got != "p.go:9:6: E_TYPE: funds is a map in storage and not a value of its own, name one entry as in funds[k]" {
		t.Error(got)
	}
}

// A declared error shows its text, also from a group.
func TestErrorNames(t *testing.T) {
	src := "//tealgo:app\npackage p\n\nvar (\n\tErrLow  = errors.New(\"low\")\n\tErrHigh = errors.Logged(\"High\", \"high\")\n)\n\n//tealgo:method\nfunc Run(x uint64) {\n\tAssert(x > 1, ErrLow)\n\tif x > 9 {\n\t\tpanic(ErrHigh)\n\t}\n}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	h := opened(t, src)
	if found := diagnose(t, h); len(found) != 0 {
		t.Fatal(lines(t, "p.go", src, found))
	}
	for _, tc := range [][3]string{{"ErrLow)", `var ErrLow  = errors.New("low")`, "ErrLow  ="}, {"ErrHigh)", `var ErrHigh = errors.Logged("High", "high")`, "ErrHigh ="}} {
		p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, tc[0], 1)}
		hover, err := h.Hover(t.Context(), &lsp.HoverParams{TextDocumentPositionParams: p})
		if err != nil || hover == nil || !strings.Contains(hover.Contents.Markup.Value, tc[1]) {
			t.Error(tc[0], hover, err)
		}
		to, err := h.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: p})
		if err != nil || len(to) != 1 || to[0].Range.Start != at(t, src, tc[2], 0) {
			t.Error(tc[0], to, err)
		}
	}
	for _, tc := range [][2]string{{"panic(", "ErrHigh"}, {"ErrLow  = errors.", "New"}, {"ErrHigh = errors.", "Logged"}} {
		after, name := tc[0], tc[1]
		p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, after, len(after))}
		list, err := h.Completion(t.Context(), &lsp.CompletionParams{TextDocumentPositionParams: p})
		if err != nil || !slices.ContainsFunc(list.Items, func(i lsp.CompletionItem) bool { return i.Label == name }) || name != "ErrHigh" && len(list.Items) != 2 {
			t.Error(after, list, err)
		}
	}
	wrong := strings.Replace(src, `"High"`, `"High!"`, 1)
	if got := lines(t, "p.go", wrong, diagnose(t, opened(t, wrong))); !strings.HasPrefix(got, "p.go:6:26: E_TYPE: the code of a logged error has only the letters") {
		t.Error(got)
	}
	src = strings.Replace(src, "panic(ErrHigh)", "x = ErrHigh", 1)
	if got := lines(t, "p.go", src, diagnose(t, opened(t, src))); !strings.HasPrefix(got, "p.go:13:7: E_TYPE: ErrHigh is an error and no value: a failure undoes the whole transaction group") {
		t.Error(got)
	}
}

func TestRange(t *testing.T) {
	src := "//tealgo:app\npackage p\n\n//tealgo:method\nfunc Run() {\n\t/* 😀ż */ Lóg(\"\")\n}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	list := diagnose(t, opened(t, src))
	if len(list) != 1 || list[0].Range != (lsp.Range{Start: lsp.Position{Line: 5, Character: 11}, End: lsp.Position{Line: 5, Character: 14}}) ||
		string(list[0].Code) != `"E_NAME"` || *list[0].Severity != lsp.SeverityError || list[0].Source != "tealgo" {
		t.Fatalf("%+v", list)
	}
}

func TestCompilerCrash(t *testing.T) {
	defer func(old func(string, []byte, compiler.Options) (*compiler.Artifact, error)) { compile = old }(compile)
	compile = func(string, []byte, compiler.Options) (*compiler.Artifact, error) { panic("oops") }
	list := diagnose(t, opened(t, sample))
	if len(list) != 1 || string(list[0].Code) != `"internal"` || !strings.Contains(list[0].Message, "oops") {
		t.Fatalf("%+v", list)
	}
}

func TestTemplates(t *testing.T) {
	src := read(t, "m1/testdata/templates/tariff.go")
	values := `{"FEE":"5","ROUNDS":"2","OPEN":"false","KEY":"\"a\"","CAP":"1","TIER":"2"}`
	for _, tc := range []struct{ options, want string }{
		{``, "E_NAME: template FEE "},
		{`null`, "E_NAME: template FEE "},
		{`{"templates":{"other.go":` + values + `}}`, "E_NAME: template FEE "},
		{`{"templates":{"tract.go":` + values + `}}`, "E_NAME: template FEE "},
		{`{"templates":{"contract.go":` + values + `}}`, ""},
		{`{"templates":{"work/contract.go":` + values + `,"contract.go":{}}}`, ""},
		{`{"templates":{"contract.go":` + strings.Replace(values, `"5"`, `"hunter2"`, 1) + `}}`, "E_TYPE: the value of template FEE "},
		{`{"templates":{"contract.go":{"FEE":5,"KEY":"hunter2"}}}`, "refused"},
		{`{"templates":["hunter2"]}`, "refused"},
		{`{"avm":12}`, "refused"},
		{`{"avm":"13"}`, "refused"},
	} {
		h := opened(t, src)
		_, err := h.Initialize(t.Context(), &lsp.InitializeParams{InitializationOptions: json.RawMessage(tc.options)})
		if err != nil {
			if tc.want != "refused" || strings.Contains(err.Error(), "hunter2") {
				t.Error(tc.options, err)
			}
			continue
		}
		got := lines(t, "contract.go", src, diagnose(t, h))
		if tc.want == "" && got != "" || !strings.Contains(got, tc.want) || strings.Contains(got, "hunter2") {
			t.Errorf("%s: %s", tc.options, got)
		}
	}
}

const sample = `//tealgo:app
package p

const top uint64 = 9

var price = Global[uint64]("ż😀")

type Row struct {
	Balance uint64
}

// half divides by two.
func half(n uint64, who address) uint64 { return MulDiv(n, 1, 2) }

//tealgo:method
func Run(amount uint64) {
	/* ż😀 */ rest := half(amount+top, txn.Sender)
	row := Row{Balance: rest}
	price.Set(AddWrap(row.Balance, avm.Balance(app.Address)) + Narrow[uint64](Big(global.LatestTimestamp)))
	Log("ż MulDiv(")
	Log(AddressBytes(Group(0).Sender))
}

//tealgo:clear
func Clear() bool { return true }
`

func TestHoverAndDefinition(t *testing.T) {
	h := opened(t, sample)
	for _, tc := range []struct {
		mark       string
		skip       int
		hover, def string // def is the text at the declaration
	}{
		{"MulDiv(n", 0, "**MulDiv** U,U,U → U", ""},
		{"MulDiv(n", 6, "**MulDiv** U,U,U → U", ""},
		{"txn.Sender", 5, "**txn.Sender** address", ""},
		{"avm.Balance", 5, "**Balance** A → U", ""},
		{"app.Address", 5, "**app.Address** address", ""},
		{"global.Latest", 9, "**global.LatestTimestamp** uint64", ""},
		{"Narrow[", 1, "**Narrow** ", ""},
		{"half(amount", 2, "```go\nfunc half(n uint64, who address) uint64\n```\n\nhalf divides by two.", "half(n"},
		{"amount+top", 1, "```go\namount uint64\n```", "amount uint64)"},
		{"top, txn", 1, "```go\nconst top uint64 = 9\n```", "top uint64"},
		{"price.Set", 1, "```go\nvar price = Global[uint64](\"ż😀\")\n```", "price ="},
		{"Row{Bal", 1, "```go\ntype Row struct {\n\tBalance uint64\n}\n```", "Row struct"},
		{"rest}", 1, "", "rest :="},
		{"Balance: rest", 1, "", ""},
		{"row.Balance", 5, "", ""},
		{"Balance uint64", 1, "```go\nBalance uint64\n```", "Balance uint64"},
		{"Global[", 1, "", ""},
		{"Sender))", 1, "", ""}, // the field of another transaction
		{"price.Set", 7, "", ""},
		{"MulDiv(\")", 1, "", ""},
		{"app\n", 1, "", ""},
	} {
		p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, sample, tc.mark, tc.skip)}
		hover, err := h.Hover(t.Context(), &lsp.HoverParams{TextDocumentPositionParams: p})
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if hover != nil {
			got = hover.Contents.Markup.Value
			if offset := offsetOf(t, sample, p.Position); offset < offsetOf(t, sample, hover.Range.Start) || offset > offsetOf(t, sample, hover.Range.End) {
				t.Errorf("%s: range %v", tc.mark, hover.Range)
			}
		}
		if !strings.HasPrefix(got, tc.hover) || tc.hover == "" && got != "" {
			t.Errorf("%s: hover %q, want %q", tc.mark, got, tc.hover)
		}
		to, err := h.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: p})
		if err != nil || (len(to) == 0) != (tc.def == "") {
			t.Fatal(tc.mark, to, err)
		}
		if tc.def != "" && (to[0].URI != uri || to[0].Range.Start != at(t, sample, tc.def, 0)) {
			t.Errorf("%s: definition %v, want %q", tc.mark, to, tc.def)
		}
	}
	if len(intrinsics) != 190 {
		t.Errorf("%d intrinsics in the table", len(intrinsics))
	}
	for _, x := range intrinsics {
		if x.signature == "" || x.effect == "" || strings.Contains(x.signature+x.effect, "](TealGo") {
			t.Errorf("%+v", x)
		}
	}
	if !strings.HasPrefix(notation, "U means uint64, ") || !strings.HasSuffix(notation, "set.") {
		t.Error(notation)
	}
}

func TestCompletion(t *testing.T) {
	complete := func(mark string, skip int, insert string) (labels []string) {
		i := strings.Index(sample, mark) + skip
		src := sample[:i] + insert + sample[i:]
		list, err := opened(t, src).Completion(t.Context(), &lsp.CompletionParams{TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: position(src, i+len(insert))}})
		if err != nil {
			t.Fatal(err)
		}
		if list != nil {
			for _, x := range list.Items {
				labels = append(labels, x.Label)
			}
		}
		return labels
	}
	for _, insert := range []string{"", "Mul"} {
		if got := complete("price.Set", 0, insert); len(got) != len(intrinsics)+7 || slices.Contains(got, "Sender") || !slices.Contains(got, "Global") || !slices.Contains(got, "MulDiv") || !slices.Contains(got, "half") || !slices.IsSorted(got) {
			t.Errorf("%q: %d names", insert, len(got))
		}
	}
	if got := complete("price.Set", 0, "avm.Mul"); len(got) != len(intrinsics) || slices.Contains(got, "half") {
		t.Errorf("%d names", len(got))
	}
	if got := strings.Join(complete("price.Set", 0, "x = app."), " "); got != "Address CallerAddress CallerID Creator ID" {
		t.Error(got)
	}
	for _, tc := range []struct {
		mark   string
		skip   int
		insert string
	}{{"MulDiv(\")", 3, ""}, {"half divides", 2, ""}, {"price.Set", 0, "row."}, {"price.Set", 0, "."}, {"9\n", 1, ""}} {
		if got := complete(tc.mark, tc.skip, tc.insert); len(got) != 0 {
			t.Errorf("%s: %d names", tc.mark, len(got))
		}
	}
}

// A file of the preview gets one error with a repair for the whole file.
func TestRewrite(t *testing.T) {
	old := "//tealgo:app version=2\npackage p\n\n//tealgo:method\nfunc who() address { return txn.Sender() }\n\n//tealgo:clear\nfunc clear() bool { return true }\n"
	h := opened(t, old)
	ask := func(list []lsp.Diagnostic) []lsp.CodeAction {
		actions, err := h.CodeAction(t.Context(), &lsp.CodeActionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Context: lsp.CodeActionContext{Diagnostics: list}})
		if err != nil {
			t.Fatal(err)
		}
		return actions
	}
	list := diagnose(t, h)
	if len(list) != 1 || len(ask(nil)) != 0 {
		t.Fatal(list)
	}
	actions := ask(list)
	if len(actions) != 1 {
		t.Fatal(actions)
	}
	fixed := apply(t, old, actions[0].Edit.Changes[uri])
	if list := diagnose(t, opened(t, fixed)); len(list) != 0 || !strings.Contains(fixed, "func Who() address { return txn.Sender }") {
		t.Error(fixed, list)
	}
}

// So does a file with the form of templates from before the release. The value of
// an address is text, as after -D.
func TestTemplateForm(t *testing.T) {
	const old = "//tealgo:app\npackage p\n\nconst payee address = Template(\"PAYEE\")\n\n//tealgo:method\nfunc Who() address { return payee }\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	h := opened(t, old)
	list := diagnose(t, h)
	if len(list) != 1 || !strings.Contains(list[0].Message, `write payee = Template[address]("PAYEE"), or run tealgo fix`) {
		t.Fatal(list)
	}
	actions, err := h.CodeAction(t.Context(), &lsp.CodeActionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Context: lsp.CodeActionContext{Diagnostics: list}})
	if err != nil || len(actions) != 1 {
		t.Fatal(actions, err)
	}
	fixed := apply(t, old, actions[0].Edit.Changes[uri])
	if want := strings.Replace(old, `payee address = Template(`, `payee = Template[address](`, 1); fixed != want {
		t.Error(fixed)
	}
	for value, want := range map[string]string{"Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA": "", "hunter2": "E_TYPE: the value of template PAYEE is no address"} {
		h := opened(t, fixed)
		if _, err := h.Initialize(t.Context(), &lsp.InitializeParams{InitializationOptions: json.RawMessage(`{"templates":{"contract.go":{"PAYEE":"` + value + `"}}}`)}); err != nil {
			t.Fatal(err)
		}
		if got := lines(t, "contract.go", fixed, diagnose(t, h)); want == "" && got != "" || !strings.Contains(got, want) || strings.Contains(got, "hunter2") {
			t.Error(got)
		}
	}
	// What the editor shows for the name, also with the type in brackets.
	hover, err := h.Hover(t.Context(), &lsp.HoverParams{TextDocumentPositionParams: lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: lsp.Position{Line: 3, Character: 25}}})
	if text, _ := json.Marshal(hover); err != nil || !strings.Contains(string(text), "**Template** ") || !strings.Contains(string(text), "[T](name literal)") {
		t.Errorf("%s %v", text, err)
	}
}

func TestFormatting(t *testing.T) {
	edit := func(src string) (string, int) {
		edits, err := opened(t, src).Formatting(t.Context(), &lsp.DocumentFormattingParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}})
		if err != nil {
			t.Fatal(err)
		}
		size := 0
		for _, e := range edits {
			size += len(e.NewText)
		}
		return apply(t, src, edits), size
	}
	messy := strings.Replace(sample, "const top uint64 = 9", "const top   uint64=9", 1)
	for _, src := range []string{messy, strings.ReplaceAll(messy, "\n", "\r\n"), strings.TrimSpace(messy), messy + "\n\n", strings.ReplaceAll(sample, "\t", ""),
		strings.Replace(sample, "//tealgo:method\n", "//tealgo:method\n// Run does it.\n", 1)} {
		want, err := format.Source([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := edit(src); got != string(want) {
			t.Errorf("got:\n%s", got)
		}
	}
	if _, size := edit(messy); size != len("const top uint64 = 9\n") {
		t.Errorf("replaced %d bytes for one line", size)
	}
	for _, src := range []string{sample, "", "package", messy + "}", strings.Replace(messy, "//tealgo:method", "//tealgo: method", 1)} {
		if got, size := edit(src); got != src || size != 0 {
			t.Errorf("edited:\n%s", got)
		}
	}
}

// watcher records what the server publishes.
type watcher struct {
	client.NopHandler
	found chan lsp.PublishDiagnosticsParams
}

func (w watcher) Diagnostics(p *lsp.PublishDiagnosticsParams) { w.found <- *p }

func (w watcher) next(t testing.TB) (int, []lsp.Diagnostic) {
	t.Helper()
	select {
	case p := <-w.found:
		if p.URI != uri {
			t.Fatal(p.URI)
		}
		if p.Version == nil {
			return 0, p.Diagnostics
		}
		return *p.Version, p.Diagnostics
	case <-time.After(20 * time.Second):
		t.Fatal("no diagnostics")
		return 0, nil
	}
}

func change(t testing.TB, c *client.Client, version int, r *lsp.Range, text string) {
	t.Helper()
	p := lsp.DidChangeTextDocumentParams{ContentChanges: []lsp.TextDocumentContentChangeEvent{{Range: r, Text: text}}}
	p.TextDocument.URI, p.TextDocument.Version = uri, version
	if err := c.Notify(t.Context(), "textDocument/didChange", p); err != nil {
		t.Fatal(err)
	}
}

func build(t testing.TB) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "tealgo-lsp")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return binary
}

// TestOrdinary keeps the server quiet in the Go files of a project, such as the
// tests of its contracts.
func TestOrdinary(t *testing.T) {
	const program, contract = "package main\n\nfunc main() {}\n", "//tealgo:app\npackage p\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	for file, c := range map[string]struct {
		text string
		want int
	}{
		"/shop/main.go":              {program, 0},
		"/shop/shop_test.go":         {program, 0},
		"/shop/testdata/a_test.go":   {contract, 0},
		"/shop/testdata/contract.go": {program, 1},
		"/shop/contract.go":          {contract, 1},
	} {
		doc, err := document.NewStore().Open(&lsp.DidOpenTextDocumentParams{TextDocument: lsp.TextDocumentItem{URI: lsp.DocumentURI("file://" + file), Text: c.text}})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := (&handler{open: document.NewStore()}).Diagnose(t.Context(), doc); err != nil || len(got) != c.want {
			t.Errorf("%s: %v %v", file, got, err)
		}
	}
}

func TestSession(t *testing.T) {
	binary, dir := build(t), t.TempDir()
	w := watcher{found: make(chan lsp.PublishDiagnosticsParams, 100)}
	var stderr strings.Builder
	c, err := client.Dial(t.Context(), client.Config{Command: []string{binary}, Dir: dir, Handler: w, Stderr: &stderr,
		Env: []string{"HOME=" + dir, "TMPDIR=" + dir}, Settings: map[string]any{"templates": map[string]any{}}})
	if err != nil {
		t.Fatal(err)
	}
	caps, _ := json.Marshal(c.Capabilities())
	for _, want := range []string{`"change":2`, `"openClose":true`, `"hoverProvider":true`, `"definitionProvider":true`,
		`"documentFormattingProvider":true`, `"triggerCharacters":["."]`, `"positionEncoding":"utf-16"`} {
		if !strings.Contains(string(caps), want) {
			t.Errorf("no %s in %s", want, caps)
		}
	}
	ctx := t.Context()
	if err := c.DidOpen(ctx, uri, "tealgo", 1, sample); err != nil {
		t.Fatal(err)
	}
	if v, found := w.next(t); v != 1 || found == nil || len(found) != 0 {
		t.Fatal(v, found)
	}
	// An incremental edit behind wide characters breaks a name, another repairs it.
	word := at(t, sample, "half(amount", 0)
	end := word
	end.Character += len("half")
	change(t, c, 2, &lsp.Range{Start: word, End: end}, "hałf")
	if v, found := w.next(t); v != 2 || len(found) != 1 || found[0].Range != (lsp.Range{Start: word, End: end}) || string(found[0].Code) != `"E_NAME"` {
		t.Fatal(v, found)
	}
	change(t, c, 3, &lsp.Range{Start: word, End: end}, "half")
	if v, found := w.next(t); v != 3 || found == nil || len(found) != 0 {
		t.Fatal("not cleared", v, found)
	}
	// The whole text at once.
	messy := strings.Replace(sample, "= 9", "=9", 1)
	change(t, c, 4, nil, messy)
	if v, found := w.next(t); v != 4 || len(found) != 0 {
		t.Fatal(v, found)
	}
	edits, err := c.Formatting(ctx, uri, lsp.FormattingOptions{TabSize: 4})
	if err != nil || apply(t, messy, edits) != sample {
		t.Fatal(edits, err)
	}
	hover, err := c.Hover(ctx, uri, at(t, messy, "MulDiv(n", 1))
	if err != nil || hover == nil || !strings.Contains(hover.Contents.Markup.Value, "INTRINSICS.md#signatures") {
		t.Fatal(hover, err)
	}
	if to, err := c.Definition(ctx, uri, at(t, messy, "half(amount", 1)); err != nil || len(to) != 1 || to[0].Range.Start != at(t, messy, "half(n", 0) {
		t.Fatal(to, err)
	}
	if list, err := c.Completion(ctx, uri, at(t, messy, "MulDiv(n", 3)); err != nil || len(list.Items) != len(intrinsics)+7 {
		t.Fatal(err)
	}
	// A document that is closed with an error loses its diagnostics.
	change(t, c, 5, nil, "//tealgo:app\npackage p\n\n//tealgo:clear\nfunc Clear() bool { return true }\n")
	if v, found := w.next(t); v != 5 || len(found) != 1 {
		t.Fatal(v, found)
	}
	if err := c.DidClose(ctx, uri); err != nil {
		t.Fatal(err)
	}
	if v, found := w.next(t); v != 0 || found == nil || len(found) != 0 {
		t.Fatal("not cleared", v, found)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if stderr.Len() != 0 {
		t.Fatal(stderr.String())
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Fatal("the server wrote files", left, err)
	}
}

func TestExitCodes(t *testing.T) {
	binary := build(t)
	frame := func(body string) string { return fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body) }
	exit := frame(`{"jsonrpc":"2.0","method":"exit"}`)
	start := frame(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"capabilities":{}}}`)
	stop := frame(`{"jsonrpc":"2.0","id":2,"method":"shutdown"}`)
	for _, tc := range []struct {
		code   int
		option []string
		send   []string // each request waits for the answer to the one before
	}{
		{0, nil, []string{start, stop, exit}},
		{1, nil, []string{start, exit}},
		{1, nil, []string{start}},
		{1, nil, []string{"Content-Length: x\r\n\r\n"}},
		{2, []string{"--help"}, nil},
	} {
		cmd := exec.Command(binary, tc.option...)
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		for _, message := range tc.send {
			_, _ = io.WriteString(in, message)
			for text, b := "", make([]byte, 4096); strings.Contains(message, `"id"`) && !strings.HasSuffix(text, "}"); {
				n, err := out.Read(b)
				if text += string(b[:n]); err != nil {
					t.Fatal(err, text)
				}
			}
		}
		_ = in.Close()
		_ = cmd.Wait()
		if got := cmd.ProcessState.ExitCode(); got != tc.code {
			t.Errorf("%q %v: exit %d, want %d", tc.send, tc.option, got, tc.code)
		}
	}
}

// slow holds back the diagnostics of the first version until it may go on.
type slow struct {
	*handler
	started, proceed chan struct{}
}

func (s slow) Diagnose(ctx context.Context, doc *document.Document) ([]lsp.Diagnostic, error) {
	list, err := s.handler.Diagnose(ctx, doc)
	if doc.Version() == 1 {
		close(s.started)
		<-s.proceed
	}
	return list, err
}

func TestStaleVersion(t *testing.T) {
	s := slow{handler: &handler{open: document.NewStore()}, started: make(chan struct{}), proceed: make(chan struct{})}
	near, far := net.Pipe()
	go func() { _ = newServer(s, s.open).Run(t.Context(), far) }()
	w := watcher{found: make(chan lsp.PublishDiagnosticsParams, 100)}
	c, err := client.Dial(t.Context(), client.Config{Handler: w, Transport: func(context.Context) (io.ReadWriteCloser, error) { return near, nil }})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.DidOpen(t.Context(), uri, "tealgo", 1, "package broken\n"); err != nil {
		t.Fatal(err)
	}
	<-s.started
	change(t, c, 2, nil, sample)
	if v, found := w.next(t); v != 2 || len(found) != 0 {
		t.Fatal(v, found)
	}
	close(s.proceed)
	select {
	case p := <-w.found:
		t.Fatal("published an old version", *p.Version, p.Diagnostics)
	case <-time.After(300 * time.Millisecond):
	}
}

// FuzzSource runs every feature on any text. Panics in the compiler count.
func FuzzSource(f *testing.F) {
	f.Add([]byte(sample), uint16(300))
	f.Add([]byte("\ufeff//tealgo:lsig\npackage p\nfunc f(a [3]"), uint16(50))
	f.Add([]byte("package p\r\nvar x = `\r\n\xff😀"), uint16(20))
	for i, name := range []string{"arrays", "budget", "escrow", "events", "inner", "remote"} {
		f.Add([]byte(read(f, "m1/testdata/"+name+".go")), uint16(500*i))
	}
	f.Fuzz(func(t *testing.T, data []byte, where uint16) {
		src := strings.ToValidUTF8(string(data), "\ufffd") // as JSON does
		h := opened(t, src)
		for _, d := range diagnose(t, h) {
			if string(d.Code) == `"internal"` {
				t.Fatal(d.Message)
			}
			start, end := offsetOf(t, src, d.Range.Start), offsetOf(t, src, d.Range.End)
			if start > end || position(src, start) != d.Range.Start || position(src, end) != d.Range.End {
				t.Fatal(d.Range)
			}
		}
		p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: position(src, len(string([]rune(src)[:min(int(where), len([]rune(src)))])))}
		if _, err := h.Hover(t.Context(), &lsp.HoverParams{TextDocumentPositionParams: p}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: p}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Completion(t.Context(), &lsp.CompletionParams{TextDocumentPositionParams: p}); err != nil {
			t.Fatal(err)
		}
		edits, err := h.Formatting(t.Context(), &lsp.DocumentFormattingParams{TextDocument: p.TextDocument})
		if err != nil {
			t.Fatal(err)
		}
		if len(edits) > 0 && builds(t, h) {
			after := opened(t, apply(t, src, edits))
			if !builds(t, after) {
				t.Fatal("formatting broke the source")
			}
		}
	})
}

func builds(t testing.TB, h *handler) bool {
	errs, _ := h.build(h.around(mustGet(t, h)), mustGet(t, h))
	return len(errs) == 0
}

func mustGet(t testing.TB, h *handler) *document.Document {
	doc, ok := h.open.Get(uri)
	if !ok {
		t.Fatal("not open")
	}
	return doc
}

// BenchmarkEdit measures a contract of 200 lines in the real process, from an edit
// to its diagnostics. The pause of 100 ms is included.
func BenchmarkEdit(b *testing.B) {
	src := read(b, "examples/testdata/exchange.go")
	w := watcher{found: make(chan lsp.PublishDiagnosticsParams, 100)}
	c, err := client.Dial(b.Context(), client.Config{Command: []string{build(b)}, Handler: w})
	if err != nil {
		b.Fatal(err)
	}
	defer c.Close()
	if err := c.DidOpen(b.Context(), uri, "tealgo", 0, src); err != nil {
		b.Fatal(err)
	}
	w.next(b)
	version, end := 0, position(src, len(src))
	b.Run("diagnostics", func(b *testing.B) {
		for b.Loop() {
			version++
			change(b, c, version, &lsp.Range{Start: end, End: end}, " ")
			if v, found := w.next(b); v != version || len(found) != 0 {
				b.Fatal(v, found)
			}
		}
	})
	word := at(b, src, "MulDiv(", 1)
	b.Run("hover", func(b *testing.B) {
		for b.Loop() {
			if x, err := c.Hover(b.Context(), uri, word); err != nil || x == nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("completion", func(b *testing.B) {
		for b.Loop() {
			if _, err := c.Completion(b.Context(), uri, word); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("formatting", func(b *testing.B) {
		for b.Loop() {
			if _, err := c.Formatting(b.Context(), uri, lsp.FormattingOptions{}); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestAVM(t *testing.T) {
	const style = "work.go:9:2: shorter-form: this counts to a constant. Repair: write for i := range 256"
	src := read(t, "m1/testdata/work.go")
	for options, want := range map[string]string{`{}`: style, `{"avm":14}`: style, `{"avm":13}`: "work.go:13:12: E_TARGET: sumhash512 is not in AVM 13"} {
		h := opened(t, src)
		if _, err := h.Initialize(t.Context(), &lsp.InitializeParams{InitializationOptions: json.RawMessage(options)}); err != nil {
			t.Fatal(err)
		}
		if got := lines(t, "work.go", src, diagnose(t, h)); got != want {
			t.Errorf("%s: %s", options, got)
		}
	}
}

func TestEmbeddedLibrary(t *testing.T) {
	const src = `//tealgo:app
package demo
import "tealgo/math"
//tealgo:readonly
func Round(n uint64) uint64 {return math.DivCeil(n,2)}
//tealgo:clear
func Clear() bool{return true}
`
	h := opened(t, src)
	if d := diagnose(t, h); len(d) != 0 {
		t.Fatal(d)
	}
	p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, "DivCeil", 1)}
	hover, err := h.Hover(t.Context(), &lsp.HoverParams{TextDocumentPositionParams: p})
	if err != nil || hover == nil || !strings.Contains(hover.Contents.Markup.Value, "func DivCeil(") {
		t.Fatal(hover, err)
	}
	if to, err := h.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: p}); err != nil || len(to) != 0 {
		t.Fatal(to, err)
	}
}

// Names of methods come from the text. Where that does not tell the type of
// the receiver, all methods with the name are given.
func TestMethodNames(t *testing.T) {
	src := "//tealgo:app\npackage p\n\ntype Leg struct{ N uint64 }\n\ntype Position struct {\n\tA    uint64\n\tLegs [2]Leg\n}\n\n" +
		"// Value sums up.\nfunc (p Position) Value(rate uint64) uint64 { return p.A*rate + p.Legs[0].Value(rate) }\n\n" +
		"// Value of a leg.\nfunc (l Leg) Value(rate uint64) uint64 { return l.N * rate }\n\nfunc (p *Position) Only() bool { p.A++; return true }\n\nvar book = BoxMap[address, Position](\"b\")\n\n" +
		"func two() (Leg, Position) { return Leg{N: 1}, Position{} }\n\n" +
		"//tealgo:method\nfunc Run(who address) uint64 {\n\ta, b := two()\n\tq := book.Must(who)\n\tAssert(q.Only())\n\treturn a.Value(1) + b.Value(2) + q.Value(3) + Leg{N: 2}.Value(4)\n}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	h := opened(t, src)
	if found := diagnose(t, h); len(found) != 0 {
		t.Fatal(lines(t, "p.go", src, found))
	}
	const whole, leg = "func (p Position) Value(rate uint64) uint64\n```\n\nValue sums up.", "func (l Leg) Value(rate uint64) uint64\n```\n\nValue of a leg."
	for _, tc := range []struct {
		mark  string
		skip  int
		hover []string
		def   []string
	}{
		{"q.Value", 3, []string{whole}, []string{"Value(rate uint64) uint64 { return p.A"}},
		{"q.Only", 3, []string{"func (p *Position) Only() bool"}, []string{"Only() bool"}},
		{"Leg{N: 2}.Value", 11, []string{leg}, []string{"Value(rate uint64) uint64 { return l.N"}},
		{"p.Legs[0].Value", 11, []string{leg}, []string{"Value(rate uint64) uint64 { return l.N"}},
		{"Value(rate uint64) uint64 { return l", 1, []string{leg}, []string{"Value(rate uint64) uint64 { return l.N"}},
		{"a.Value", 3, []string{whole, leg}, []string{"Value(rate uint64) uint64 { return p.A", "Value(rate uint64) uint64 { return l.N"}},
		{"p.Legs[0]", 3, nil, nil}, // a field
	} {
		p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, tc.mark, tc.skip)}
		hover, err := h.Hover(t.Context(), &lsp.HoverParams{TextDocumentPositionParams: p})
		if err != nil || (hover == nil) != (tc.hover == nil) {
			t.Fatal(tc.mark, hover, err)
		}
		for _, text := range []string{whole, leg} {
			if hover != nil && tc.mark != "q.Only" && strings.Contains(hover.Contents.Markup.Value, text) != slices.Contains(tc.hover, text) {
				t.Error(tc.mark, hover.Contents.Markup.Value)
			}
		}
		to, err := h.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: p})
		if err != nil || len(to) != len(tc.def) {
			t.Fatal(tc.mark, to, err)
		}
		for i, def := range tc.def {
			if to[i].URI != uri || to[i].Range.Start != at(t, src, def, 0) {
				t.Error(tc.mark, to[i], def)
			}
		}
	}
	for insert, want := range map[string]string{"q.": "Only Value", "q.Va": "Only Value", "Leg{N: 1}.": "Only Value", "x = who.": "", "a.": "Only Value", "rate.": "Only Value"} {
		i := strings.Index(src, "Assert(q")
		list, err := opened(t, src[:i]+insert+"\n\t"+src[i:]).Completion(t.Context(), &lsp.CompletionParams{TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: position(src[:i]+insert, i+len(insert))}})
		if err != nil {
			t.Fatal(err)
		}
		var labels []string
		for _, x := range list.Items {
			labels = append(labels, x.Label)
		}
		if got := strings.Join(labels, " "); got != want {
			t.Errorf("%s: %q, want %q", insert, got, want)
		}
	}
	stored := strings.Replace(src, "q.Only()", "book.Must(who).Only()", 1)
	if got := lines(t, "p.go", stored, diagnose(t, opened(t, stored))); !strings.HasPrefix(got, "p.go:27:9: E_TYPE: Only changes its receiver, but book is in storage: ") {
		t.Error(got)
	}
	src = strings.Replace(src, "q.Only()", "q.Only", 1)
	if got := lines(t, "p.go", src, diagnose(t, opened(t, src))); !strings.HasPrefix(got, "p.go:27:11: E_TYPE: Only is a method of Position and can only be called") {
		t.Error(got)
	}
}

// The names that an else if declares again lead to its own declaration.
func TestNamesDeclaredAgain(t *testing.T) {
	src := "//tealgo:app\npackage p\n\ntype Leg struct{ N uint64 }\n\nfunc (l Leg) Long() uint64 { return l.N }\n\ntype State uint64\n\nfunc (s State) Short() uint64 { return uint64(s) }\n\n" +
		"var legs = BoxMap[address, Leg](\"l\")\nvar states = BoxMap[address, State](\"s\")\n\n" +
		"//tealgo:method\nfunc Run(who address) uint64 {\n\tif v, ok := legs.Get(who); ok {\n\t\treturn v.N + 1\n\t} else if v, ok := states.Get(who); ok {\n\t\treturn uint64(v) + 2\n\t} else if v := v + 3; v > 9 {\n\t\treturn v.Short() + 4\n\t} else {\n\t\tAssert(!ok)\n\t\treturn uint64(v) + 5\n\t}\n}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	h := opened(t, src)
	if found := diagnose(t, h); len(found) != 0 {
		t.Fatal(lines(t, "p.go", src, found))
	}
	for _, tc := range []struct{ mark, def string }{
		{"v.N + 1", "v, ok := legs"},
		{"ok {\n\t\treturn v.N", "ok := legs"},
		{"v) + 2", "v, ok := states"},
		{"ok {\n\t\treturn uint64", "ok := states"},
		{"v + 3", "v, ok := states"},
		{"v > 9", "v := v + 3"},
		{"v.Short", "v := v + 3"},
		{"v) + 5", "v := v + 3"},
		{"ok)\n", "ok := states"},
		{"v := v", "v := v + 3"},
	} {
		p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, tc.mark, 0)}
		to, err := h.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: p})
		if err != nil || len(to) != 1 || to[0].Range.Start != at(t, src, tc.def, 0) {
			t.Error(tc.mark, to, err)
		}
	}
	// Hover and completion know the type of a name from its own declaration.
	src = strings.NewReplacer("legs.Get(who); ok", "legs.Must(who), on(who); ok", "states.Get(who); ok", "states.Must(who), on(who); ok", "v := v + 3; v > 9", "v := legs.Must(who); on(who)", "v.Short() + 4", "v.Long() + 4", "uint64(v) + 5", "v.N + 5", "uint64(v) + 2", "v.Short() + 2").Replace(src) +
		"\nfunc on(who address) bool { _, ok := legs.Get(who); return ok }\n"
	h = opened(t, src)
	if found := diagnose(t, h); len(found) != 0 {
		t.Fatal(lines(t, "p.go", src, found))
	}
	for mark, want := range map[string]string{"v.N + 1": "Long", "v.Short() + 2": "Short", "v.Long() + 4": "Long", "v.N + 5": "Long"} {
		p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, mark, 2)}
		list, err := h.Completion(t.Context(), &lsp.CompletionParams{TextDocumentPositionParams: p})
		if err != nil || len(list.Items) != 1 || list.Items[0].Label != want {
			t.Error(mark, list, err)
		}
		if strings.HasPrefix(mark, "v.N") {
			continue // a field
		}
		hover, err := h.Hover(t.Context(), &lsp.HoverParams{TextDocumentPositionParams: p})
		if err != nil || hover == nil || !strings.Contains(hover.Contents.Markup.Value, ") "+want+"() uint64") {
			t.Error(mark, hover, err)
		}
	}
}

func TestGenericNames(t *testing.T) {
	src := "//tealgo:app\npackage p\n\ntype Number interface{ ~uint64 | ~uint8 }\n\ntype State uint64\n\nfunc (s State) Next() State { return s + 1 }\n\n" +
		"// larger is the larger one.\nfunc larger[T Number](a, b T) T {\n\tif a > b {\n\t\treturn a\n\t}\n\treturn b\n}\n\n" +
		"//tealgo:method\nfunc Run(s State, x uint64) uint64 {\n\ts = larger(s, 3).Next()\n\treturn larger[uint64](x, 3)\n}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	h := opened(t, src)
	if found := diagnose(t, h); len(found) != 0 {
		t.Fatal(lines(t, "p.go", src, found))
	}
	const function = "```go\nfunc larger[T Number](a, b T) T\n```\n\nlarger is the larger one.\n"
	for _, tc := range []struct {
		mark, hover, def string
		skip             int
	}{
		{"larger(s", function, "larger[T", 1},
		{"larger[uint64]", function, "larger[T", 1},
		{"T {", "```go\nT Number\n```\n\n", "T Number", 0},
		{"Number](", "```go\ntype Number interface{ ~uint64 | ~uint8 }\n```\n\n", "Number interface", 1},
		{"Next()\n", "```go\nfunc (s State) Next() State\n```\n\n", "Next() State", 1},
	} {
		p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, tc.mark, tc.skip)}
		hover, err := h.Hover(t.Context(), &lsp.HoverParams{TextDocumentPositionParams: p})
		if err != nil || hover == nil || hover.Contents.Markup.Value != tc.hover {
			t.Error(tc.mark, hover, err)
		}
		to, err := h.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: p})
		if err != nil || len(to) != 1 || to[0].Range.Start != at(t, src, tc.def, 0) {
			t.Error(tc.mark, to, err)
		}
	}
	list, err := h.Completion(t.Context(), &lsp.CompletionParams{TextDocumentPositionParams: lsp.TextDocumentPositionParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, "larger(s", 3)}})
	if err != nil || !slices.ContainsFunc(list.Items, func(x lsp.CompletionItem) bool { return x.Label == "larger" }) {
		t.Error(list, err)
	}
	bad := strings.Replace(src, "~uint8", "bool", 1)
	if got := lines(t, "p.go", bad, diagnose(t, opened(t, bad))); !strings.HasPrefix(got, "p.go:12:7: E_TYPE: operator > is not defined on T, when T is bool") {
		t.Error(got)
	}
}

// The index of a loop with a start and a step leads to its declaration, and
// what such a loop and a wide bit operator refuse stands at the right place.
func TestLoopIndex(t *testing.T) {
	src := "//tealgo:app\npackage p\n\n//tealgo:method\nfunc Run(x uint64, w uint256) uint256 {\n\tfor i := x; i < 80; i += 8 {\n\t\tw ^= Narrow[uint256](i)\n\t}\n\treturn ^w &^ 7\n}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	h := opened(t, src)
	if found := diagnose(t, h); len(found) != 0 {
		t.Fatal(lines(t, "p.go", src, found))
	}
	for _, mark := range []string{"i < 80", "i += 8", "i)\n"} {
		p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, mark, 0)}
		to, err := h.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: p})
		if err != nil || len(to) != 1 || to[0].Range.Start != at(t, src, "i := x", 0) {
			t.Error(mark, to, err)
		}
	}
	for _, tc := range [][3]string{
		{"i += 8", "i += x", "p.go:6:27: E_TYPE: the step of a loop is a constant"},
		{"i += 8", "i--", "p.go:6:22: E_SYNTAX: a loop with an index counts up"},
		{"return ^w &^ 7", "b := Big(w)\n\treturn Narrow[uint256](b & b)", "p.go:10:27: E_TYPE: operator & is not defined on biguint, whose values have no fixed length: use BytesAnd"},
	} {
		bad := strings.Replace(src, tc[0], tc[1], 1)
		if got := lines(t, "p.go", bad, diagnose(t, opened(t, bad))); !strings.HasPrefix(got, tc[2]) {
			t.Error(got)
		}
	}
}

// Names in bare blocks and in groups of storage lead to their own lines, and
// the errors of these forms stand where the build has them.
func TestBlocksAndGroups(t *testing.T) {
	const src = `//tealgo:app global=1,0
package p

var (
	// paid is the sum.
	paid = Global[uint64]("p")
	rows = BoxMap[uint64, uint64]("r")
)

//tealgo:method
func Run(s string) string {
	{
		part := bytes(s)[0]
		Assert(part >= 'a')
	}
	{
		part := paid + 1
		paid += part
	}
	for range 3 {
		rows[paid] = stringBytesLen(s)
	}
	return string("ok")
}

func stringBytesLen(s string) uint64 { return len(StringBytes("ALGO")) + len(s) }

//tealgo:clear
func Clear() bool { return true }
`
	h := opened(t, src)
	if got := diagnose(t, h); len(got) != 0 {
		t.Fatal(got)
	}
	for _, tc := range []struct {
		mark string
		skip int
		to   string
	}{
		{"part >= 'a'", 0, "part := bytes"},
		{"+= part", 3, "part := paid"},
		{"paid += part", 0, "paid = Global"},
		{"rows[paid]", 0, "rows = BoxMap"},
	} {
		p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, tc.mark, tc.skip)}
		to, err := h.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: p})
		if err != nil || len(to) != 1 || to[0].Range.Start != at(t, src, tc.to, 0) {
			t.Error(tc.mark, to, err)
		}
	}
	p := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, "paid += part", 0)}
	hover, err := h.Hover(t.Context(), &lsp.HoverParams{TextDocumentPositionParams: p})
	if text, _ := json.Marshal(hover); err != nil || !strings.Contains(string(text), "var paid = Global") {
		t.Error(string(text), err)
	}
	list, err := h.Completion(t.Context(), &lsp.CompletionParams{TextDocumentPositionParams: p})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"paid", "rows", "StringBytes"} {
		if !slices.ContainsFunc(list.Items, func(x lsp.CompletionItem) bool { return x.Label == name }) {
			t.Error("no completion", name)
		}
	}
	for _, tc := range [][3]string{
		{"range 3", "range s", "p.go:20:12: E_TYPE: cannot range over string"},
		{"part >= 'a'", "part >= '€'", "p.go:14:18: E_TYPE: literal does not fit byte"},
		{`string("ok")`, "string(len(s))", "p.go:23:16: E_TYPE: string(x) of a uint64 would be the character with that number"},
		{"paid += part", "part := part\n\t\tpaid += part", "p.go:18:3: E_NAME: no new variable"},
		{"\trows = BoxMap[uint64, uint64](\"r\")", "\trows = 5", "p.go:7:9: E_SYNTAX: package variables can only declare storage"},
	} {
		bad := strings.Replace(src, tc[0], tc[1], 1)
		if got := lines(t, "p.go", bad, diagnose(t, opened(t, bad))); !strings.HasPrefix(got, tc[2]) {
			t.Error(got)
		}
	}
}

// Findings are warnings and hints are information, both with the repair.
func TestVetDiagnostics(t *testing.T) {
	src := "//tealgo:app global=1,0\npackage p\nvar n = Global[uint64](\"n\")\n//tealgo:create\nfunc Create() {}\n//tealgo:clear\nfunc Clear() bool { return true }\n" +
		"//tealgo:method\nfunc F(to address) { itxn.Submit(itxn.Payment{Receiver: to, Amount: 5, Fee: 0}) }\n//tealgo:method\nfunc G(x uint64) { n = x }\n"
	list := diagnose(t, opened(t, src))
	if len(list) != 2 {
		t.Fatalf("%+v", list)
	}
	for i, want := range []struct {
		code, mark string
		severity   lsp.DiagnosticSeverity
	}{{`"payout-address"`, "Receiver: to", lsp.SeverityWarning}, {`"open-write"`, "n = x", lsp.SeverityInformation}} {
		d := list[i]
		if string(d.Code) != want.code || *d.Severity != want.severity || !strings.Contains(d.Message, "Repair: ") || d.CodeDescription.Href != site+"VET.md#rules" ||
			d.Range.Start != at(t, src, want.mark, 0) {
			t.Errorf("%+v", d)
		}
	}
	// Hints on style are fainter and come last.
	styled := strings.Replace(src, "{ n = x }", "{ n = n + x }", 1)
	if list = diagnose(t, opened(t, styled)); len(list) != 2 || string(list[1].Code) != `"shorter-form"` || *list[1].Severity != lsp.SeverityHint ||
		list[1].CodeDescription.Href != site+"VET.md#style" || !strings.HasSuffix(list[1].Message, "Repair: write n += x") {
		t.Errorf("%+v", list)
	}
	// Errors come first, and alone.
	if list = diagnose(t, opened(t, strings.Replace(src, "n = x", "m = x", 1))); len(list) != 1 || *list[0].Severity != lsp.SeverityError {
		t.Errorf("%+v", list)
	}
}

// A second name leads to the methods of its type, and a type over a record has
// the fields of that.
func TestMethodsBehindNames(t *testing.T) {
	src := "//tealgo:app\npackage p\n\ntype Leg struct{ N uint64 }\n\ntype Seat = Leg\ntype Bench = Seat\n\ntype Row struct{ Legs [2]Seat }\ntype Line Row\n\nfunc (l Leg) Value() uint64 { return l.N }\n\nfunc (l Line) Value() uint64 { return l.Legs[0].Value() }\n\n" +
		"//tealgo:method\nfunc Run(x uint64) uint64 {\n\tb := Bench{N: x}\n\tline := Line{}\n\treturn b.Value() + line.Value()\n}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	h := opened(t, src)
	if found := diagnose(t, h); len(found) != 0 {
		t.Fatal(lines(t, "p.go", src, found))
	}
	for mark, def := range map[string]string{"b.Value": "Value() uint64 { return l.N", "Legs[0].Value": "Value() uint64 { return l.N", "line.Value": "Value() uint64 { return l.Legs"} {
		to, err := h.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: lsp.TextDocumentPositionParams{
			TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, src, mark, len(mark)-2)}})
		if err != nil || len(to) != 1 || to[0].Range.Start != at(t, src, def, 0) {
			t.Error(mark, to, err)
		}
	}
	// A circle ends too.
	circle := strings.Replace(src, "type Seat = Leg", "type Seat = Bench", 1)
	if _, err := opened(t, circle).Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: lsp.TextDocumentPositionParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: at(t, circle, "b.Value", 3)}}); err != nil {
		t.Error(err)
	}
}
