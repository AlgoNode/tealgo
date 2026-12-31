package compiler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/front"
)

// declared is a contract with some declarations and a method.
func declared(top, body string) string {
	return "//tealgo:app global=8,8 local=1,1\npackage p\ntype Row struct { N uint64; Text string; On bool; Who address }\n" +
		"type Pair struct { A uint64; B uint64 }\nfunc two() (uint64, bytes) { return 1, \"\" }\nfunc next(from uint64) uint64 { Log(Itob(from)); return from + 1 }\n" + top +
		"\n//tealgo:method\nfunc Run(x uint64, y uint64, small uint8, wide uint256, who address, data bytes, on bool) {\n" + body + "\n}\n" + tail
}

// levels are the builds in which a form and its long form must be equal.
var levels = []Options{{AVM: 14}, {AVM: 14, Plain: true}, {AVM: 13}, {AVM: 13, Plain: true}}

// same requires two sources to give the same programs in every build.
func same(t *testing.T, name, short, long string) {
	t.Helper()
	if short == long {
		t.Fatalf("%s: equal sources", name)
	}
	for _, o := range levels {
		a, err := BuildWith("p.go", []byte(short), o)
		if err != nil {
			t.Errorf("%s, AVM %d: %v\n%s", name, o.AVM, err, short)
			return
		}
		b, err := BuildWith("p.go", []byte(long), o)
		if err != nil {
			t.Errorf("%s, long form, AVM %d: %v\n%s", name, o.AVM, err, long)
			return
		}
		for _, file := range []string{"approval.bin", "clear.bin"} {
			if !bytes.Equal(a.Files[file], b.Files[file]) {
				t.Errorf("%s, AVM %d, plain %v: %s differs\n%s\n--- long form\n%s", name, o.AVM, o.Plain, file, a.Files["approval.teal"], b.Files["approval.teal"])
				return
			}
		}
	}
}

