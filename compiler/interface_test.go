package compiler

import (
	"bytes"
	"crypto/sha512"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode"
)

// logsOf writes a Log of the selector of every method in the source.
func logsOf(r *Remote) (string, int) {
	file, err := parser.ParseFile(token.NewFileSet(), "", r.Source, 0)
	if err != nil {
		return "", -1
	}
	var logs strings.Builder
	n := 0
	ast.Inspect(file, func(node ast.Node) bool {
		if s, ok := node.(*ast.TypeSpec); ok {
			if t, ok := s.Type.(*ast.InterfaceType); ok {
				for _, m := range t.Methods.List {
					fmt.Fprintf(&logs, "\tLog(Selector(%s.%s.%s))\n", r.Package, s.Name.Name, m.Names[0].Name)
					n++
				}
			}
		}
		return true
	})
	return logs.String(), n
}

// wholeInterface builds a contract that imports the package and logs the
// selector of every method. All of them must be in the program.
func wholeInterface(r *Remote) (*Artifact, error) {
	logs, n := logsOf(r)
	if n != len(r.Methods) {
		return nil, fmt.Errorf("%d methods in the source, %d in the list", n, len(r.Methods))
	}
	contract := fmt.Sprintf("//tealgo:app\npackage c\n\nimport %q\n\n//tealgo:method\nfunc Run() {\n%s}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n",
		"example.com/m/"+r.Package, logs)
	a, err := BuildWith("c.go", []byte(contract), Options{Module: module(r.Package+"/x.go", string(r.Source))})
	if err != nil {
		return nil, err
	}
	for _, m := range r.Methods {
		sum := sha512.Sum512_256([]byte(m))
		if !bytes.Contains(a.Files["approval.bin"], sum[:4]) {
			return nil, fmt.Errorf("no selector of %s", m)
		}
	}
	return a, nil
}

// TestInterfaceOfOwnFiles goes from every contract here to its ARC-56 file and
// back to declarations.
func TestInterfaceOfOwnFiles(t *testing.T) {
	var done atomic.Int32
	library, err := filepath.Glob("../stdlib/testdata/*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range append(contracts(t), library...) {
		t.Run(filepath.Base(name), func(t *testing.T) {
			t.Parallel()
			src, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			a, err := BuildWith(name, src, Options{Module: ModuleOf(name)})
			if err != nil || a.Files["contract.arc56.json"] == nil {
				return // packages, signature programs and those that need templates
			}
			r, err := Interface(a.Files["contract.arc56.json"], InterfaceOptions{})
			if err != nil {
				if !strings.Contains(err.Error(), "lists no methods") {
					t.Error(err)
				}
				return
			}
			if len(r.Omitted) > 0 {
				t.Errorf("left out %v", r.Omitted)
			}
			if _, err := wholeInterface(r); err != nil {
				t.Errorf("%v\n%s", err, r.Source)
			}
			done.Add(1)
		})
	}
	t.Cleanup(func() {
		if n := done.Load(); n < 20 {
			t.Errorf("only %d contracts", n)
		}
	})
}

const shopFile = `{"name":"Shop v2","desc":"Sells things.\n//tealgo:app version=2",
"structs":{"Quote":[{"name":"price","type":"uint64"},{"name":"open","type":"bool"},{"name":"seller","type":"Person"}],
 "Person":[{"name":"type","type":"address"},{"name":"tags","type":"byte[4][]"}],
 "Nested":[{"name":"a b","type":[{"name":"x","type":"uint8"},{"name":"y","type":"(uint64,string)"}]}],
 "Loop":[{"name":"next","type":"Loop[]"}]},
"methods":[
{"name":"quote","desc":"Price of an item.","readonly":true,"args":[{"name":"item","type":"uint64","desc":"which\none"}],"returns":{"type":"(uint64,bool,(address,byte[4][]))","struct":"Quote"}},
{"name":"buy","args":[{"name":"type","type":"pay"},{"type":"uint64"},{"name":"arg2","type":"account"}],"returns":{"type":"(uint64,bool)"}},
{"name":"buy","args":[],"returns":{"type":"void"}},
{"name":"put","args":[{"name":"n","type":"((uint8,(uint64,string)))","struct":"Nested"},{"name":"data","type":"byte[]"},{"name":"list","type":"(uint64,bool)[3]"}],"returns":{"type":"void"},"actions":{"create":[],"call":["OptIn"]}},
{"name":"wrong","args":[{"name":"q","type":"(uint64,bool)","struct":"Quote"}],"returns":{"type":"void"}},
{"name":"loop","args":[{"name":"q","type":"uint64","struct":"Loop"}],"returns":{"type":"void"}},
{"name":"signed","args":[{"type":"int64"}],"returns":{"type":"void"}},
{"name":"range","args":[],"returns":{"type":"void"}},
{"name":"lib.f","args":[],"returns":{"type":"void"}},
{"name":"x() uint64\n}\n//tealgo:method\nfunc Evil","args":[],"returns":{"type":"void"}},
{"name":"y","args":[{"type":"uint64) uint64; z("}],"returns":{"type":"void"}}]}`

