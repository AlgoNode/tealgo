package compiler

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// rival is a form of everyday Go that has code of its own, and what a source
// could write in its place.
type rival struct{ name, top, body, longTop, longBody string }

const (
	takeLeast = "a := %s\nb := %s\nif b < a { a = b }\n"
	takeMost  = "a := %s\nb := %s\nif b > a { a = b }\n"
)

var rivals = []rival{
	{"min", "", "r := min(x, y)\nLog(Itob(r))", "", fmt.Sprintf(takeLeast, "x", "y") + "r := a\nLog(Itob(r))"},
	{"max", "", "r := max(x, y)\nLog(Itob(r))", "", fmt.Sprintf(takeMost, "x", "y") + "r := a\nLog(Itob(r))"},
	{"min used again", "", "r := min(x, y)\nLog(Itob(r + x + y))", "", fmt.Sprintf(takeLeast, "x", "y") + "r := a\nLog(Itob(r + x + y))"},
	{"min with a number", "", "r := min(x, 1_000_000)\nLog(Itob(r))", "", fmt.Sprintf(takeLeast, "x", "1_000_000") + "r := a\nLog(Itob(r))"},
	{"min with a field", "", "r := min(txn.GroupIndex, x)\nLog(Itob(r))", "", fmt.Sprintf(takeLeast, "txn.GroupIndex", "x") + "r := a\nLog(Itob(r))"},
	{"max with 0", "", "r := max(x, 0)\nLog(Itob(r))", "", fmt.Sprintf(takeMost, "x", "0") + "r := a\nLog(Itob(r))"},
	{"max of 0", "", "r := max(0, x)\nLog(Itob(r))", "", fmt.Sprintf(takeMost, "0", "x") + "r := a\nLog(Itob(r))"},
	{"min with 0", "", "r := min(x, 0)\nLog(Itob(r))", "", fmt.Sprintf(takeLeast, "x", "0") + "r := a\nLog(Itob(r))"},
	{"min of numbers", "", "r := min(7, 9)\nLog(Itob(r))", "", fmt.Sprintf(takeLeast, "7", "9") + "r := a\nLog(Itob(r))"},
	{"min of one value", "", "r := min(x, x)\nLog(Itob(r))", "", fmt.Sprintf(takeLeast, "x", "x") + "r := a\nLog(Itob(r))"},
	{"min of calls", "", "r := min(next(x), next(y))\nLog(Itob(r))", "", fmt.Sprintf(takeLeast, "next(x)", "next(y)") + "r := a\nLog(Itob(r))"},
	{"min of four", "", "r := min(next(x), 7, next(y), x)\nLog(Itob(r))", "",
		"a := next(x)\nb := 7\nc := next(y)\nd := x\nif b < a { a = b }\nif c < a { a = c }\nif d < a { a = d }\nr := a\nLog(Itob(r))"},
	{"max of three numbers", "", "r := max(x, 5, 9)\nLog(Itob(r))", "", "a := x\nb := 5\nc := 9\nif b > a { a = b }\nif c > a { a = c }\nr := a\nLog(Itob(r))"},
	{"both limits", "", "r := min(max(x, 3), y)\nLog(Itob(r))", "", "a := x\nb := 3\nif b > a { a = b }\nc := a\nd := y\nif d < c { c = d }\nr := c\nLog(Itob(r))"},
	{"min of a choice", "", "r := min(x, small64(on && x > 3), y)\nLog(Itob(r))", "", "a := x\nb := small64(on && x > 3)\nc := y\nif b < a { a = b }\nif c < a { a = c }\nr := a\nLog(Itob(r))"},
	{"min in a sum", "", "r := x + min(y, 100) * 3\nLog(Itob(r))", "", fmt.Sprintf(takeLeast, "y", "100") + "r := x + a * 3\nLog(Itob(r))"},
	{"min in a variable", "", "x = min(x, y)\nx = max(x, 5)\nLog(Itob(x))", "", "if y < x { x = y }\nif 5 > x { x = 5 }\nLog(Itob(x))"},
	{"min of uint8", "", "r := min(small, 9)\nLog(Encode(r))", "const small9 uint8 = 9\n", fmt.Sprintf(takeLeast, "small", "small9") + "r := a\nLog(Encode(r))"},
	{"min of uint256", "", "r := min(wide, wide2)\nLog(Encode(r))", "", fmt.Sprintf(takeLeast, "wide", "wide2") + "r := a\nLog(Encode(r))"},
	{"max of uint256", "", "r := max(wide, 5)\nLog(Encode(r))", "const wide5 uint256 = 5\n", fmt.Sprintf(takeMost, "wide", "wide5") + "r := a\nLog(Encode(r))"},
	{"min of biguints", "", "p := Big(wide)\nq := Big(x)\nr := min(p, q)\nLog(Magnitude(r))", "", "p := Big(wide)\nq := Big(x)\n" + fmt.Sprintf(takeLeast, "p", "q") + "r := a\nLog(Magnitude(r))"},
	{"max of decimals", "", "p := FromScaled[ufixed64x2](x)\nr := max(p, 1.5)\nLog(Itob(Scaled(r)))", "", "p := FromScaled[ufixed64x2](x)\n" + fmt.Sprintf(takeMost, "p", "FromScaled[ufixed64x2](150)") + "r := a\nLog(Itob(Scaled(r)))"},
	{"min as a bound", "", "for i := range min(x, 10) { Log(Itob(i)) }", "", fmt.Sprintf(takeLeast, "x", "10") + "for i := range a { Log(Itob(i)) }"},

	{"two values", "", "switch x {\ncase 1, 2:\ny = 5\n}\nLog(Itob(y))", "", "v := x\nif v == 1 || v == 2 { y = 5 }\nLog(Itob(y))"},
	{"two values of a call", "", "switch next(x) {\ncase 1, 2:\ny = 5\n}\nLog(Itob(y))", "", "v := next(x)\nif v == 1 || v == 2 { y = 5 }\nLog(Itob(y))"},
	{"three values", "", "switch x {\ncase 1, 2, 3:\ny = 5\n}\nLog(Itob(y))", "", "v := x\nif v == 1 || v == 2 || v == 3 { y = 5 }\nLog(Itob(y))"},
	{"large values", "", "switch x {\ncase 100_000, 200_000:\ny = 5\n}\nLog(Itob(y))", "", "v := x\nif v == 100_000 || v == 200_000 { y = 5 }\nLog(Itob(y))"},
	{"three large values", "", "switch x {\ncase 100_000, 200_000, 300_000:\ny = 5\n}\nLog(Itob(y))", "", "v := x\nif v == 100_000 || v == 200_000 || v == 300_000 { y = 5 }\nLog(Itob(y))"},
	{"values and a default", "", "switch x {\ndefault:\ny = 9\ncase 1, 2, 7:\ny = 5\ncase 300:\ny = 3\n}\nLog(Itob(y))", "", "v := x\nif v == 1 || v == 2 || v == 7 { y = 5 } else { if v == 300 { y = 3 } else { y = 9 } }\nLog(Itob(y))"},
	{"three cases", "", "switch x {\ncase 0, 2, 4:\ny = 5\ncase 6:\ny = 7\ncase 7, 1:\ny = 8\n}\nLog(Itob(y))", "",
		"v := x\nif v == 0 || v == 2 || v == 4 { y = 5 } else { if v == 6 { y = 7 } else { if v == 7 || v == 1 { y = 8 } } }\nLog(Itob(y))"},
	{"cases that return", "", "switch x {\ncase 1, 20:\nLog(\"a\")\nreturn\ncase 30, 4:\nTrap()\n}\nLog(Itob(y))", "", "v := x\nif v == 1 || v == 20 { Log(\"a\")\nreturn }\nif v == 30 || v == 4 { Trap() }\nLog(Itob(y))"},
	{"values that fail", "", "switch x {\ncase 1, 20:\nTrap()\n}\nLog(Itob(y))", "", "v := x\nif v == 1 || v == 20 { Trap() }\nLog(Itob(y))"},
	{"values that do not", "", "switch x {\ncase 1, 20:\ndefault:\nTrap()\n}\nLog(Itob(y))", "", "v := x\nif v == 1 || v == 20 {} else { Trap() }\nLog(Itob(y))"},
	{"bytes", "", "switch data {\ncase \"a\", \"b\":\ny = 5\n}\nLog(Itob(y))", "", "v := data\nif v == \"a\" || v == \"b\" { y = 5 }\nLog(Itob(y))"},
	{"bytes in use", "", "Log(\"administrator\" + \"guardian_role\")\nswitch data {\ncase \"administrator\", \"guardian_role\":\ny = 5\n}\nLog(Itob(y))", "",
		"Log(\"administrator\" + \"guardian_role\")\nv := data\nif v == \"administrator\" || v == \"guardian_role\" { y = 5 }\nLog(Itob(y))"},
	{"many bytes in use", "", "Log(\"administrator\" + \"guardian_role\" + \"operations_role\" + \"observer_role\")\nswitch data {\ncase \"administrator\", \"guardian_role\":\ny = 5\ncase \"operations_role\", \"observer_role\":\ny = 6\n}\nLog(Itob(y))", "",
		"Log(\"administrator\" + \"guardian_role\" + \"operations_role\" + \"observer_role\")\nv := data\nif v == \"administrator\" || v == \"guardian_role\" { y = 5 } else { if v == \"operations_role\" || v == \"observer_role\" { y = 6 } }\nLog(Itob(y))"},
	{"selectors", "", "switch data[:4] {\ncase Selector(\"a()void\"), Selector(\"b()void\"):\ny = 2\ndefault:\nTrap()\n}\nLog(Itob(y))", "",
		"v := data[:4]\nif v == Selector(\"a()void\") || v == Selector(\"b()void\") { y = 2 } else { Trap() }\nLog(Itob(y))"},
	{"values in a function", "func kind(n uint64) uint64 {\nswitch n {\ncase 1, 2:\nreturn 5\ncase 3, 4, 5:\nreturn 6\n}\nreturn 7\n}\n", "Log(Itob(kind(x) + kind(y)))",
		"func kind(n uint64) uint64 {\nif n == 1 || n == 2 { return 5 }\nif n == 3 || n == 4 || n == 5 { return 6 }\nreturn 7\n}\n", "Log(Itob(kind(x) + kind(y)))"},
	{"values in a loop", "", "for i := range 9 { switch i {\ncase 3, 5:\ncontinue\ncase 7, 8:\nbreak\ndefault:\ny++\n} }\nLog(Itob(y))", "", "for i := range 9 { if i == 3 || i == 5 { continue }\nif i == 7 || i == 8 {} else { y++ } }\nLog(Itob(y))"},

	{"array of 20", "", "var a [20]uint64\na[x] = y\nLog(Encode(a))", "", "a := Decode[[20]uint64](ZeroBytes(160))\na[x] = y\nLog(Encode(a))"},
	{"array of 1", "", "var a [1]uint64\na[x] = y\nLog(Encode(a))", "", "a := [1]uint64{0}\na[x] = y\nLog(Encode(a))"},
	{"array of 2", "", "var a [2]uint64\na[x] = y\nLog(Encode(a))", "", "a := [2]uint64{0, 0}\na[x] = y\nLog(Encode(a))"},
	{"array of 4", "", "var a [4]uint64\na[x] = y\nLog(Encode(a))", "", "a := [4]uint64{0, 0, 0, 0}\na[x] = y\nLog(Encode(a))"},
	{"array of bools", "", "var a [9]bool\na[x] = on\nLog(Encode(a))", "", "a := [9]bool{false, false, false, false, false, false, false, false, false}\na[x] = on\nLog(Encode(a))"},
	{"one bool", "", "var a [1]bool\na[x] = on\nLog(Encode(a))", "", "a := [1]bool{false}\na[x] = on\nLog(Encode(a))"},
	{"one uint8", "", "var a [1]uint8\na[x] = small\nLog(Encode(a))", "", "a := [1]uint8{0}\na[x] = small\nLog(Encode(a))"},
	{"one address", "", "var a [1]address\na[x] = who\nLog(Encode(a))", "", "a := [1]address{Zero()}\na[x] = who\nLog(Encode(a))"},
	{"one uint256", "", "var a [1]uint256\na[x] = wide\nLog(Encode(a))", "const none uint256 = 0\n", "a := [1]uint256{none}\na[x] = wide\nLog(Encode(a))"},
	{"record", "", "var p Pair\np.B = x\nLog(Encode(p))", "", "p := Pair{A: 0, B: 0}\np.B = x\nLog(Encode(p))"},
	{"record with text", "type Note struct { Text string; Marks [4]uint16 }\n", "var n Note\nn.Text = AsString(data)\nLog(Encode(n))", "type Note struct { Text string; Marks [4]uint16 }\n",
		"n := Note{Text: AsString(\"\"), Marks: [4]uint16{0, 0, 0, 0}}\nn.Text = AsString(data)\nLog(Encode(n))"},
	{"rest of an array", "", "a := [9]uint64{x, y}\nLog(Encode(a))", "", "a := [9]uint64{x, y, 0, 0, 0, 0, 0, 0, 0}\nLog(Encode(a))"},
	{"last of an array", "", "a := [3]uint64{x, y}\nLog(Encode(a))", "", "a := [3]uint64{x, y, 0}\nLog(Encode(a))"},
	{"last bool of an array", "", "a := [3]bool{on, on}\nLog(Encode(a))", "", "a := [3]bool{on, on, false}\nLog(Encode(a))"},
	{"empty literals", "", "a := [5]uint64{}\nb := Pair{}\nLog(Encode(a) + Encode(b))", "", "a := [5]uint64{0, 0, 0, 0, 0}\nb := Pair{A: 0, B: 0}\nLog(Encode(a) + Encode(b))"},
	{"array of records", "", "var a [6]Pair\na[x].B = y\nLog(Encode(a))", "", "a := [6]Pair{Pair{A: 0, B: 0}, Pair{A: 0, B: 0}, Pair{A: 0, B: 0}, Pair{A: 0, B: 0}, Pair{A: 0, B: 0}, Pair{A: 0, B: 0}}\na[x].B = y\nLog(Encode(a))"},
	{"all of an array", "", "d := Hash(sha256, data)\nLog(d[:])", "", "d := Hash(sha256, data)\nLog(Encode(d))"},
	{"named result", "func f(n uint64) (r [6]uint64) { r[n] = 1\nreturn }\n", "Log(Encode(f(x)))", "func f(n uint64) [6]uint64 { r := [6]uint64{0, 0, 0, 0, 0, 0}\nr[n] = 1\nreturn r }\n", "Log(Encode(f(x)))"},
}