// Every form of the section "Declarations" gives the bytes of its long form.
func TestDeclarationsEqualLongForm(t *testing.T) {
	const state = "type State uint64\n"
	const row = "Row{N: 0, Text: AsString(\"\"), On: false, Who: Zero()}"
	for _, tc := range []struct{ name, top, body, longTop, longBody string }{
		{"iota", "const (\nA uint64 = iota\nB\n_\nD\n)", "Log(Itob(A) + Itob(B) + Itob(D))",
			"const A uint64 = 0\nconst B uint64 = 1\nconst D uint64 = 3", ""},
		{"repeated expression", "const (\nA uint64 = 1 << (10 * iota)\nB\nC\nX, Y uint64 = iota, iota * 10\nZ, W\n)", "Log(Itob(A) + Itob(B) + Itob(C) + Itob(X) + Itob(Y) + Itob(Z) + Itob(W))",
			"const A uint64 = 1\nconst B uint64 = 1024\nconst C uint64 = 1048576\nconst X uint64 = 3\nconst Y uint64 = 30\nconst Z uint64 = 4\nconst W uint64 = 40", ""},
		{"operators", "const A uint64 = (7 + 5) * 3 / 5 % 4 - 1\nconst B uint64 = 0xf0 | 0x0f & 0x3c ^ 1\nconst C uint256 = 1 << 255 >> 3\nconst D uint8 = 300 - 100\nconst E uint8 = ^uint8(1)", "Log(Itob(A) + Itob(B) + Encode(C) + Encode(D) + Encode(E))",
			"const A uint64 = 2\nconst B uint64 = 253\nconst C uint256 = 0x1000000000000000000000000000000000000000000000000000000000000000\nconst D uint8 = 200\nconst E uint8 = 254", ""},
		{"constants in any order", "const A uint64 = B + 1\nconst B = C * 2\nconst C uint64 = 20", "Log(Itob(A))", "const A uint64 = 41", ""},
		{"exact on the way", "const big = 1 << 200\nconst A uint64 = big >> 190", "Log(Itob(A))", "const A uint64 = 1024", ""},
		{"constants without a type", "const n = 5\nconst text = \"abc\"\nconst yes = true\nconst huge = 1 << 100",
			"Assert(on == yes, text)\nLog(text + Itob(n))\n_ = small == n\n_ = n < wide\n_ = wide == huge\nfor i := range n { Log(Itob(i)) }\nfor i := 0; i < n; i++ { Log(Itob(i)) }\nx = n\nlist := [2]uint8{n, small}\nLog(Encode(list))\nLog(txn.ApplicationArgs[n])",
			"", "Assert(on == true, \"abc\")\nLog(\"abc\" + Itob(5))\n_ = small == 5\n_ = 5 < wide\n_ = wide == 0x10000000000000000000000000\nfor i := range 5 { Log(Itob(i)) }\nfor i := 0; i < 5; i++ { Log(Itob(i)) }\nx = 5\nlist := [2]uint8{5, small}\nLog(Encode(list))\nLog(txn.ApplicationArgs[5])"},
		{"decimal constant", "const rate = 1.25\nconst rate2 ufixed64x2 = rate", "p := FromScaled[ufixed64x2](x)\nAssert(p < rate && p != rate2)", "", "p := FromScaled[ufixed64x2](x)\nAssert(p < 1.25 && p != 1.25)"},
		{"constant key", "const key = \"k\"\nvar slot = Global[uint64](key)", "slot.Set(x)", "var slot = Global[uint64](\"k\")", ""},

		{"named type", state + "const (\nIdle State = iota\nBusy\n)\nfunc step(s State) State { if s == Idle { return Busy }; return s + 1 }",
			"s := State(x)\ns = step(s)\nif s > 3 { s = s << 1 | Busy }\nLog(Itob(uint64(s)))\nLog(Itob(uint64(^s) + y))",
			"func step(s uint64) uint64 { if s == 0 { return 1 }; return s + 1 }", "s := x\ns = step(s)\nif s > 3 { s = s << 1 | 1 }\nLog(Itob(s))\nLog(Itob(^s + y))"},
		{"named type in a switch", state + "const Idle State = 0\nconst Busy State = 1", "switch State(x) {\ncase Idle:\nLog(\"a\")\ncase Busy + 1:\nLog(\"b\")\ncase 7:\nLog(\"c\")\ncase State(8):\nLog(\"d\")\ndefault:\nLog(\"e\")\n}",
			"", "switch x {\ncase 0:\nLog(\"a\")\ncase 2:\nLog(\"b\")\ncase 7:\nLog(\"c\")\ncase 8:\nLog(\"d\")\ndefault:\nLog(\"e\")\n}"},
		{"named type in values", state + "type Small uint8\ntype Job struct { S State; T Small; All [3]State; More []Small }",
			"j := Job{S: State(x), T: Small(small), All: [3]State{1, 2, State(y)}, More: []Small{3}}\nj.S = j.All[2]\nj.All[1] = j.S + 1\nj.More = append(j.More, 4)\nrest, last := Pop(j.More)\nj.T = last\nj.More = rest\nfor i, s := range j.All { Log(Itob(uint64(s) + i)) }\nLog(Encode(j))\nk := Decode[Job](data)\nLog(Encode(k.All))",
			"type Job struct { S uint64; T uint8; All [3]uint64; More []uint8 }",
			"j := Job{S: x, T: small, All: [3]uint64{1, 2, y}, More: []uint8{3}}\nj.S = j.All[2]\nj.All[1] = j.S + 1\nj.More = append(j.More, 4)\nrest, last := Pop(j.More)\nj.T = last\nj.More = rest\nfor i, s := range j.All { Log(Itob(s + i)) }\nLog(Encode(j))\nk := Decode[Job](data)\nLog(Encode(k.All))"},
		{"named type in storage", state + "var now = Global[State](\"s\")\nvar per = Local[State](\"l\")\nvar jobs = BoxMap[State, State](\"j\")\nvar list = Box[[4]State](\"b\")\nvar held = GlobalMap[State, State](\"h\")",
			"s, ok := now.Get()\nAssert(ok)\nnow.Set(s + 1)\n_ = now.GetOr(4)\nper.Set(who, now.Must())\n_, _ = per.Get(who)\njobs.Set(State(x), 2)\njobs.Set(State(x), jobs.Must(State(x)) + 1)\nlist.Set([4]State{})\nlist.Part()[1] = list.Part()[0]\nheld.Set(3, s)\n_, _ = held.Get(4)\n_, _ = held.Get(State(y))\nGPut(\"q\", s)\n_, _ = GLookup[State](\"q\")\n_, _ = OtherGlobal[State](5, \"q\")",
			"var now = Global[uint64](\"s\")\nvar per = Local[uint64](\"l\")\nvar jobs = BoxMap[uint64, uint64](\"j\")\nvar list = Box[[4]uint64](\"b\")\nvar held = GlobalMap[uint64, uint64](\"h\")",
			"s, ok := now.Get()\nAssert(ok)\nnow.Set(s + 1)\n_ = now.GetOr(4)\nper.Set(who, now.Must())\n_, _ = per.Get(who)\njobs.Set(x, 2)\njobs.Set(x, jobs.Must(x) + 1)\nlist.Set([4]uint64{})\nlist.Part()[1] = list.Part()[0]\nheld.Set(3, s)\n_, _ = held.Get(4)\n_, _ = held.Get(y)\nGPut(\"q\", s)\n_, _ = GLookup[uint64](\"q\")\n_, _ = OtherGlobal[uint64](5, \"q\")"},
		{"named wide type", "type Money uint256\nconst cap Money = 1 << 80", "m := Money(wide)\nAssert(m < cap && m != 0)\nLog(Magnitude(Big(m)))\nn := Narrow[Money](x)\nLog(Encode(n))", "const cap uint256 = 0x100000000000000000000",
			"m := wide\nAssert(m < cap && m != 0)\nLog(Magnitude(Big(m)))\nn := Narrow[uint256](x)\nLog(Encode(n))"},
		{"one check for equal encodings", "type State uint64\nfunc f(b bytes) uint64 { a := Decode[[]State](b); c := Decode[[]uint64](b); return Len(a) + Len(c) }", "Log(Itob(f(data)))",
			"func f(b bytes) uint64 { a := Decode[[]uint64](b); c := Decode[[]uint64](b); return Len(a) + Len(c) }", ""},
		{"one check for equal lists of bools", "type State uint64\ntype T struct { S State; On bool }\nfunc f(b bytes) uint64 { a := Decode[[]T](b); c := Decode[[2][]State](b); d := Decode[[2][]uint64](b); return Len(a) + Len(c[0]) + Len(d[1]) }", "Log(Itob(f(data)))",
			"type T struct { S uint64; On bool }\nfunc f(b bytes) uint64 { a := Decode[[]T](b); c := Decode[[2][]uint64](b); d := Decode[[2][]uint64](b); return Len(a) + Len(c[0]) + Len(d[1]) }", ""},

		{"conversions", "", "a := uint64(0)\nb := uint64(x)\nc := uint8(7)\nd := uint8(small)\ne := uint64(1 << 3)\nLog(Itob(a + b + e) + Encode([2]uint8{c, d}))\nLog(txn.ApplicationArgs[uint64(1)])",
			"const seven uint8 = 7", "a := 0\nb := x\nc := seven\nd := small\ne := 8\nLog(Itob(a + b + e) + Encode([2]uint8{c, d}))\nLog(txn.ApplicationArgs[1])"},
		{"conversion to a larger word", state + "type Tiny uint8\nfunc wider[T uint8 | uint16](v T) uint64 { return uint64(v) }",
			"a := uint64(small) + 1\nb := uint16(small)\nc := State(b)\nd := Tiny(small)\ne := uint32(d)\nLog(Itob(a + uint64(c) + uint64(e) + uint64(d)))\nLog(Encode(b))\nif uint64(b) > 9 { Log(Itob(wider(small) + wider(b))) }",
			"func wideA(v uint8) uint64 { return Narrow[uint64](v) }\nfunc wideB(v uint16) uint64 { return Narrow[uint64](v) }",
			"a := Narrow[uint64](small) + 1\nb := Narrow[uint16](small)\nc := Narrow[uint64](b)\nd := small\ne := Narrow[uint32](d)\nLog(Itob(a + c + Narrow[uint64](e) + Narrow[uint64](d)))\nLog(Encode(b))\nif Narrow[uint64](b) > 9 { Log(Itob(wideA(small) + wideB(b))) }"},
		{"conversion of a call", state, "s := State(next(x))\nLog(Itob(uint64(s)))", "", "s := next(x)\nLog(Itob(s))"},

		{"var", "", "var a uint64 = x\nvar b = y\nvar c, d uint64 = b, a\nvar e, f = two()\nvar _ = next(1)\nvar g uint8 = 3\nLog(Itob(a + c + d + e) + f + Encode(g))",
			"const three uint8 = 3", "a := x\nb := y\nc, d := b, a\ne, f := two()\n_ = next(1)\ng := three\nLog(Itob(a + c + d + e) + f + Encode(g))"},
		{"var with zero values", "", "var a uint64\nvar b, c bool\nvar d bytes\nvar e string\nvar f address\nvar g []uint64\nvar h [3]uint8\nvar i Row\nvar j biguint\nvar k legacyuint\nLog(Itob(a) + d + StringBytes(e) + AddressBytes(f) + Encode(g) + Encode(h) + Encode(i) + Magnitude(j) + Magnitude(k) + Encode(b != c))",
			"", "a := 0\nb, c := false, false\nd := \"\"\ne := AsString(\"\")\nf := Zero()\ng := []uint64{}\nh := [3]uint8{}\ni := " + row + "\nj := Big(0)\nk := Legacy(0)\nLog(Itob(a) + d + StringBytes(e) + AddressBytes(f) + Encode(g) + Encode(h) + Encode(i) + Magnitude(j) + Magnitude(k) + Encode(b != c))"},
		{"var group", state, "var (\na uint64\nb = a + x\ns State\n)\nfor i := range 3 {\nvar sum uint64\nsum = sum + i + b\nLog(Itob(sum + uint64(s)))\n}", "", "a := 0\nb := a + x\ns := 0\nfor i := range 3 {\nsum := 0\nsum = sum + i + b\nLog(Itob(sum + s))\n}"},
		{"wide and fixed zero values", "const z uint256 = 0\nconst zf ufixed64x2 = 0.0", "var a uint256\nvar b ufixed64x2\nLog(Encode(a) + Encode(b))", "const z uint256 = 0\nconst zf ufixed64x2 = 0.0", "a := z\nb := zf\nLog(Encode(a) + Encode(b))"},
		{"var of an array of arrays", "", "var a [2]Row\nvar b [2][2]bool\nvar c [2][]uint64\nvar d [2]bytes\nLog(Encode(a) + Encode(b) + Encode(c) + Encode(d))", "",
			"a := [2]Row{" + row + ", " + row + "}\nb := [2][2]bool{}\nc := [2][]uint64{[]uint64{}, []uint64{}}\nd := [2]bytes{\"\", \"\"}\nLog(Encode(a) + Encode(b) + Encode(c) + Encode(d))"},

		{"zero fields", "", "r := Row{Text: AsString(data)}\nLog(Encode(r))\nr = Row{}\nLog(Encode(r))\nr = Row{N: next(x), Who: who}\nLog(Encode(r))", "",
			"r := Row{N: 0, Text: AsString(data), On: false, Who: Zero()}\nLog(Encode(r))\nr = " + row + "\nLog(Encode(r))\nr = Row{N: next(x), Text: AsString(\"\"), On: false, Who: who}\nLog(Encode(r))"},
		{"zero elements", "", "c := [2]Row{Row{N: 1}}\nLog(Encode(c))", "",
			"c := [2]Row{Row{N: 1, Text: AsString(\"\"), On: false, Who: Zero()}, " + row + "}\nLog(Encode(c))"},
		{"event with a zero field", "", "Emit(Pair{B: x})", "", "Emit(Pair{A: 0, B: x})"},

		{"named results", "func f(a uint64) (r uint64, ok bool) {\nif a == 0 { return }\nif a == 1 { return 5, true }\nr = a * 2\nok = r > 7\nreturn\n}\nfunc g(a uint64) (p, q uint64, _r Row) {\np, s := next(a), a\nq = s\nreturn\n}",
			"r, ok := f(x)\nAssert(ok)\nLog(Itob(r))\np, q, w := g(y)\nLog(Itob(p) + Itob(q) + Encode(w))",
			"func f(a uint64) (uint64, bool) {\nr := 0\nok := false\nif a == 0 { return r, ok }\nif a == 1 { return 5, true }\nr = a * 2\nok = r > 7\nreturn r, ok\n}\nfunc g(a uint64) (uint64, uint64, Row) {\np := 0\nq := 0\n_r := " + row + "\np, s := next(a), a\nq = s\nreturn p, q, _r\n}", ""},
		{"named results of a method", "//tealgo:method\nfunc Other(a uint64) (r uint64, ok bool) {\nif a > 4 {\nr, ok = a, true\nreturn\n}\nreturn\n}\n//tealgo:readonly\nfunc One() (flag bool) { return }", "Log(data)",
			"//tealgo:method\nfunc Other(a uint64) (uint64, bool) {\nr := 0\nok := false\nif a > 4 {\nr, ok = a, true\nreturn r, ok\n}\nreturn r, ok\n}\n//tealgo:readonly\nfunc One() bool {\nflag := false\nreturn flag\n}", ""},
	} {
		if tc.longBody == "" {
			tc.longBody = tc.body
		}
		same(t, tc.name, declared(tc.top, tc.body), declared(tc.longTop, tc.longBody))
	}
}

