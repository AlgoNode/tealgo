package compiler

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestStandardLibrary(t *testing.T) {
	src, err := os.ReadFile("../stdlib/testdata/exercise.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []int{13, 14} {
		for _, plain := range []bool{false, true} {
			a, err := BuildWith("exercise.go", src, Options{AVM: v, Plain: plain})
			if err != nil {
				t.Fatal(v, plain, err)
			}
			var m struct {
				Imports         []struct{ Name, Package, SHA256 string }
				ExportedScratch []int
			}
			if err = json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
				t.Fatal(err)
			}
			if len(m.Imports) != 13 || !slices.Equal(m.ExportedScratch, []int{11, 12, 13, 14, 15, 16, 17, 18, 19, 20}) {
				t.Fatal(m)
			}
			for _, f := range m.Imports {
				data, err := os.ReadFile("../" + f.Name)
				if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != f.SHA256 {
					t.Fatal(f, err)
				}
				if !slices.Contains([]string{"access", "math", "bin", "guard", "send", "fixed", "arc200", "arcs", "ledger", "smartasa", "smartasaclient"}, strings.TrimPrefix(f.Package, "tealgo/")) { // our own
					if problems := notice(string(data), "../stdlib"); len(problems) != 0 {
						t.Error(f.Name, problems)
					}
				}
			}
			teal := string(a.Files["approval.teal"])
			for _, op := range []string{"falcon_verify", "ed25519verify_bare", "vrf_verify", "sha3_256", "sha512_256", "bitlen", "itxn_submit", "AssetClawback", "AssetSender", "ConfigAssetReserve"} {
				if !strings.Contains(teal, op) {
					t.Errorf("missing %s", op)
				}
			}
		}
	}
}

// together is a contract that calls the exported functions of all packages with
// their own parameters and has every exported record in its interface. All of
// them are more than fits a program, so a package that declares no variable and
// no type has only one call.
func together(t *testing.T) (source string, packages int) {
	files, err := filepath.Glob("../stdlib/_src/*.go")
	if err != nil || len(files) < 21 {
		t.Fatal(files, err)
	}
	var imports, methods strings.Builder
	n := 0
	method := func(params, results, body string) {
		n++
		fmt.Fprintf(&methods, "//tealgo:method\nfunc M%d(%s) %s {\n%s\n}\n", n, params, results, body)
	}
	for _, file := range files {
		set := token.NewFileSet()
		f, err := parser.ParseFile(set, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		name := f.Name.Name
		fmt.Fprintf(&imports, "import \"tealgo/%s\"\n", name)
		own, plain := map[string]bool{}, true
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok {
				plain = plain && g.Tok != token.VAR && g.Tok != token.TYPE
				for _, s := range g.Specs {
					if s, ok := s.(*ast.TypeSpec); ok {
						own[s.Name.Name] = true
						if _, ok := s.Type.(*ast.StructType); ok && s.Name.IsExported() {
							method("v "+name+"."+s.Name.Name, name+"."+s.Name.Name, "return v")
						}
					}
				}
			}
		}
		for _, d := range f.Decls {
			d, ok := d.(*ast.FuncDecl)
			if !ok || !d.Name.IsExported() {
				continue
			}
			// The text of a type in the contract, where a type parameter is a uint64.
			generic := map[string]bool{}
			if d.Type.TypeParams != nil {
				for _, p := range d.Type.TypeParams.List {
					for _, id := range p.Names {
						generic[id.Name] = true
					}
				}
			}
			text := func(e ast.Expr) string {
				var out strings.Builder
				if err := printer.Fprint(&out, set, e); err != nil {
					t.Fatal(err)
				}
				switch s := out.String(); {
				case generic[s]:
					return "uint64"
				case own[s]:
					return name + "." + s
				default:
					return s
				}
			}
			var params, args, results []string
			for _, p := range d.Type.Params.List {
				for _, id := range p.Names {
					params, args = append(params, id.Name+" "+text(p.Type)), append(args, id.Name)
				}
			}
			body := name + "." + d.Name.Name + "(" + strings.Join(args, ", ") + ")"
			if d.Type.Results != nil {
				body = "return " + body
				for _, r := range d.Type.Results.List {
					results = append(results, text(r.Type))
				}
			}
			method(strings.Join(params, ", "), "("+strings.Join(results, ", ")+")", body)
			if plain {
				break
			}
		}
	}
	return "//tealgo:app global=6,11 extra=3\npackage together\n" + imports.String() + methods.String() + tail, len(files)
}