func contest(top, body string) string {
	return strings.Replace(declared("func small64(a bool) uint64 { if a { return 2 }\nreturn 1 }\n"+top, body), "wide uint256,", "wide, wide2 uint256,", 1)
}

// units is the bound for one call of the method, or -1 without one.
func units(t *testing.T, a *Artifact) int {
	t.Helper()
	var m struct {
		Routes []struct {
			Signature string
			Resources struct{ Cost json.RawMessage }
		}
	}
	if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	var cost json.RawMessage
	for _, r := range m.Routes {
		if strings.HasPrefix(r.Signature, "run(") {
			cost = r.Resources.Cost
		}
	}
	n := -1
	if json.Unmarshal(cost, &n) != nil {
		return -1
	}
	return n
}

// Forms with code of their own never take more bytes or units than the longer
// source, and keep their bound.
func TestSmallerForms(t *testing.T) {
	for _, r := range rivals {
		line := fmt.Sprintf("%-22s", r.name)
		for _, o := range levels {
			short, err := BuildWith("p.go", []byte(contest(r.top, r.body)), o)
			if err != nil {
				t.Fatalf("%s: %v", r.name, err)
			}
			long, err := BuildWith("p.go", []byte(contest(r.longTop, r.longBody)), o)
			if err != nil {
				t.Fatalf("%s, long form: %v", r.name, err)
			}
			line += fmt.Sprintf(" | %4d %4d, %4d %4d", long.Size["approval"], short.Size["approval"], units(t, long), units(t, short))
			if cost := units(t, short); cost < 0 || cost > units(t, long) {
				t.Errorf("%s, AVM %d, plain %v: cost %d, the long form has %d", r.name, o.AVM, o.Plain, cost, units(t, long))
			}
			if short.Size["approval"] > long.Size["approval"] {
				t.Errorf("%s, AVM %d, plain %v: %d bytes, the long form has %d\n%s\n--- long form\n%s", r.name, o.AVM, o.Plain, short.Size["approval"], long.Size["approval"],
					short.Files["approval.teal"], long.Files["approval.teal"])
			}
		}
		t.Log(line)
	}
}