// Every built-in function of everyday Go gives the bytes of its long form.
func TestBuiltinsEqualLongForm(t *testing.T) {
	for _, tc := range []struct{ name, body, long string }{
		{"len", "rows := [3]Row{}\nxs := []uint64{x}\nLog(Itob(len(data) + len(\"abc\") + len(rows) + len(xs) + len(AsString(data))))", "rows := [3]Row{}\nxs := []uint64{x}\nLog(Itob(Len(data) + Len(\"abc\") + Len(rows) + Len(xs) + Len(AsString(data))))"},
		{"panic", "if x == 0 { panic(\"no\") }\nif x == 1 { panic(reason) }\nLog(\"a\")", "if x == 0 { Trap() }\nif x == 1 { Trap() }\nLog(\"a\")"},
		{"two panics", "if x == 0 { panic(\"a\") } else { panic(\"b\") }", "if x == 0 { Trap() } else { Trap() }"},
		{"panic in a switch", "switch x {\ncase 1:\nLog(\"a\")\ncase 2:\npanic(\"two\")\ndefault:\npanic(\"other\")\n}", "switch x {\ncase 1:\nLog(\"a\")\ncase 2:\nTrap()\ndefault:\nTrap()\n}"},
	} {
		const top = "const small7 uint8 = 7\nconst small9 uint8 = 9\nconst wide5 uint256 = 5\nconst wide9 uint256 = 9\nconst few = 5\nconst reason = \"why\"\n"
		same(t, tc.name, declared(top, tc.body), declared(top, tc.long))
	}
}