// TestLibraryTogether builds all packages in one contract. A contract cannot
// rename what a package declares, so keys, boxes, codes and records of all
// packages need different names. A new package is in the contract by itself.
func TestLibraryTogether(t *testing.T) {
	source, packages := together(t)
	for _, v := range []int{13, 14} {
		a, err := BuildWith("together.go", []byte(source), Options{AVM: v})
		if err != nil {
			t.Fatal(v, err)
		}
		var m struct {
			Imports             []struct{ Name string }
			OverlappingPrefixes [][]string
		}
		if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
			t.Fatal(err)
		}
		if len(m.Imports) != packages {
			t.Errorf("%d packages of %d", len(m.Imports), packages)
		}
		if len(m.OverlappingPrefixes) != 0 {
			t.Error("maps of the library share prefixes:", m.OverlappingPrefixes)
		}
	}
}

func TestLibraryBoundary(t *testing.T) {
	for _, tc := range []struct{ path, expr, want string }{
		{"tealgo/unknown", "a.A()", "unknown standard package"},
		{"tealgo/../math", "a.Min(1,2)", "E_INPUT"},
		{"tealgo/asa", "a.Create(100,1,AsString(\"n\"),AsString(\"s\"))", "E_READONLY"},
	} {
		src := app + "import a \"" + tc.path + "\"\n" + strings.Replace(fmt.Sprintf(ending, tc.expr), "tealgo:method", "tealgo:readonly", 1)
		if _, err := Build("c.go", []byte(src)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Error(tc, err)
		}
	}
	// Keep module-local packages under a module such as tealgo/shop usable.
	m := module("x/x.go", lib+"x\nfunc Value() uint64{return 3}")
	m.Path = "tealgo/shop"
	if _, err := BuildWith("c.go", []byte(app+"import \"tealgo/shop/x\"\n"+fmt.Sprintf(ending, "x.Value()")), Options{Module: m}); err != nil {
		t.Fatal(err)
	}
	// An unused function such as GCD must add neither code nor budget: the program
	// is the one with the called function alone.
	for _, tc := range []struct{ library, call, alone string }{
		{"math", "Average(3,5)", "Average(a,b uint64) uint64{return (a & b)+((a ^ b)>>1)}"},
		{"fixed", "MulFloor(global.GroupSize,5,3)", "MulFloor(a, b, scale uint64) uint64{Assert(scale > 0); return MulDiv(a,b,scale)}"},
		{"guard", "NoRekey(txn)", "NoRekey(member txn) { Assert(member.RekeyTo == Zero()) }"},
		{"send", "Payment(txn.Sender,1,0)", "Payment(to address, amount, fee uint64) {itxn.Submit(itxn.Payment{Receiver:to,Amount:amount,Fee:fee})}"},
	} {
		body := "//tealgo:method\nfunc Run() uint64 {\n%s\nreturn 1\n}\n" + tail
		if tc.library == "math" || tc.library == "fixed" {
			body = strings.Replace(body, "\nreturn 1", "", 1)
			body = strings.Replace(body, "%s", "return %s", 1)
		}
		with := mustBuild(t, app+"import \"tealgo/"+tc.library+"\"\n"+fmt.Sprintf(body, tc.library+"."+tc.call))
		small := func(s string) string { return strings.ToLower(s[:1]) + s[1:] } // in a contract
		alone := mustBuild(t, app+"func "+small(tc.alone)+"\n"+fmt.Sprintf(body, small(tc.call)))
		if !bytes.Equal(with.Files["approval.bin"], alone.Files["approval.bin"]) {
			t.Error("the import changed the program", tc)
		}
	}
}

func thousands(n int) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}
	return fmt.Sprintf("%d,%03d", n/1000, n%1000)
}

