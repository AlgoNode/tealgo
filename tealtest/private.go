package tealtest

import (
	"encoding/base64"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/front"
)

// public has the genesis hashes of the networks of Algorand that anybody can
// use. The entries of BuildPrivate refuse calls there.
var public = map[string]string{
	"MainNet": "wGHE2Pwdvd7S12BL5FaOP20EGYesN73ktiC1qzkkit8=",
	"TestNet": "SGO1GKSzyE7IEPItTxCByw9x8FmnrCDexi9/cOUJOiI=",
	"BetaNet": "mFgazF+2uRS1tMiL9dsj01hJGySEmPN28B/TjjvpVW0=",
	"FNet":    "kUt08LxeVAAGHnh4JoAoAMM9ql/hBwSoiFtlnKNeOxA=",
}

// BuildPrivate is BuildWith for tests of functions that clients cannot call. It
// gives each function of the list a method: "fee" becomes private_fee, and
// "Position.Value" becomes private_Position_Value with the receiver as its
// first argument. If the receiver is a pointer, its new value is the first
// result. A biguint is an argument or a result of type []byte.
//
// The methods stand behind the source in memory, the file and its own build
// stay as they are. The program is for tests only: on a public network each of
// these methods fails.
func BuildPrivate(t testing.TB, path string, options compiler.Options, functions ...string) *Contract {
	t.Helper()
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if source, err = withEntries(path, source, options.AVM, functions); err != nil {
		t.Fatal(err)
	}
	options.Vet = false // its findings about the added methods would mean nothing
	for {
		_, err := compile(path, source, options)
		more := roomier(source, err)
		if more == nil {
			break
		}
		source = more
	}
	c := build(t, path, source, options)
	c.tests = true
	return c
}

// appLine is the directive of a contract up to its number of extra pages.
var appLine = regexp.MustCompile(`(?m)^(//tealgo:app(?: global=\S+)?(?: local=\S+)?)(?: extra=(\d))?`)

// roomier gives a source another page, if a build failed because its methods
// need more than the directive reserves. Else it returns nil.
func roomier(source []byte, err error) []byte {
	var list front.Errors
	at := appLine.FindSubmatchIndex(source)
	if !errors.As(err, &list) || list[0].ID != "E_SIZE" || at == nil {
		return nil
	}
	extra := 0
	if at[4] >= 0 {
		extra = int(source[at[4]] - '0')
	}
	if extra >= front.MaxExtra {
		return nil
	}
	return slices.Concat(source[:at[3]], fmt.Appendf(nil, " extra=%d", extra+1), source[at[1]:])
}

// withEntries adds a method for each function, and one function that all of
// them call first.
func withEntries(path string, source []byte, version int, functions []string) ([]byte, error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, path, source, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	text := func(n ast.Node) string {
		return string(source[files.Position(n.Pos()).Offset:files.Position(n.End()).Offset])
	}
	found, names := map[string]*ast.FuncDecl{}, []string{}
	for _, d := range file.Decls {
		f, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		name := f.Name.Name
		if f.Recv != nil {
			name = strings.TrimPrefix(text(f.Recv.List[0].Type), "*") + "." + name
		}
		if f.Doc != nil && slices.ContainsFunc(f.Doc.List, func(c *ast.Comment) bool { return strings.HasPrefix(c.Text, "//tealgo:router") }) {
			return nil, fmt.Errorf("%s decides itself which calls it takes (//tealgo:router), so no method can be added", path)
		}
		if f.Recv != nil || !f.Name.IsExported() {
			found[name], names = f, append(names, name)
		}
	}
	out := strings.Builder{}
	out.Write(source)
	out.WriteString("\n\n// Added by tealtest.BuildPrivate, for tests only.\n\nfunc tealtestOnly() {\n\there := global.GenesisHash\n")
	for _, network := range []string{"MainNet", "TestNet", "BetaNet", "FNet"} {
		hash, err := base64.StdEncoding.DecodeString(public[network])
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&out, "\tAssert(here != %s, \"this program is for tests, not for %s\")\n", quoted(hash), network)
	}
	out.WriteString("}\n")
	for _, name := range functions {
		f := found[name]
		if f == nil {
			return nil, fmt.Errorf("%s has no private function %q, only %s", path, name, strings.Join(names, ", "))
		}
		if f.Type.TypeParams != nil {
			return nil, fmt.Errorf("%s: %s has type parameters. Write a function that calls it with a type and test that one", path, name)
		}
		entry(&out, name, f, version, text)
	}
	return []byte(out.String()), nil
}

// entry writes the method for one function.
func entry(out *strings.Builder, name string, f *ast.FuncDecl, version int, text func(ast.Node) string) {
	var params, args, types, results, values, checks []string
	add := func(kind string) {
		arg := "tealtest" + strconv.Itoa(len(params))
		params = append(params, arg+" "+wire(kind))
		if view := map[string]string{"biguint": "avm.BigBytes", "legacyuint": "avm.LegacyBytes"}[kind]; view != "" {
			if version == 13 { // else the compiler sees numbers that are too long for it
				checks = append(checks, fmt.Sprintf("\tAssert(len(%s) <= 64, \"AVM 13 calculates with 64 bytes at most\")\n", arg))
			}
			arg = view + "(" + arg + ")"
		}
		args = append(args, arg)
	}
	call := name
	if f.Recv != nil {
		kind := text(f.Recv.List[0].Type)
		add(strings.TrimPrefix(kind, "*"))
		if strings.HasPrefix(kind, "*") {
			types, values = append(types, kind[1:]), append(values, args[0])
		}
		call = args[0] + "." + f.Name.Name
	}
	for _, p := range f.Type.Params.List {
		for range max(1, len(p.Names)) {
			add(text(p.Type))
		}
	}
	if f.Recv != nil {
		args = args[1:]
	}
	call += "(" + strings.Join(args, ", ") + ")"
	if f.Type.Results != nil {
		for _, r := range f.Type.Results.List {
			for range max(1, len(r.Names)) {
				kind, value := text(r.Type), "result"+strconv.Itoa(len(results))
				results, types = append(results, value), append(types, wire(kind))
				if wire(kind) != kind {
					value = "avm.Magnitude(" + value + ")"
				}
				values = append(values, value)
			}
		}
		call = strings.Join(results, ", ") + " := " + call
	}
	method := strings.ReplaceAll(name, ".", "_")
	fmt.Fprintf(out, "\n//tealgo:method name=private_%s\nfunc Private_%[1]s(%s) (%s) {\n\ttealtestOnly()\n%s\t%s\n", method, strings.Join(params, ", "), strings.Join(types, ", "), strings.Join(checks, ""), call)
	if len(values) > 0 {
		fmt.Fprintf(out, "\treturn %s\n", strings.Join(values, ", "))
	}
	out.WriteString("}\n")
}

// wire is the type that a client can pass for a type of a private function.
func wire(kind string) string {
	if kind == "biguint" || kind == "legacyuint" {
		return "bytes"
	}
	return kind
}

// quoted writes bytes as a text of a source.
func quoted(b []byte) string {
	s := `"`
	for _, c := range b {
		s += fmt.Sprintf(`\x%02x`, c)
	}
	return s + `"`
}
