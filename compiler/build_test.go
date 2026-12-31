package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	_ "github.com/AlgoNode/tealgo/internal/nofallback"
)

func mustBuild(t *testing.T, src string) *Artifact {
	t.Helper()
	a, err := BuildWith("contract.go", []byte(src), Options{Module: shared})
	if err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
	return a
}

func TestDeterministic(t *testing.T) {
	for _, name := range contracts(t) {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		first, err := BuildWith(name, src, Options{Module: shared})
		if err != nil {
			t.Fatal(err)
		}
		t.Run(filepath.Base(name), func(t *testing.T) {
			t.Parallel()
			for range 5 {
				// The directory and the call order must not reach the output.
				again, err := BuildWith("/elsewhere/"+filepath.Base(name), src, Options{Module: shared})
				if err != nil || again.IR != first.IR || !reflect.DeepEqual(again.Files, first.Files) {
					t.Fatal("unstable build", name, err)
				}
			}
		})
	}
}

func TestMessageOnlyInMap(t *testing.T) {
	with, without := mustBuild(t, inBody("Assert(on, \"näme\")")), mustBuild(t, inBody("Assert(on)"))
	if !bytes.Equal(with.Files["approval.teal"], without.Files["approval.teal"]) {
		t.Fatal("message changed the program")
	}
	if n := strings.Count(string(with.Files["approval.map.json"]), `"message":"näme"`); n != 1 {
		t.Fatal("message rows", n)
	}
}

// A declared function hides the short built-in but never its avm spelling.
func TestSourceNameHidesBuiltin(t *testing.T) {
	// The optimizer would put the function in place of its call.
	a, err := BuildWith("contract.go", []byte(head+"func min(n uint64) uint64 { return n + 1 }\n//tealgo:method\nfunc Run(x uint64) uint64 {\nLog(Itob(avm.min(x, 5)))\nreturn min(6)\n}"+tail), Options{Plain: true})
	if err != nil {
		t.Fatal(err)
	}
	text := string(a.Files["approval.teal"])
	if !strings.Contains(text, "callsub f_min") || !strings.Contains(text, "\nselect\n") {
		t.Fatal(text)
	}
}

func TestShorthandEqualsFullForm(t *testing.T) {
	long := strings.NewReplacer("//tealgo:create", "//tealgo:method create NoOp", "//tealgo:method\n", "//tealgo:method call NoOp\n", "//tealgo:readonly", "//tealgo:method call NoOp readonly")
	src := head + "//tealgo:create\nfunc A() {}\n//tealgo:method\nfunc B(x uint64) {}\n//tealgo:readonly\nfunc C() uint64 { return 1 }" + tail
	short, full := mustBuild(t, src), mustBuild(t, long.Replace(src))
	if long.Replace(src) == src || !bytes.Equal(short.Files["approval.teal"], full.Files["approval.teal"]) || !reflect.DeepEqual(routes(t, short), routes(t, full)) {
		t.Fatal("shorthand differs")
	}
}

func routes(t *testing.T, a *Artifact) any { return parsed(t, a)["routes"] }

func parsed(t *testing.T, a *Artifact) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSchema(t *testing.T) {
	vars := "var a = Global[uint64](\"a\")\nvar b = Global[bytes](\"b\")\nvar c = Global[address](\"c\")\nvar d = Local[uint64](\"a\")\n"
	for _, tc := range []struct{ app, want string }{
		{"", `{"global":{"explicit":false,"minimum":{"bytes":2,"uint":1},"reserved":{"bytes":2,"uint":1}},"local":{"explicit":false,"minimum":{"bytes":0,"uint":1},"reserved":{"bytes":0,"uint":1}}}`},
		{" global=57,7", `{"global":{"explicit":true,"minimum":{"bytes":2,"uint":1},"reserved":{"bytes":7,"uint":57}},"local":{"explicit":false,"minimum":{"bytes":0,"uint":1},"reserved":{"bytes":0,"uint":1}}}`},
	} {
		a := mustBuild(t, "//tealgo:app"+tc.app+"\npackage p\n"+vars+route+tail)
		got, err := json.Marshal(parsed(t, a)["schema"])
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: %s", tc.app, got)
		}
	}
}