// Clients see the type behind a named number type, and no names of results.
func TestNamedTypesInInterface(t *testing.T) {
	const names = "type State uint64\ntype Tiny uint8\n"
	const top = "type Job struct { S State; T [2]Tiny }\nconst first = Template[State](\"FIRST\")\nvar now = Global[State](\"s\")\nvar jobs = BoxMap[State, Job](\"j\")\nvar last = Global[uint64](\"t\")\n" +
		"//tealgo:method\nfunc Put(s State, all [2]State, raw Raw[State], more []Tiny) (r State, j Job) {\nEmit(Job{S: s})\nif all[0] == first { return }\nlast.Set(uint64(all[1]))\nnow.Set(s)\njobs.Set(s, j)\n_ = RawBytes(raw)\n_ = more\nreturn\n}\n"
	long := strings.NewReplacer("(r State, j Job)", "(State, Job)", "{\nEmit", "{\nr := 0\nj := Job{}\nEmit", "return\n", "return r, j\n", "return }", "return r, j }").Replace(top)
	long = strings.NewReplacer("uint64(all[1])", "all[1]", "State", "uint64", "Tiny", "uint8").Replace(long)
	options := Options{Templates: map[string]string{"FIRST": "3"}}
	a, err := BuildWith("p.go", []byte(declared(names+top, "")), options)
	if err != nil {
		t.Fatal(err)
	}
	b, err := BuildWith("p.go", []byte(declared(long, "")), options)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Files["contract.arc56.json"], b.Files["contract.arc56.json"]) {
		t.Errorf("the interface differs\n%s\n%s", a.Files["contract.arc56.json"], b.Files["contract.arc56.json"])
	}
	text := string(a.Files["contract.arc56.json"]) + string(a.Files["manifest.json"]) + a.IR
	if strings.Contains(text, "State") || strings.Contains(text, "Tiny") {
		t.Errorf("a name leaks\n%s", text)
	}
	if !strings.Contains(string(a.Files["manifest.json"]), "put(uint64,uint64[2],uint64,uint8[])(uint64,(uint64,uint8[2]))") {
		t.Errorf("signature\n%s", a.Files["manifest.json"])
	}
}