func TestRemoteSource(t *testing.T) {
	r, err := Interface([]byte(shopFile), InterfaceOptions{Source: "shop.json"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wholeInterface(r); err != nil {
		t.Fatalf("%v\n%s", err, r.Source)
	}
	text := string(r.Source)
	for _, want := range []string{
		"\npackage shopv2\n", "// Sells things.\n// //tealgo:app version=2\n", "type ShopV2 interface {", "type ShopV22 interface {\n\tBuy()\n}",
		"\t// Price of an item.\n\t// Readonly.\n\t// item: which\n\t// one\n\tQuote(item uint64) Quote\n",
		"\tBuy(arg1 pay, arg2 uint64, arg3 account) (uint64, bool)\n", "\t// Set OnCompletion to 1 (OptIn).\n\tPut(n Nested, data bytes, list [3]PutList)\n",
		"type Quote struct {\n\tprice  uint64\n\topen   bool\n\tseller Person\n}", "type Person struct {\n\tF1   address\n\ttags [][4]byte\n}",
		"\tWrong(q PutList)\n", "\tLoop(q uint64)\n", "\tRange()\n", "//   - lib.f()void: Go cannot declare",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q", want)
		}
	}
	if len(r.Methods) != 7 || len(r.Omitted) != 4 {
		t.Errorf("%d methods, left out %q", len(r.Methods), r.Omitted)
	}
	if t.Failed() {
		t.Log(text)
	}

	r, err = Interface([]byte(shopFile), InterfaceOptions{Name: "Kiosk", Methods: []string{"quote", "buy()void"}})
	if err != nil || !slices.Equal(r.Methods, []string{"quote(uint64)(uint64,bool,(address,byte[4][]))", "buy()void"}) || strings.Contains(string(r.Source), "Nested") {
		t.Fatal(err, r)
	}
	for _, c := range []struct {
		file, want string
		options    InterfaceOptions
	}{
		{shopFile, "the file has no method sell", InterfaceOptions{Methods: []string{"sell"}}},
		{shopFile, "signed(int64)void: ", InterfaceOptions{Methods: []string{"signed"}}},
		{shopFile, "cannot name an interface", InterfaceOptions{Name: "shop"}},
		{shopFile, "cannot name an interface", InterfaceOptions{Name: "Global"}},
		{"[]", "not an ARC-56 or ARC-4 file", InterfaceOptions{}},
		{`{"name":"x"}`, "lists no methods", InterfaceOptions{}},
		{`{"name":"x","methods":[{"name":"a b","args":[]}]}`, "no method can be declared", InterfaceOptions{}},
		{`{"methods":[{"name":"f","args":[{"type":"` + strings.Repeat("(", 5000) + "uint64" + strings.Repeat(")", 5000) + `"}]}]}`, "no method can be declared", InterfaceOptions{}},
	} {
		if _, err := Interface([]byte(c.file), c.options); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("want %q, got %v", c.want, err)
		}
	}
}