// The rows of a map cover the program without gaps, follow the listing and point
// into the source. Only stores of helper parameters belong to no source text.
func TestMapCoversProgram(t *testing.T) {
	mapCovers(t, "../examples/testdata/stations.go", "../examples/testdata/pledges.go", "../m1/testdata/values.go", "../m1/testdata/headeronly.go")
}

func mapCovers(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		a := mustBuild(t, string(src))
		for _, part := range []string{"approval", "clear"} {
			var m struct {
				Imports []struct {
					Name  string
					Start int
				}
				Instructions []struct {
					PC                       [2]int
					Line, Start, End, Origin int
					Synthetic                string
				}
			}
			if err := json.Unmarshal(a.Files[part+".map.json"], &m); err != nil {
				t.Fatal(err)
			}
			// The packages of the library stand behind the contract.
			end := len(src)
			for _, i := range m.Imports {
				text, err := os.ReadFile("../" + i.Name)
				if err != nil {
					t.Fatal(err)
				}
				end = i.Start + len(text)
			}
			next, pc, origins := 0, 1, 0
			for i, text := range strings.Split(strings.TrimSpace(string(a.Files[part+".teal"])), "\n") {
				if strings.HasPrefix(text, "#") || strings.HasSuffix(text, ":") {
					continue
				}
				r := m.Instructions[next]
				next++
				if r.PC[0] != pc || r.PC[1] <= pc || r.Line != i+1 || r.Origin > origins ||
					r.End > end || r.Start >= r.End && r.Synthetic != "parameters" {
					t.Fatalf("%s %s line %d %q maps to %+v", name, part, i+1, text, r)
				}
				pc, origins = r.PC[1], max(origins, r.Origin+1)
			}
			if next != len(m.Instructions) || pc != len(a.Files[part+".bin"]) || pc != a.Size[part] {
				t.Fatalf("%s %s: map ends at %d", name, part, pc)
			}
		}
	}
}

func TestBinariesInManifest(t *testing.T) {
	a := mustBuild(t, inBody("Assert(on)"))
	bin := a.Files["approval.bin"]
	if bin[0] != 14 || !bytes.Equal(a.Files["clear.bin"], []byte{14, 0x81, 1, 0x43}) {
		t.Fatalf("%x %x", bin, a.Files["clear.bin"])
	}
	files := parsed(t, a)["files"].(map[string]any)
	if len(files) != 7 || files["approval.bin"] != digest(bin) {
		t.Fatal(files)
	}
}

func TestManifestFacts(t *testing.T) {
	table, err := os.ReadFile("avm/v14.tsv")
	if err != nil {
		t.Fatal(err)
	}
	m := parsed(t, mustBuild(t, inBody("ScratchPut(200, 1)\nScratchPut(7, 1)\nLog(Itob(ScratchGet[uint64](200)))")))
	if m["table"] != digest(table) || m["pages"] != 1.0 || !reflect.DeepEqual(m["exportedScratch"], []any{7.0, 200.0}) {
		t.Error(m["table"], m["pages"], m["exportedScratch"])
	}
	// Helpers count if a program calls them, also through others.
	helpers := "func low() uint64 { return ScratchGet[uint64](3) }\nfunc mid(v uint64) { ScratchPut(5, v + low()) }\nfunc idle() { ScratchPut(9, 1) }\n"
	src := strings.Replace(inBody("mid(x)\nmid(x)"), "func helper", helpers+"func helper", 1)
	src = strings.Replace(src, "func Clear() bool {", "func Clear() bool { ScratchPut(4, low())\n", 1)
	if m := parsed(t, mustBuild(t, src)); !reflect.DeepEqual(m["exportedScratch"], []any{3.0, 4.0, 5.0}) {
		t.Error(m["exportedScratch"])
	}
	if m := parsed(t, mustBuild(t, inBody("Assert(on)"))); m["exportedScratch"] != nil {
		t.Error(m["exportedScratch"])
	}
}