// Keep a checkout-independent price probe. These are whole-route upper
// bounds, including the same router and the same three uint64 parameters.
// docs/STDLIB.md must have the same numbers.
func TestLibraryPrices(t *testing.T) {
	data, err := os.ReadFile("../docs/STDLIB.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]string{}
	for _, table := range strings.Split(string(data), "| Helper | v13 / v14 | Bytes |")[1:] {
		table, _, _ = strings.Cut(table, "\n\n")
		for _, line := range strings.Split(table, "\n")[2:] {
			cells := strings.Split(line, " | ")
			for _, name := range strings.Split(strings.Trim(cells[0], "| `"), "), ") {
				name, _, _ = strings.Cut(name, "(")
				if rows[name] != "" {
					t.Error(name, "has two prices")
				}
				rows[name] = cells[1] + " | " + cells[2]
			}
		}
	}
	// What stands before the return, by the name of a row.
	before := map[string]string{
		"guard.NoRekey": "guard.NoRekey(Group(a))", "guard.Payment": "guard.Payment(Group(a), txn.Sender, Zero(), b)", "guard.AssetTransfer": "guard.AssetTransfer(Group(a), txn.Sender, Zero(), b, d)",
		"closing.Asset": "closing.Asset(a, txn.Sender, b)", "closing.Account": "closing.Account(txn.Sender, b)",
		"send.Payment": "send.Payment(txn.Sender, b, d)", "send.Asset": "send.Asset(a, txn.Sender, b, d)"}
	result := map[string]string{ // of these the method returns the value
		"fixed.MulFloor": "fixed.MulFloor(a,b,d)", "fixed.MulCeil": "fixed.MulCeil(a,b,d)", "fixed.DivFloor": "fixed.DivFloor(a,b,d)", "fixed.DivCeil": "fixed.DivCeil(a,b,d)",
		"fixed.Rescale": "fixed.Rescale(a,b,d,fixed.Ceil)", "ExtractUint64": "ExtractUint64(Itob(a),b)", "Btoi": "Btoi(Extract(Itob(a),b,8))",
		"SizeOf[T]": "SizeOf[[9]address]()", "Selector": "Btoi(Selector(Probe))", "FromHex": "Btoi(FromHex(\"0102030405060708\"))", "FromBase32": "Btoi(FromBase32(\"AEBAGBAFAYDQQ\"))",
		"FromBase64": "Btoi(FromBase64(\"AQIDBAUGBwg=\"))", "DecodeLog[T]": "DecodeLog[uint64](FromHex(\"151f7c75\")+Itob(a))"}
	exprs := []string{"a", "Min(a,b)", "Max(a,b)", "Clamp(a,b,d)", "AbsDiff(a,b)", "Average(a,b)", "DivCeil(a,b)", "MulDivCeil(a,b,d)", "MulDivRound(a,b,d)", "Pow10(a)", "Log2(a)", "SqrtCeil(a)", "GCD(a,b)"}
	if len(rows) != len(exprs)+len(before)+len(result) {
		t.Fatal(len(rows), rows)
	}
	exprs = append(exprs, slices.Sorted(maps.Keys(before))...)
	for _, expr := range append(exprs, slices.Sorted(maps.Keys(result))...) {
		src := app
		name, _, _ := strings.Cut(expr, "(")
		var costs, sizes []string
		mark, first := "readonly", ""
		switch library, _, qualified := strings.Cut(name, "."); {
		case qualified:
			src += "import \"tealgo/" + library + "\"\n"
			if library == "send" || library == "closing" {
				mark = "method"
			}
			fallthrough
		case result[name] != "":
			if expr = result[name]; expr == "" {
				expr, first = "a", before[name]+"\n"
			}
		case expr != "a":
			src += "import \"tealgo/math\"\n"
			expr = "math." + expr
		}
		src += "//tealgo:" + mark + "\nfunc Probe(a,b,d uint64) uint64{\n" + first + "return " + expr + "\n}\n//tealgo:clear\nfunc Clear()bool{return true}\n"
		for _, v := range []int{13, 14} {
			a, err := BuildWith("probe.go", []byte(src), Options{AVM: v})
			if err != nil {
				t.Fatal(err)
			}
			var m struct {
				Routes []struct {
					Resources struct{ Cost json.RawMessage }
				}
			}
			if err = json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
				t.Fatal(err)
			}
			t.Logf("v%d %s%s cost %s approval %d", v, first, expr, m.Routes[0].Resources.Cost, a.Size["approval"])
			var cost int
			if err = json.Unmarshal(m.Routes[0].Resources.Cost, &cost); err != nil {
				t.Fatal(err)
			}
			costs, sizes = append(costs, thousands(cost)), append(sizes, thousands(a.Size["approval"]))
		}
		if name == "a" {
			name = "Return a"
		}
		size := sizes[0]
		if sizes[1] != size {
			size += " / " + sizes[1]
		}
		if want := strings.Join(costs, " / ") + " | " + size; rows[name] != want {
			t.Errorf("docs/STDLIB.md has %q for %s, not %q", rows[name], name, want)
		}
	}
}