// TestRandomRemoteSource makes files with awkward names and types. What is
// written must always compile to the selectors of the file.
func TestRandomRemoteSource(t *testing.T) {
	names := []string{"a", "A", "type", "range", "len", "txn", "Global", "Raw", "uint64", "a b", "_", "__x", "x-y", "9", "", "Fee", "\u00e9t\u00e9",
		"a\n}", "//tealgo:app", "Quote", "Quote2", "QuoteRecord", "Assert", "string", "app", "Probe__", "itxn", "init", "main", "clear"}
	base := []string{"uint64", "uint8", "byte", "bool", "address", "string", "uint256", "uint24", "ufixed64x2", "int64", "account", "asset", "pay", "txn", "void", "A", ""}
	var written, left atomic.Int64
	t.Cleanup(func() {
		if t.Logf("%d methods written, %d left out", written.Load(), left.Load()); written.Load() < 500 || left.Load() < 500 {
			t.Error("the files are too much alike")
		}
	})
	for part := range uint64(8) {
		t.Run(fmt.Sprint(part), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewPCG(part, 1))
			pick := func(list []string) string { return list[r.IntN(len(list))] }
			var kind func(int) string
			kind = func(depth int) string {
				switch n := r.IntN(10); {
				case depth > 3 || n < 6:
					return pick(base)
				case n < 7:
					return kind(depth+1) + "[]"
				case n < 8:
					return kind(depth+1) + "[" + fmt.Sprint(r.IntN(4)) + "]"
				default:
					out := make([]string, 1+r.IntN(3))
					for i := range out {
						out[i] = kind(depth + 1)
					}
					return "(" + strings.Join(out, ",") + ")"
				}
			}
			value := func(names, structs []string) object {
				v := object{"name": pick(names), "type": kind(0), "desc": pick(names)}
				if r.IntN(4) == 0 {
					v["struct"] = pick(structs)
				}
				return v
			}
			for range 100 {
				structs := object{}
				for range r.IntN(5) {
					var fields []object
					for range 1 + r.IntN(4) {
						f := object{"name": pick(names), "type": kind(1)}
						if r.IntN(3) == 0 {
							f["type"] = pick(names)
						}
						fields = append(fields, f)
					}
					structs[pick(names)] = fields
				}
				var methods []object
				for range 1 + r.IntN(8) {
					var args []object
					for range r.IntN(4) {
						args = append(args, value(names, names))
					}
					methods = append(methods, object{"name": pick(names), "desc": pick(names), "args": args, "returns": value(names, names)})
				}
				data, err := encode(object{"name": pick(names), "structs": structs, "methods": methods})
				if err != nil {
					t.Fatal(err)
				}
				out, err := Interface(data, InterfaceOptions{})
				if err != nil {
					if !strings.Contains(err.Error(), "no method can be declared") {
						t.Errorf("%v\n%s", err, data)
					}
					continue
				}
				written.Add(int64(len(out.Methods)))
				left.Add(int64(len(out.Omitted)))
				if _, err := wholeInterface(out); err != nil {
					t.Fatalf("%v\n%s\n%s", err, data, out.Source)
				}
			}
		})
	}
}

// TestDeepInterface has structs that multiply their size, with and without a
// mistake at the bottom.
func TestDeepInterface(t *testing.T) {
	for _, last := range []string{"uint64", "S0"} {
		var structs []string
		for i := range 15 {
			field := fmt.Sprintf(`{"name":"x","type":"S%d"}`, i+1)
			if i == 14 {
				field = `{"name":"x","type":"` + last + `"}`
			}
			structs = append(structs, fmt.Sprintf(`"S%d":[%s]`, i, strings.Repeat(field+",", 19)+field))
		}
		file := `{"name":"Deep","structs":{` + strings.Join(structs, ",") + `},"methods":[{"name":"f","args":[{"name":"a","type":"S0"}],"returns":{"type":"void"}},{"name":"g","args":[],"returns":{"type":"void"}}]}`
		start := time.Now()
		r, err := Interface([]byte(file), InterfaceOptions{})
		if err != nil || len(r.Methods) != 1 || time.Since(start) > 5*time.Second {
			t.Errorf("%s: %v, %v, %v", last, r, err, time.Since(start))
		}
	}
}