// The text of a panic is in the source map alone, also where the optimizer
// makes an assertion of it.
func TestPanicOnlyInMap(t *testing.T) {
	for _, o := range levels {
		var maps [2]string
		var programs [2][]byte
		for i, call := range []string{"panic(\"näme\")", "Trap()"} {
			a, err := BuildWith("p.go", []byte(declared("func f(on bool) uint64 {\nif on { return 1 }\n"+call+"\n}\n", "if x == 0 { "+call+" }\n_ = f(on)")), o)
			if err != nil {
				t.Fatal(err)
			}
			maps[i], programs[i] = string(a.Files["approval.map.json"]), a.Files["approval.bin"]
			if i == 0 {
				var m struct {
					Instructions []struct {
						PC      []int
						Message string
					}
				}
				if err := json.Unmarshal(a.Files["approval.map.json"], &m); err != nil {
					t.Fatal(err)
				}
				for _, row := range m.Instructions {
					if op := byte(0); row.Message != "" {
						if len(row.PC) > 0 {
							op = programs[0][row.PC[0]]
						}
						if op != 0x44 && op != 0 { // assert or err
							t.Errorf("message at %v", row.PC)
						}
					}
				}
			}
		}
		if !bytes.Equal(programs[0], programs[1]) {
			t.Error("the text changed the program")
		}
		if strings.Count(maps[0], `"message":"näme"`) < 2 || strings.Contains(maps[1], "message") {
			t.Errorf("messages\n%s", maps[0])
		}
	}
}

// A cheaper lookup reads the selector first. Where that fails, the program
// reports the text of the case that a miss takes.
func TestPanicAfterLookup(t *testing.T) {
	source := func(miss string) string {
		text := "//tealgo:app\npackage p\n//tealgo:router\nfunc Run() bool {\nif txn.ApplicationID == 0 { return true }\nswitch txn.ApplicationArgs[0] {\n"
		for i := range 12 {
			text += fmt.Sprintf("case Selector(\"m%d()void\"):\nLog(\"%d\")\n", i, i)
		}
		return text + "default:\n" + miss + "\n}\nreturn true\n}\n" + tail
	}
	var programs [2]*Artifact
	for i, miss := range []string{"panic(\"none\")", "Trap()"} {
		a, err := BuildWith("p.go", []byte(source(miss)), Options{Lookup: "cheap"})
		if err != nil {
			t.Fatal(err)
		}
		programs[i] = a
	}
	if !bytes.Equal(programs[0].Files["approval.bin"], programs[1].Files["approval.bin"]) {
		t.Error("the text changed the program")
	}
	if text := string(programs[0].Files["approval.teal"]); !strings.Contains(text, "getb") {
		t.Fatalf("no lookup\n%s", text)
	}
	if n := strings.Count(string(programs[0].Files["approval.map.json"]), `"message":"none"`); n < 2 {
		t.Errorf("%d messages\n%s", n, programs[0].Files["approval.teal"])
	}
}

// Names that became built in stay free for the source, in packages too.
func TestDeclaredNamesWin(t *testing.T) {
	const own = "func len(a uint64) uint64 { return a + 1 }\nfunc min(a uint64) uint64 { return a + 2 }\nfunc max(a uint64) uint64 { return a + 3 }\nfunc panic(a uint64) uint64 { return a + 4 }\n"
	const use = "Log(Itob(len(x) + min(x) + max(x) + panic(x)))"
	renamed := strings.NewReplacer("len(", "f1(", "min(", "f2(", "max(", "f3(", "panic(", "f4(")
	same(t, "functions", declared(own, use), declared(renamed.Replace(own), renamed.Replace(use)))
	mustBuild(t, strings.Replace(declared(own, use+"\nLog(Itob(avm.len(data) + avm.min(x, y)))\navm.panic(\"a\")"), "Log(Itob(from)); return from + 1", "return from", 1))
	mustBuild(t, head+own+"//tealgo:method\nfunc Run(x uint64) {\n"+use+"\n}\n"+tail)
	mustBuild(t, declared("", "len := x\nmin, max := len, y\nvar panic = min\nLog(Itob(max + panic))"))
	// A call of a declared panic ends no path.
	want(t, "E_FLOW", "}", declared("func panic(a bytes) { Log(a) }\nfunc f() uint64 {\npanic(\"a\")\n}", ""), strings.Index(declared("func panic(a bytes) { Log(a) }\nfunc f() uint64 {\npanic(\"a\")\n}", ""), "panic(\"a\")"))
	files := module("lib/p.go", "//tealgo:package\npackage p\ntype State uint64\ntype Job struct { S State }\nconst (\nIdle State = iota\nBusy\n)\nconst limit = 5\nfunc len(a uint64) uint64 { return a }\nfunc Size(s State) (n uint64) {\nn = len(uint64(s)) + limit\nreturn\n}\n")
	const contract = "//tealgo:app\npackage c\nimport q \"example.com/m/lib\"\n//tealgo:method\nfunc Run(s q.State, j q.Job) q.State {\nvar t q.State = q.Busy\nif s == t || j.S == q.State(q.Size(2)) { return q.Idle }\nreturn t + 1\n}\n"
	a, err := BuildWith("c.go", []byte(contract+tail), Options{Module: files})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(a.Files["manifest.json"]), `"run(uint64,(uint64))uint64"`) {
		t.Errorf("%s", a.Files["manifest.json"])
	}
}