// The optimizer writes comparisons for a match only where that saves bytes.
func TestMatchOrChain(t *testing.T) {
	chains := map[string]bool{"bytes in use": true, "many bytes in use": true, "two values": false, "three values": false, "values and a default": false, "cases that return": false, "bytes": false, "selectors": false}
	for _, r := range rivals {
		chain, known := chains[r.name]
		if !known {
			continue
		}
		delete(chains, r.name)
		for _, o := range levels {
			a, err := BuildWith("p.go", []byte(contest(r.top, r.body)), o)
			if err != nil {
				t.Fatal(err)
			}
			text := string(a.Files["approval.teal"])
			if got := !strings.Contains(text, "\nmatch ") && !strings.Contains(text, "\nswitch "); got != (chain && !o.Plain) {
				t.Errorf("%s, AVM %d, plain %v: comparisons %v\n%s", r.name, o.AVM, o.Plain, got, text)
			}
		}
	}
	if len(chains) > 0 {
		t.Error(chains)
	}
}

// The bound of a loop up to min or max is that of the numbers in it.
func TestBoundsOfMinAndMax(t *testing.T) {
	cost := func(limit string, o Options) int {
		a, err := BuildWith("p.go", []byte(contest("", "for i := range "+limit+" { Log(Itob(i)) }")), o)
		if err != nil {
			t.Fatal(err)
		}
		return units(t, a)
	}
	for _, o := range levels {
		for limit, bounded := range map[string]bool{"min(x, 10)": true, "min(10, x)": true, "max(x, 10)": false, "max(10, x)": false, "max(min(x, 4), 10)": true, "min(max(x, 4), 10)": true, "max(min(x, 12), 4)": true} {
			if n := cost(limit, o); (n >= 0) != bounded {
				t.Errorf("AVM %d, plain %v: %s has cost %d", o.AVM, o.Plain, limit, n)
			}
		}
		if few, more := cost("max(min(x, 4), 10)", o), cost("max(min(x, 12), 4)", o); more <= few {
			t.Errorf("AVM %d, plain %v: up to 12 turns cost %d, 10 turns %d", o.AVM, o.Plain, more, few)
		}
	}
}

