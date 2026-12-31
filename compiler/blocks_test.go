package compiler

import (
	"encoding/json"
	"strings"
	"testing"
)

// Range loops without a name, blocks without a statement and groups of storage.

func TestBlockPairs(t *testing.T) {
	const top = "const three = 3\ntype Turn struct { N uint64 }\nfunc (t *Turn) Next() uint64 { t.N += 2\nreturn t.N }\n"
	for _, p := range [][2]string{
		{"for range x { Log(data) }", "for _ = range x { Log(data) }"},
		{"for range 5 { Log(data) }", "for _ = range 5 { Log(data) }"},
		{"for range three { Log(data) }", "for _ = range three { Log(data) }"},
		{"for range next(x) + 1 { x++\nLog(Itob(x)) }", "for _ = range next(x) + 1 { x++\nLog(Itob(x)) }"},
		{"a := [4]uint64{x, y, x, y}\nfor range a { Log(data) }", "a := [4]uint64{x, y, x, y}\nfor _ = range a { Log(data) }"},
		{"a := []uint64{x}\nfor range a { a = append(a, y)\nLog(Itob(len(a))) }", "a := []uint64{x}\nfor _ = range a { a = append(a, y)\nLog(Itob(len(a))) }"},
		{"for range x { for range 2 { if on { break }\ny++ }\nif y > 9 { continue }\nLog(Itob(y)) }", "for _ = range x { for _ = range 2 { if on { break }\ny++ }\nif y > 9 { continue }\nLog(Itob(y)) }"},
		{"out:\nfor range x { for range y { if on { continue out }\nbreak out } }", "out:\nfor _ = range x { for _ = range y { if on { continue out }\nbreak out } }"},
		{"t := Turn{N: x}\nfor range t.Next() { Log(Itob(t.Next())) }", "t := Turn{N: x}\nfor _ = range t.Next() { Log(Itob(t.Next())) }"},

		// The default of an empty switch is a block in an older form.
		{"{ a := x\nLog(Itob(a)) }", "switch {\ndefault:\na := x\nLog(Itob(a)) }"},
		{"{ a := x\nLog(Itob(a)) }\n{ a := data\nLog(a) }\na := on\n_ = a", "switch {\ndefault:\na := x\nLog(Itob(a)) }\nswitch {\ndefault:\na := data\nLog(a) }\na := on\n_ = a"},
		{"{ x++\n{ b := y\nx += b } }\nLog(Itob(x))", "switch {\ndefault:\nx++\nswitch {\ndefault:\nb := y\nx += b } }\nLog(Itob(x))"},
		{"{}\nLog(data)", "Log(data)"},
		{"for i := range x { { if on { continue }\nif i == 3 { break } }\nLog(Itob(i)) }", "for i := range x { if on { continue }\nif i == 3 { break }\nLog(Itob(i)) }"},
		{"{ if on { return }\nTrap() }", "if on { return }\nTrap()"},

		// The first statement of an if or a switch is in a block with it, also for
		// the places of the variables after it.
		{"if v := next(x); v > 5 { Log(Itob(v)) }\nz := y * 7\nif z > 9 { z++ }\nLog(Itob(z + y + z))", "{ v := next(x)\nif v > 5 { Log(Itob(v)) } }\nz := y * 7\nif z > 9 { z++ }\nLog(Itob(z + y + z))"},
		{"switch v := next(x); v {\ncase 1:\nLog(Itob(v))\n}\nz := y * 7\nif z > 9 { z++ }\nLog(Itob(z + y + z))", "{ v := next(x)\nswitch v {\ncase 1:\nLog(Itob(v))\n} }\nz := y * 7\nif z > 9 { z++ }\nLog(Itob(z + y + z))"},
		{"var a, b uint64\nif on { a = x\nb = y }\nLog(Itob(a + b*2))", "a, b := 0, 0\nif on { a = x\nb = y }\nLog(Itob(a + b*2))"},
	} {
		same(t, p[0], contest(top, p[0]), contest(top, p[1]))
	}
	// A block ends a function as its last statement does, and the first
	// statement of an if can have the names of one.
	mustBuild(t, contest("func f(n uint64) uint64 { { return n } }\n", "Log(Itob(f(x)))\n{ n := x\nLog(Itob(n)) }\nif n := y; n > 3 { Log(data) }"))
	mustBuild(t, head+route+"//tealgo:clear\nfunc Clear() bool {\nn := 1\nfor range 3 { n *= 2 }\n{ m := n\nn += m }\nreturn n == 16\n}\n")
	mustBuild(t, "//tealgo:lsig\npackage p\n//tealgo:sign pay allow=close,fee,group\nfunc Run(n uint64) bool {\ns := 0\nfor range n { s += 2 }\n{ return txn.RekeyTo == Zero() && s > 9 }\n}\n")
}

// A loop without a name has the same bound in every form.
func TestUnnamedBounds(t *testing.T) {
	for _, o := range levels {
		for _, bound := range []string{"7", "x"} {
			var cost []int
			for _, name := range []string{"", "_ ="} {
				a, err := BuildWith("p.go", []byte(contest("", "Assert(x <= 7)\nfor "+name+" range "+bound+" { y = y * 3 % 7 }\nLog(Itob(y))")), o)
				if err != nil {
					t.Fatal(err)
				}
				cost = append(cost, units(t, a))
			}
			if cost[0] <= 0 || cost[0] != cost[1] {
				t.Errorf("range %s: costs %d", bound, cost)
			}
		}
	}
}