// A declared cell is the same one as with :=, and it can change.
func TestCellVariables(t *testing.T) {
	const from = "c0, found := GRaw(data)\nAssert(found)\n"
	for short, long := range map[string]string{
		"c := c0\nLog(CellBytes(c))":                               "var c cell = c0\nLog(CellBytes(c))",
		"a, c := c0, c0\nLog(CellBytes(a) + CellBytes(c))":         "var a, c cell = c0, c0\nLog(CellBytes(a) + CellBytes(c))",
		"c := c0\nif on { c, _ = GRaw(\"k\") }\nLog(CellBytes(c))": "var c cell = c0\nif on { c, _ = GRaw(\"k\") }\nLog(CellBytes(c))",
		"_ = c0": "var _ cell = c0",
	} {
		same(t, long, declared("", from+short), declared("", from+long))
	}
}

func TestAcceptedDeclarations(t *testing.T) {
	for _, tc := range [][2]string{
		{"const (\nA = iota\nB\n)\nconst C uint8 = B", "x = A + B"},
		{"const A uint64 = 1<<64 - 1\nconst B uint512 = 1<<512 - 1", "x = A"},
		{"type A uint64\ntype B A\nfunc f(a A) B { return B(a) }", "x = uint64(f(3))"},
		{"type A uint24\nconst M A = 1<<24 - 1", "var a A = M\n_ = a == 5"},
		{"type uint24 uint64", "x = uint64(uint24(5) + 1)"},
		{"type byte8 uint64\nfunc f() (a, b byte8) { return }", "a, b := f()\n_ = a == b"},
		{"type Color byte\nvar c = BoxMap[Color, Color](\"c\")", "c.Set(1, 2)\n_ = Narrow[Color](x)\nvar all [4]Color\n_ = all"},
		{"", "var a, b uint64\na, b = b, a"},
		{"", "var bin = 5\nif on { var y2 = bin\n_ = y2 }\nif on { var y2 bytes\n_ = y2 }"},
		{"", "var g = Group(0)\n_ = g.Sender"},
		{"func f() (r uint64) { r, ok := 1, true\nAssert(ok)\nreturn }", "x = f()"},
		{"func f() (r uint64) { panic(\"never\") }", "x = f()"},
		{"func f() (r uint64) {\nfor {\nr = r + 1\nif r > 5 { return }\n}\n}", "x = f()"},
		{"", "_ = min(on1(), x)"},
	} {
		src := declared(tc[0]+"\nfunc on1() uint64 { return 1 }", tc[1])
		if _, err := Build("ok.go", []byte(src)); err != nil {
			t.Errorf("%v\n%s", err, src)
		}
	}
	// Signature programs take the same forms.
	mustBuild(t, "//tealgo:lsig\npackage p\ntype State uint64\nconst (\nA State = iota + 1\nB\n)\n//tealgo:sign pay allow=rekey,close,fee\nfunc Run(s State, list [2]State) (ok bool) {\nvar t = min(s, B)\nif s == 9 { panic(\"nine\") }\nok = t == A && list[0] == s\nreturn\n}\n")
}