// A loop keeps its bound if the optimizer puts the function that gives its limit
// in place of the call. It never takes the test of another loop or of the
// function for its own.
func TestInlinedLimit(t *testing.T) {
	const top = "func most(n uint8) uint64 { return uint64(n) + 1 }\nfunc deeper(n uint8) uint64 { return most(n) * 2 }\nfunc sure(n uint8) uint64 { Assert(n < 9); return uint64(n) }\n" +
		"func either(x uint64, n uint8) uint64 {\nif x < 3 { return uint64(n) }\nreturn 1000000 }\nfunc rows(n uint8) uint64 { return uint64(n) }\n"
	bound := func(body string, plain bool) int {
		a, err := BuildWith("p.go", []byte(contest(top, body)), Options{Plain: plain})
		if err != nil {
			t.Fatalf("%v\n%s", err, body)
		}
		return units(t, a)
	}
	for limit, written := range map[string]string{
		"most(small)": "uint64(small) + 1", "deeper(small)": "(uint64(small) + 1) * 2", "most(small) + deeper(small)": "uint64(small) + 1 + (uint64(small) + 1) * 2",
		"rows(small)": "uint64(small)",
	} {
		loop := "s := 0\nfor i := x & 1; i < LIMIT; i += 2 { s += i }\nLog(Itob(s))"
		a, b := bound(strings.Replace(loop, "LIMIT", limit, 1), false), bound(strings.Replace(loop, "LIMIT", written, 1), false)
		if a != b || a < 1000 {
			t.Errorf("%s: %d units, written out %d", limit, a, b)
		}
	}
	const short = "s := 0\nfor i := 0; i < sure(small); i++ { s += i }\nLog(Itob(s))"
	if a, b := bound(short, false), bound(short, true); a < 100 || a > b {
		t.Errorf("%d units, without the optimizer %d", a, b)
	}
	for _, body := range []string{
		"s := 0\nfor i := 0; i < either(x, small); i++ { s += i }\nLog(Itob(s))", // 1000000 turns are possible
		"s := 0\nfor i := 0; i < most(small) * either(x, small); i++ { s += i }\nLog(Itob(s))",
		"s := 0\nfor i := 0; i < either(s, small) + either(i, small); i++ { s += i }\nLog(Itob(s))",
		"s := 0\nouter:\nfor {\nfor i := 0; i < most(small); i++ {\ns += i\nif on { continue outer }\nbreak outer\n}\nbreak\n}\nLog(Itob(s))",
		"s := 0\nfor s < x {\nfor i := 0; i < most(small); i++ {\ns += i\nif on { break }\n}\n}\nLog(Itob(s))",
	} {
		if n := bound(body, false); n >= 0 && n < 5000000 {
			t.Errorf("%d units are too few for\n%s", n, body)
		}
	}
}