// TestHostileInterface has files whose strings try to leave their comment or
// their name. The source then has only a package with interfaces and records,
// and no directive or build constraint that the file asked for.
func TestHostileInterface(t *testing.T) {
	hostile := []string{"a\nfunc init() { panic(1) }", "*/\nimport \"os\"\n/*", "\n//tealgo:app", "\r//go:embed x", "+build ignore", "\n+build ignore\n\n", "go:build ignore", "\u2028type X int", "}\ntype Y struct{", "`", "\"", "\\", "\x00", "\x1b[2J", "\u202ex",
		"//go:build ignore", "a b", "", "_", "type", "Calc", "name=x", "add name=other", "add\n//tealgo:method name=other", "tealgo:package"}
	r := rand.New(rand.NewPCG(56, 1))
	text := func() string {
		out := hostile[r.IntN(len(hostile))]
		for r.IntN(3) == 0 {
			out += hostile[r.IntN(len(hostile))]
		}
		return out
	}
	mostly := func(honest ...string) string {
		if r.IntN(12) == 0 {
			return text()
		}
		return honest[r.IntN(len(honest))]
	}
	made := 0
	for range 600 {
		structs := object{}
		for range r.IntN(3) {
			structs[text()] = []object{{"name": text(), "type": mostly("uint64", "bool", "byte[]", "(uint64,string)")}, {"name": text(), "type": []object{{"name": text(), "type": mostly("address", "uint8")}}}}
		}
		var methods []object
		for range 1 + r.IntN(3) {
			methods = append(methods, object{"name": mostly("add", "Sub", "_x", "type", "a_b"), "desc": text(), "readonly": r.IntN(2) == 0, "actions": object{"create": []string{text()}, "call": []string{text()}},
				"args": []object{{"name": text(), "desc": text(), "type": mostly("uint64", "pay", "(bool,bool)"), "struct": text()}}, "returns": object{"type": mostly("void", "uint64", "(uint64,bool)"), "desc": text()}})
		}
		data, err := encode(object{"name": text(), "desc": text(), "structs": structs, "methods": methods})
		if err != nil {
			t.Fatal(err)
		}
		out, err := Interface(data, InterfaceOptions{Source: text()})
		if err != nil {
			continue
		}
		made++
		f, err := parser.ParseFile(token.NewFileSet(), "a.go", out.Source, parser.ParseComments)
		if err != nil {
			t.Fatalf("%v\n%s", err, out.Source)
		}
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.TYPE {
				t.Fatalf("a declaration %T\n%s", d, out.Source)
			}
			for _, s := range g.Specs {
				switch s.(*ast.TypeSpec).Type.(type) {
				case *ast.InterfaceType, *ast.StructType:
				default:
					t.Fatalf("a type that is no interface or record\n%s", out.Source)
				}
			}
		}
		for _, group := range f.Comments {
			for _, c := range group.List {
				directive := !strings.HasPrefix(c.Text, "// ") && !strings.HasPrefix(c.Text, "//\t") && c.Text != "//" // gofmt writes the tab
				method, named := strings.CutPrefix(c.Text, "//tealgo:method name=")
				named = named && slices.ContainsFunc(methods, func(m object) bool { return m["name"] == method })
				if directive && !named && c.Text != "//tealgo:package" || constraint.IsPlusBuild(c.Text) || strings.ContainsFunc(strings.TrimPrefix(c.Text, "//\t"), func(r rune) bool { return !unicode.IsPrint(r) }) {
					t.Fatalf("a comment %q\n%s\n%s", c.Text, data, out.Source)
				}
			}
		}
	}
	if made < 200 {
		t.Error("only", made, "files")
	}
}

// A struct can have any name, also that of a built-in operation or of what the
// trial of a method declares.
func TestInterfaceStructNames(t *testing.T) {
	for _, name := range []string{"Run", "Clear", "Probe", "Probe__", "Probe_Run", "Probe_Clear", "Approve", "Contract", "Shop", "Selector", "Assert", "Global", "Program", "Itob",
		"avm", "Avm", "txn", "Txn", "bytes", "Bool", "struct", "x", "_", "9"} {
		file, err := json.Marshal(map[string]any{
			"name":    "Shop",
			"structs": map[string]any{name: []any{map[string]string{"name": "a", "type": "uint64"}, map[string]string{"name": "b", "type": "address"}}},
			"methods": []any{map[string]any{"name": "pay", "args": []any{map[string]string{"name": "x", "type": "(uint64,address)", "struct": name}}, "returns": map[string]string{"type": "void"}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		r, err := Interface(file, InterfaceOptions{})
		if err != nil || len(r.Omitted) > 0 || !slices.Equal(r.Methods, []string{"pay((uint64,address))void"}) {
			t.Errorf("%s: %v %v", name, err, r)
			continue
		}
		if (name == "Run" || name == "Clear") && !strings.Contains(string(r.Source), "type "+name+" struct") {
			t.Errorf("%s has another name\n%s", name, r.Source)
		}
	}
}