func TestRejectDeclarations(t *testing.T) {
	const state = "type State uint64\ntype Other uint64\n"
	for _, tc := range []struct{ id, at, top, body, hint string }{
		{"E_TYPE", "A * 200", "const A uint8 = 100\nconst B uint8 = A * 200", "", "does not fit uint8"},
		{"E_TYPE", "256", "const A uint8 = 256", "", "does not fit uint8"},
		{"E_TYPE", "300 +", "const A uint8 = 1\nconst B uint8 = 300 + A - 200", "", "does not fit uint8"},
		{"E_TYPE", "A + A", "const A uint8 = 200\nconst B uint8 = A + A - 200", "", "does not fit uint8"},
		{"E_TYPE", "1 - 2", "const A = 1 - 2", "", "negative"},
		{"E_TYPE", "1 << 512", "const A = 1 << 512", "", "uint512"},
		{"E_TYPE", "5000", "const A = 1 << 5000", "", "shift"},
		{"E_TYPE", "0\n", "const A = 5 / 0\n", "", "division by zero"},
		{"E_TYPE", "(1 * 0)", "const A = 5 % (1 * 0)\n", "", ""},
		{"E_TYPE", "+ B", "const A uint8 = 1\nconst B uint16 = 1\nconst C = A + B", "", "operator + on uint8 and uint16"},
		{"E_TYPE", "A\n", "const A State = 1\nconst B Other = A\n" + state, "", "convert it with Other(...)"},
		{"E_TYPE", "C\n", "const (\nA uint8 = 250 + iota * 5\nB\nC\n)\n", "", "C repeats an expression: "},
		{"E_CYCLE", "A = B", "const A = B\nconst B = A + 1", "", "depends on itself"},
		{"E_NAME", "missing", "const A = missing + 1", "", "not declared"},
		{"E_SYNTAX", "Itob(", "const A = Itob(1)", "", "literal or an expression"},
		{"E_SYNTAX", "Template", "const A = Template(\"A\")", "", "a template names its type at the call: write A = Template[uint64](\"A\"), or run tealgo fix"},
		{"E_SYNTAX", "const ()", "const ()", "", ""},
		{"E_SYNTAX", "A, B", "const A, B = 1", "", "2 constants for 1 values"},
		{"E_SYNTAX", "-1", "const A = -1", "", ""},
		{"E_NAME", "iota uint64", "const iota uint64 = 1", "", "cannot be declared"},
		{"E_NAME", "A = 2", "const (\nA = 1\nA = 2\n)", "", "already declared"},
		{"E_NAME", "a = 2", "func a() {}\nconst (\nB = 1\na = 2\n)", "", "already declared"},
		{"E_TYPE", "iota)", "", "Log(Itob(iota))", ""},
		{"E_TYPE", "1 + huge", "const huge = 1 << 64", "x = 1 + huge", "does not fit uint64"},
		{"E_TYPE", "n)", "const n = 300", "var a uint8 = (n)", "does not fit uint8"},

		{"E_TYPE", "legacyuint", "type Rate legacyuint", "", "not for legacyuint"},
		{"E_CYCLE", "A\n", "type A B\ntype B A\n", "", "defined by itself"},
		{"E_NAME", "Missing", "type A Missing", "", "unknown type"},
		{"E_TYPE", "== x", state, "_ = State(1) == x", "operator == on State and uint64, convert the uint64 with State(...)"},
		{"E_TYPE", "+ Other", state, "_ = State(1) + Other(1)", "operator + on State and Other"},
		{"E_TYPE", "x\n", state, "var s State = x\n", "s is State, not uint64, convert it with State(...)"},
		{"E_TYPE", "s = x", state, "var s State\ns = x", "s is State, not uint64, convert it with State(...)"},
		{"E_TYPE", "s)", state, "s := State(x)\nLog(Itob(s))", "want uint64, got State, convert it with uint64(...)"},
		{"E_TYPE", "return x", state + "func f(x uint64) State {\nreturn x\n}", "", "want State, got uint64, convert it with State(...)"},
		{"E_TYPE", "Other(1):", state, "switch State(x) {\ncase Other(1):\ndefault:\n}", "want a State case, got Other"},
		{"E_TYPE", "1:\ndefault", "", "p := Pair{}\nswitch p {\ncase 1:\ndefault:\n}", "want a Pair case"},
		{"E_TYPE", "+ x", "type State uint8", "s := State(1)\ns = s + x", "operator + on State and uint64"},
		{"E_TYPE", "[2]State{1, 2}", state, "var a [2]uint64 = [2]State{1, 2}", "a is [2]uint64, not [2]State"},
		{"E_TYPE", "State{", state, "_ = State{}", "literal of this form"},
		{"E_TYPE", "[]Tiny", "type Tiny byte\ntype List struct { All []Tiny }", "", "use bytes"},

		{"E_TYPE", "x)", "", "_ = uint8(x)", "write Narrow[uint8](x), which fails if the value does not fit"},
		{"E_TYPE", "small)", "", "_ = uint256(small)", "write Narrow[uint256](x), which adds the zeros in front"},
		{"E_TYPE", "Big(x))", "", "_ = uint64(Big(x))", "write Narrow[uint64](x)"},
		{"E_TYPE", "x)", "type State uint8", "_ = State(x)", "write Narrow[State](x)"},
		{"E_TYPE", "data)", "", "_ = uint64(data)", "cannot convert bytes to uint64"},
		{"E_TYPE", "on)", state, "_ = State(on)", "cannot convert bool to State"},
		{"E_TYPE", "256)", "", "_ = uint8(256)", "does not fit uint8"},
		{"E_TYPE", "200 + 100", "", "_ = uint8(200 + 100)", "does not fit uint8"},
		{"E_TYPE", "uint64()", "", "_ = uint64()", "takes 1 arguments"},

		{"E_NAME", "x uint8", "", "var x uint8", "already declared"},
		{"E_NAME", "a bool", "", "a := 1\nvar a bool", "already declared"},
		{"E_NAME", "a bool", "", "var b, a, a bool", ""},
		{"E_NAME", "a bool", "", "a := 1\nif on { var a bool }", "shadows"},
		{"E_NAME", "two bool", "", "var two bool", "conflicts"},
		{"E_NAME", "iota bool", "", "var iota bool", "conflicts"},
		{"E_TYPE", "a, b uint64", "", "var a, b uint64 = 1", "2 names for 1 values"},
		{"E_TYPE", "data", "", "var a uint64 = data", "a is uint64, not bytes"},
		{"E_TYPE", "cell", "", "var a cell", "a cell has no zero value: give a the one that it keeps"},
		{"E_TYPE", "cell", "", "var a, b cell", "a cell has no zero value"},
		{"E_TYPE", "x", "", "var a cell = x", "a is cell, not uint64"},
		{"E_TYPE", "5", "", "var a cell = 5", "a is cell, not uint64"},
		{"E_TYPE", "found cell", "", "var a, found cell = GRaw(data)", "found is cell, not bool"},
		{"E_ABI", "cell", "", "var a []cell", "only a local value"},
		{"E_ABI", "cell", "func f(c cell) {}", "", ""},
		{"E_ABI", "txn", "", "var a txn", ""},
		{"E_SYNTAX", "type T", "", "type T struct { A uint64 }", "outside of it"},

		{"E_TYPE", "N: 1}", "", "_ = Row{On: true, N: 1}", "field N comes before On"},
		{"E_TYPE", "N: 2}", "", "_ = Row{N: 1, N: 2}", "field N comes before N"},
		{"E_TYPE", "None: 2}", "", "_ = Row{N: 1, None: 2}", "no such field"},
		{"E_TYPE", "}", "", "_ = Row{1}", "too few values in Row literal"},
		{"E_TYPE", "[2]uint64{", "", "_ = [2]uint64{1, 2, 3}", "holds 3 values"},
		{"E_INNER", "itxn.Payment", "", "itxn.Submit(itxn.Payment{Receiver: who, Amount: 1})", ""},
		{"E_INNER", "itxn.AssetTransfer", "", "itxn.Submit(itxn.AssetTransfer{Fee: 0})", ""},

		{"E_PARSE", ") {", "func f() (a uint64, bool) { return }", "", ""},
		{"E_NAME", "_ uint64", "func f() (_ uint64) { return 1 }", "", "conflicts"},
		{"E_NAME", "a bool", "func f(a uint64) (a bool) { return true }", "", "conflicts"},
		{"E_NAME", "two bool", "func f(a uint64) (two bool) { return true }", "", "conflicts"},
		{"E_NAME", "iota bool", "func f(a uint64) (iota bool) { return true }", "", "conflicts"},
		{"E_NAME", "r := 1", "func f(a uint64) (r uint64) {\nif a > 1 {\nr := 1\n}\nreturn\n}", "", "shadows"},
		{"E_FLOW", "}\n//end", "func f(a uint64) (r uint64) {\nr = a\n}\n//end", "", "missing return"},
		{"E_TYPE", "return 1", "func f(a uint64) (r uint64, ok bool) {\nreturn 1\n}", "", "want 2 results"},
		{"E_TYPE", "return\n", "func f(a uint64) uint64 {\nreturn\n}", "", "want 1 results"},
		{"E_ABI", "r Raw", "//tealgo:method\nfunc F() (r Raw[uint64]) { return RawResult[uint64](\"a\") }", "", "a raw result has no name"},
		{"E_SYNTAX", "n uint64)", "type Remote interface { Get() (n uint64) }", "", "have no names"},

		{"E_TYPE", "min(x)", "", "_ = min(x)", "two or more"},
		{"E_TYPE", "small)", "", "_ = min(x, small)", "want uint64, got uint8"},
		{"E_TYPE", "data,", "", "_ = max(data, data)", "max is not defined on bytes"},
		{"E_TYPE", "Legacy(x),", "", "_ = max(Legacy(x), Legacy(x))", "max is not defined on legacyuint"},
		{"E_TYPE", "5, Big", "", "_ = max(5, Big(x))", "want biguint, got uint64"},
		{"E_TYPE", "300", "", "_ = max(300, small)", "does not fit uint8"},
		{"E_TYPE", "1.5", "", "_ = max(1.5, 2.5)", ""},
		{"E_TYPE", "x)", "", "_ = len(x)", "len is not defined on uint64"},
		{"E_TYPE", "data)", "", "panic(data)", "string literal or constant"},
		{"E_TYPE", "\"\\xff\"", "", "panic(\"\\xff\")", "UTF-8"},
		{"E_TYPE", "n)", "const n = 5", "panic(n)", "string literal or constant"},
		{"E_TYPE", "panic()", "", "panic()", ""},
		{"E_FLOW", "Log(", "", "panic(\"a\")\nLog(data)", "unreachable"},
	} {
		src := declared(tc.top, tc.body)
		from := strings.Index(src, tc.top)
		if tc.body != "" {
			from = strings.LastIndex(src, tc.body)
		}
		want(t, tc.id, tc.at, src, from)
		_, err := Build("p.go", []byte(src))
		var list front.Errors
		if errors.As(err, &list) && (len(list) != 1 || !strings.Contains(list[0].Reason, tc.hint)) {
			t.Errorf("want one error with %q, got %v\n%s", tc.hint, err, tc.top+tc.body)
		}
	}
}