// A message whose assertion needs no code keeps its place in the source.
func TestRemovedAssertion(t *testing.T) {
	src := inBody("Assert(x > 5, \"once\")\nAssert(x > 5, \"twice\")\nAssert(1 < 2, \"never\")")
	var m struct{ Instructions []map[string]any }
	if err := json.Unmarshal(mustBuild(t, src).Files["approval.map.json"], &m); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, r := range m.Instructions {
		if text, ok := r["message"].(string); ok {
			_, code := r["pc"]
			found[text] = code
			if at := strings.Index(src, "Assert(x > 5, \"twice\")"); text == "twice" && r["start"] != float64(at) {
				t.Fatal("wrong place", r)
			}
		}
	}
	if !reflect.DeepEqual(found, map[string]bool{"once": true, "twice": false, "never": false}) {
		t.Fatal(found)
	}
}

// A passed assertion says nothing about a later value of the variable, also not
// in another block. The proof would notice.
func TestAssertionAfterWrite(t *testing.T) {
	a := mustBuild(t, inBody("y := x * x\nLog(Itob(y))\nif on {\nAssert(y > 5, \"old\")\ny = Btoi(data)\nif x > 3 {\nAssert(y > 5, \"new\")\nLog(data)\n}\n}\nLog(Itob(y))"))
	if teal := string(a.Files["approval.teal"]); strings.Count(teal, "\n>\nassert") != 2 {
		t.Fatal(teal)
	}
}

// More constants than a pool can index, and more waiting values than the stack
// instructions can reach. Every build proves its own code.
func TestOptimizerLimits(t *testing.T) {
	var ints, texts, deep strings.Builder
	for i := range 300 {
		for range 5 {
			fmt.Fprintf(&ints, "Log(Itob(%d))\n", 1<<20+i)
			fmt.Fprintf(&texts, "Log(\"%04d\")\n", i)
		}
	}
	for _, body := range []string{ints.String(), texts.String()} {
		code := string(mustBuild(t, strings.Replace(inBody(body), "//tealgo:app", "//tealgo:app extra=3", 1)).Files["approval.teal"])
		if !strings.Contains(code, "c 255\n") || strings.Contains(code, "c 256\n") {
			t.Fatal("pool of the wrong size")
		}
	}
	sum := "0"
	for i := range 200 {
		fmt.Fprintf(&deep, "v%d := global.OpcodeBudget\n", i)
		sum = fmt.Sprintf("(v%d %% (%s + 1))", i, sum)
	}
	mustBuild(t, inBody(deep.String()+"Log(Itob("+sum+"))"))
}

func TestOptimizerNeverGrows(t *testing.T) {
	for _, name := range contracts(t) {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		small := mustBuild(t, string(src)).Size
		plain, err := BuildWith(name, src, Options{Plain: true, Module: shared})
		if err != nil {
			if strings.Contains(err.Error(), "E_SIZE") {
				continue // it fits only with the optimizer
			}
			t.Fatal(err)
		}
		sizes := plain.Size
		if small["approval"]+small["program"] >= sizes["approval"]+sizes["program"] || small["clear"] > sizes["clear"] {
			t.Error(name, small, sizes)
		}
		if bytes.Contains(plain.Files["manifest.json"], []byte(`"optimize":0`)) == bytes.Contains(mustBuild(t, string(src)).Files["manifest.json"], []byte(`"optimize"`)) {
			t.Error(name, "the manifest does not tell the levels apart")
		}
	}
}

// mustPlain builds without the optimizer, which can inline what a test reads.
func mustPlain(t *testing.T, src string) *Artifact {
	t.Helper()
	a, err := BuildWith("contract.go", []byte(src), Options{Plain: true})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// The proof must follow loops of any length, with and without effects.
func TestLongLoops(t *testing.T) {
	for _, body := range []string{
		"for i := range 1000000 {\nLog(Itob(i))\n}",
		"for i := range 1000000 {\nx = x ^ i\n}\nLog(Itob(x))",
		"for i := range 3000 {\nx = x ^ i\n}\nLog(Itob(x))",
		"for i := range 1000 {\nfor j := 0; j < 1000; j++ {\nif x&j == i {\nx = x ^ j\n}\n}\n}",
		// The bound of the index stays known after the first round.
		"words := Decode[[5]bytes](data)\nfor i, v := range words {\nwords[i] = v + tag\n}\nLog(Encode(words))",
	} {
		mustBuild(t, inBody(body))
	}
}