// A group declares what the same lines declare alone, with their comments, in
// every file that a build writes but those that quote or count the source.
func TestStorageGroup(t *testing.T) {
	const list = `// Total is paid.
total = Global[uint64]("t")
// Who is asked.
asked = Global[address](named)
notes = Local[bytes]("n")

// ErrOff has a comment too.
ErrOff = errors.New("off")
/* Rows by number. */
rows = BoxMap[uint64, Pair]("r")
marks = GlobalMap[uint64, uint64]("m")
one = Box[Pair]("one")
`
	const body = "Assert(on, ErrOff)\ntotal += x\nrows[x] = Pair{A: y, B: total}\nmarks[1] = 2\none.Set(rows[x])\nnotes[txn.Sender] = data\nLog(AddressBytes(asked.Must()))"
	alone := ""
	for _, line := range strings.SplitAfter(list, "\n") {
		if strings.Contains(line, " = ") {
			line = "var " + line
		}
		alone += line
	}
	const named = "const named = \"w\"\n"
	group, single := contest(named+"// The storage.\nvar (\n"+list+")\n", body), contest(named+alone, body)
	same(t, "group of storage", group, single)
	a, b := mustBuild(t, group), mustBuild(t, single)
	if x, y := string(a.Files["contract.arc56.json"]), string(b.Files["contract.arc56.json"]); x != y || !strings.Contains(x, "Total is paid.") || !strings.Contains(x, "Rows by number.") || strings.Contains(x, "The storage.") {
		t.Errorf("other interface\n%s\n%s", x, y)
	}
	meta := func(a *Artifact) (m struct{ Storage, Errors, Schema json.RawMessage }) {
		if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	if x, y := meta(a), meta(b); string(x.Storage) != string(y.Storage) || string(x.Errors) != string(y.Errors) || string(x.Schema) != string(y.Schema) {
		t.Errorf("other manifest\n%s\n%s", a.Files["manifest.json"], b.Files["manifest.json"])
	}
	// Order does not matter, and one line makes a group too.
	mustBuild(t, contest("var ( rows = BoxMap[uint64, Pair](key) )\nconst key = \"r\"\n", "rows[x] = Pair{}"))
}

func TestRejectBlocks(t *testing.T) {
	const twice = "xs := [2]uint64{x, y}\n"
	for _, tc := range []struct{ id, at, top, body, text string }{
		{"E_TYPE", "\"ab\" {", "", "for range \"ab\" {}", "cannot range over a text"},
		{"E_TYPE", "(Pair", "", "for range (Pair{A: 1, B: 2}) {}", "cannot range over Pair"},
		{"E_NAME", "nope", "", "for range nope {}", "not declared"},
		{"E_SYNTAX", "_, _", "", twice + "for _, _ := range xs {}", "write for range x"},
		{"E_SYNTAX", "_ :=", "", "for _ := range x {}", "write for range x"},
		{"E_SYNTAX", "for", "", "for x = range 3 {}", "range must introduce its bindings"},
		{"E_TYPE", "for", "", "for _, v := range x { Log(Itob(v)) }", "an integer range has one binding"},
		{"E_NAME", "_ }", "", "for range x { y = _ }", "_ is not declared"},

		{"E_NAME", "a))\n", "", "{ a := x\nLog(Itob(a)) }\nLog(Itob(a))\n", "not declared"},
		{"E_NAME", "x := y", "", "{ x := y\nLog(Itob(x)) }", "shadows an enclosing variable"},
		{"E_NAME", "a := y", "", "a := x\n{ a := y\nLog(Itob(a)) }", "shadows an enclosing variable"},
		{"E_NAME", "a uint64", "", "a := x\n{ var a uint64\nLog(Itob(a)) }", "shadows an enclosing variable"},
		{"E_FLOW", "Log(data)", "", "{ return }\nLog(data)", "unreachable"},
		{"E_FLOW", "break", "", "{ break }", "break outside a loop or switch"},
		{"E_SYNTAX", "l:", "", "l:\n{ break l }", "a label belongs to a loop or a switch"},
		{"E_FLOW", "}\n", "func f(n uint64) uint64 { { n++ } }\n", "", "missing return"},

		{"E_NAME", "q = Global[uint64](\"c\")", "var (\nq = Global[uint64](\"b\")\nq = Global[uint64](\"c\")\n)\n", "", "already declared"},
		{"E_SCHEMA", "\"b\")\n)", "var (\nq = Global[uint64](\"b\")\nc = Global[bytes](\"b\")\n)\n", "", "already has this key"},
		{"E_SYNTAX", "a, c", "var (\na, c = Global[uint64](\"b\"), Global[uint64](\"c\")\n)\n", "", "one name with one value"},
		{"E_SYNTAX", "a uint64", "var (\na uint64\n)\n", "", "package variables can only declare storage"},
		{"E_SYNTAX", "a uint64", "var (\na uint64 = 5\n)\n", "", "package variables can only declare storage"},
		{"E_SYNTAX", "5", "var (\nb = Global[uint64](\"b\")\na = 5\n)\n", "", "package variables can only declare storage"},
		{"E_SYNTAX", "next(5)", "var (\na = next(5)\n)\n", "", "expected a storage descriptor"},
		{"E_SYNTAX", "var ()", "var ()\n", "", "a group needs a variable"},
		{"E_SYNTAX", "type ()", "type ()\n", "", "a group needs a type"},
	} {
		src := contest(tc.top, tc.body)
		from := strings.Index(src, tc.top)
		if tc.body != "" {
			from = strings.Index(src, tc.body)
		}
		want(t, tc.id, tc.at, src, from)
		says(t, src, tc.text)
		if _, err := Build("x.go", []byte(src)); err != nil && strings.Contains(err.Error(), "\n") {
			t.Errorf("one mistake, but\n%v", err)
		}
	}
}
