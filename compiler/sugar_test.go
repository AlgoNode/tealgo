package compiler

import (
	"bytes"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// sugared places statements in a method that has a variable of each kind.
func sugared(body string) string {
	return head + "type Leg struct { N uint64; Tag string }\ntype Row struct { On bool; Amount uint64; Legs [2]Leg; Data bytes }\n" +
		"var total = Global[uint64](\"t\")\nvar funds = BoxMap[address, uint64](\"f\")\nvar table = BoxMap[uint64, Row](\"r\")\nvar other = BoxMap[uint64, [2]uint64](\"o\")\n" +
		"const top uint64 = 9\nconst tag bytes = \"t\"\n" +
		"func next(n uint64) uint64 { Log(Itob(n)); return n % 2 }\nfunc found(n uint64) (uint64, bool) { return n + 1, n > 3 }\nfunc void(n uint64) {}\n" +
		"//tealgo:method\nfunc Run(x, y uint64, on bool, who address, data bytes, text string, row Row, rows [2]Row, xs []uint64) {\n" +
		"m, l := Big(x), Legacy(y)\n" + body + "\n" +
		"Log(Itob(x) + Itob(y) + Magnitude(m) + Magnitude(l) + data + StringBytes(text) + Encode(row) + Encode(rows) + Encode(xs) + Encode(on))\n}\n" + tail
}

// Every form gives the programs of its long form, byte for byte.
var pairs = []struct{ form, long string }{
	{"x += y", "x = x + y"},
	{"x -= y", "x = x - y"},
	{"x *= y", "x = x * y"},
	{"x /= y", "x = x / y"},
	{"x %= y", "x = x % y"},
	{"x &= y", "x = x & y"},
	{"x |= y", "x = x | y"},
	{"x ^= y", "x = x ^ y"},
	{"x <<= y", "x = x << y"},
	{"x >>= y", "x = x >> y"},
	{"x &^= y", "x = x & ^y"},
	{"x = x &^ y | y &^ 1", "x = x & ^y | y & ^uint64(1)"},
	{"x++", "x = x + 1"},
	{"x--", "x = x - 1"},
	{"x *= y + 2", "x = x * (y + 2)"},
	{"x -= y - next(x)", "x = x - (y - next(x))"},
	{"x += top", "x = x + top"},
	{"data += tag + data[1:]", "data = data + (tag + data[1:])"},
	{"text += AsString(\"a\")", "text = text + AsString(\"a\")"},
	{"m += Big(y)", "m = m + Big(y)"},
	{"m -= m / Big(3)", "m = m - m / Big(3)"},
	{"m *= m", "m = m * m"},
	{"m /= Big(y)", "m = m / Big(y)"},
	{"m %= Big(y)", "m = m % Big(y)"},
	{"l += l", "l = l + l"},
	{"l -= l", "l = l - l"},
	{"l *= l", "l = l * l"},
	{"l /= l", "l = l / l"},
	{"l %= l", "l = l % l"},
	{"row.Amount += x", "row.Amount = row.Amount + x"},
	{"row.Amount++", "row.Amount = row.Amount + 1"},
	{"row.Data += data", "row.Data = row.Data + data"},
	{"row.Legs[1].Tag += text", "row.Legs[1].Tag = row.Legs[1].Tag + text"},
	{"xs[x] <<= 3", "xs[x] = xs[x] << 3"},
	{"xs[(x)]--", "xs[(x)] = xs[(x)] - 1"},
	{"rows[x].Legs[y].N *= x", "rows[x].Legs[y].N = rows[x].Legs[y].N * x"},
	{"rows[top].Amount -= rows[0].Amount", "rows[top].Amount = rows[top].Amount - rows[0].Amount"},
	{"for i := range 2 { rows[i].Legs[i].N += i }", "for i := range 2 { rows[i].Legs[i].N = rows[i].Legs[i].N + i }"},
	// Any other index is like one with a name of its own.
	{"xs[next(x)] += y", "i := next(x)\nxs[i] = xs[i] + y"},
	{"xs[x+1]++", "i := x + 1\nxs[i] = xs[i] + 1"},
	{"row.Legs[next(x)].N += next(y)", "i := next(x)\nrow.Legs[i].N = row.Legs[i].N + next(y)"},
	{"rows[next(x)].Legs[1].N += y", "i := next(x)\nrows[i].Legs[1].N = rows[i].Legs[1].N + y"},

	{"if v, ok := found(x); ok { y = v }", "v, ok := found(x)\nif ok { y = v }"},
	{"if v, ok := found(x); ok { y = v } else { x = v }", "v, ok := found(x)\nif ok { y = v } else { x = v }"},
	{"if x = y; x > 3 { y = 2 }", "x = y\nif x > 3 { y = 2 }"},
	{"if x += y; x > 3 { y = 2 }", "x = x + y\nif x > 3 { y = 2 }"},
	{"if x++; x > 3 { y = 2 }", "x = x + 1\nif x > 3 { y = 2 }"},
	{"if v, ok := funds.Get(who); ok && v > x { y = v }", "v, ok := funds.Get(who)\nif ok && v > x { y = v }"},
	{"if x > 3 { y = 2 } else if on { y = 3 }", "if x > 3 { y = 2 } else { if on { y = 3 } }"},
	{"if x > 3 { y = 2 } else if on || y > 3 { y = 3 } else if y == 2 { x = 1 } else { x = 5 }",
		"if x > 3 { y = 2 } else { if on || y > 3 { y = 3 } else { if y == 2 { x = 1 } else { x = 5 } } }"},
	{"if x > 3 { y = 2 } else if v, ok := found(x); ok { y = v } else { x = v }",
		"if x > 3 { y = 2 } else { v, ok := found(x)\nif ok { y = v } else { x = v } }"},
	{"if v := next(x); v > 3 { return } else if v > y { Trap() } else { y = v }", "v := next(x)\nif v > 3 { return } else { if v > y { Trap() } else { y = v } }"},

	// An else if can use the names of the ifs before it again, also for other types.
	{"if v, ok := found(x); ok { y = v } else if v, ok := found(y); ok { y = v + 1 } else { Assert(!ok)\nx = v }",
		"if v, ok := found(x); ok { y = v } else if w, on2 := found(y); on2 { y = w + 1 } else { Assert(!on2)\nx = w }"},
	{"if v := next(x); v > 3 { y = v } else if v := tag; data == v { data = v } else if v, ok := funds.Get(who); ok { y = v } else if v := v + 1; v > 2 { x = v } else { y = v }",
		"if v := next(x); v > 3 { y = v } else if w := tag; data == w { data = w } else if a, ok := funds.Get(who); ok { y = a } else if b := a + 1; b > 2 { x = b } else { y = b }"},
	{"if v := x; v > 9 { y = v } else if on { y = v + 1 } else if v, w := on, v; v { y = w } else { on = !v }",
		"if v := x; v > 9 { y = v } else if on { y = v + 1 } else if a, w := on, v; a { y = w } else { on = !a }"},
	{"if v := x; v > 9 { y = v } else if w := y; w > 9 { y = w } else if v := on; v { x = w }",
		"if v := x; v > 9 { y = v } else if w := y; w > 9 { y = w } else if a := on; a { x = w }"},
	{"if v := Narrow[uint8](x); v > 9 {} else if v := 300; v > x { y = v }", "if v := Narrow[uint8](x); v > 9 {} else if w := 300; w > x { y = w }"},
	{"if v, ok := funds[who]; ok { y = v } else if v, ok := total.Get(); ok { y = v + 1 } else if v, ok := funds[Zero()]; ok { y = v + 2 }",
		"if a, b := funds[who]; b { y = a } else if c, d := total.Get(); d { y = c + 1 } else if e, f := funds[Zero()]; f { y = e + 2 }"},
	{"if v := x; v > 9 {} else if v := y; v > 9 { if w := v; w > 1 { x = w } else if w := v + 1; w > 1 { x = w } }\nv := on\non = !v",
		"if v := x; v > 9 {} else if a := y; a > 9 { if w := a; w > 1 { x = w } else if c := a + 1; c > 1 { x = c } }\nd := on\non = !d"},

	{"switch v := next(x); v {\ncase 0:\ny = 1\ndefault:\ny = v\n}", "v := next(x)\nswitch v {\ncase 0:\ny = 1\ndefault:\ny = v\n}"},
	{"switch x++; x {\ncase 0:\ny = 1\ndefault:\ny = x\n}", "x = x + 1\nswitch x {\ncase 0:\ny = 1\ndefault:\ny = x\n}"},
	{"switch x {\ncase 1:\ny = 2\ncase 5:\ny = 3\n}", "switch x {\ncase 1:\ny = 2\ncase 5:\ny = 3\ndefault:\n}"},
	{"switch x {\ncase 1:\ny = 2\n}", "switch x {\ncase 1:\ny = 2\ndefault:\n}"},
	{"switch data {\ndefault:\ny = 4\ncase \"a\":\ny = 2\ncase tag:\ny = 3\n}", "switch data {\ncase \"a\":\ny = 2\ncase tag:\ny = 3\ndefault:\ny = 4\n}"},
	{"switch data {\ncase \"a\":\ny = 2\ndefault:\nreturn\ncase tag:\ny = 3\n}", "switch data {\ncase \"a\":\ny = 2\ncase tag:\ny = 3\ndefault:\nreturn\n}"},
	{"switch next(x) {\ndefault:\ny = 3\n}", "_ = next(x)\ny = 3"},
	{"switch next(x) {}", "_ = next(x)"},
	{"switch {}", ""},
	{"switch {\ndefault:\ny = 3\n}", "y = 3"},
	{"switch {\ncase x > 3:\ny = 2\ncase on, y == 1:\ny = 3\n}", "if x > 3 { y = 2 } else { if on || y == 1 { y = 3 } }"},
	{"switch {\ndefault:\nx = 1\ncase next(x) > 0 && on:\ny = 2\ncase next(y) > 0:\ny = 3\n}", "if next(x) > 0 && on { y = 2 } else { if next(y) > 0 { y = 3 } else { x = 1 } }"},
	{"switch v, ok := found(x); {\ncase ok:\ny = v\n}", "v, ok := found(x)\nif ok { y = v }"},

	// A label changes nothing where it names the nearest statement.
	{"loop:\nfor x < 9 { x = x + 1\nif x == y { continue loop }\nif on { break loop } }", "for x < 9 { x = x + 1\nif x == y { continue }\nif on { break } }"},
	{"loop:\nfor i := range 9 { switch i {\ncase 3:\ncontinue loop\ndefault:\n}\nx = x + i }", "for i := range 9 { switch i {\ncase 3:\ncontinue\ndefault:\n}\nx = x + i }"},
	{"pick:\nswitch x {\ncase 1:\nif on { break pick }\ny = 2\ndefault:\n}", "switch x {\ncase 1:\nif on { break }\ny = 2\ndefault:\n}"},
}

// A jump has no long form, but the optimizer writes the same program as for the
// arm without it. -O 0 keeps the jump where it stands.
var jumps = []struct{ form, long string }{
	{"switch x {\ncase 1:\nif on { break }\ny = 2\ndefault:\ny = 3\n}", "switch x {\ncase 1:\nif on {} else { y = 2 }\ndefault:\ny = 3\n}"},
	{"switch {\ncase x > 3:\nif on { break }\ny = 2\ndefault:\ny = 3\n}", "if x > 3 { if on {} else { y = 2 } } else { y = 3 }"},
	{"out:\nfor range 9 { for j := range 9 { if x == j { continue out }\ny++ } }", "for range 9 { for j := range 9 { if x == j { break }\ny++ } }"},
	{"out:\nfor i := range x { switch i {\ncase 5:\nbreak out\ndefault:\ny++\n} }", "for i := range x { if i == 5 { break } else { y++ } }"},
}

func TestSugarPairs(t *testing.T) {
	for i, p := range slices.Concat(pairs, jumps) {
		for _, avm := range []int{13, 14} {
			for _, plain := range []bool{false, true} {
				if plain && i >= len(pairs) {
					continue
				}
				form, err := BuildWith("p.go", []byte(sugared(p.form)), Options{AVM: avm, Plain: plain})
				if err != nil {
					t.Fatalf("%v\n%s", err, p.form)
				}
				long, err := BuildWith("p.go", []byte(sugared(p.long)), Options{AVM: avm, Plain: plain})
				if err != nil {
					t.Fatalf("%v\n%s", err, p.long)
				}
				if !bytes.Equal(form.Files["approval.bin"], long.Files["approval.bin"]) {
					t.Errorf("AVM %d, plain %v: %d bytes, the long form has %d\n%s\n\n%s", avm, plain, form.Size["approval"], long.Size["approval"], p.form, p.long)
				}
			}
		}
	}
}

func TestAcceptedSugar(t *testing.T) {
	builds := func(src string) {
		t.Helper()
		for _, avm := range []int{13, 14} {
			for _, plain := range []bool{false, true} {
				if _, err := BuildWith("x.go", []byte(src), Options{AVM: avm, Plain: plain}); err != nil {
					t.Errorf("AVM %d, plain %v: %v:\n%s", avm, plain, err, src)
				}
			}
		}
	}
	for _, body := range []string{
		"if x > 1 {} else if x > 0 {}",
		"if v := x; v > 1 {}\nif v := y; v > 1 {}\nv := on\n_ = v", // each name ends with its if
		"switch v := x; {\ncase v > 1:\nw := v\n_ = w\ncase v > 0:\nw := on\n_ = w\n}\nv := 1\n_ = v",
		"switch 3 {\ncase 1, 2:\ndefault:\n}",
		"switch {\ncase true:\ncase false:\ndefault:\n}",
		"switch x {\ncase 1:\nbreak\ndefault:\nbreak\n}\nx = 1",
		"for x < 9 { switch {\ncase on:\nbreak\ncase x > 3:\ncontinue\n}\nx++ }",
		"a:\nfor { b:\nfor x < 9 { for i := range x { if i > y { continue a }\nif on { break b }\nbreak a } } }",
		"a:\nswitch {\ncase on:\nfor { if x > 3 { break a }\nx++ }\n}\nx = 1",
		"x:\nfor i := range rows { for j := range xs { if xs[j] == i { continue x } } }", // labels have names of their own
		// An open group may cross a labelled jump like any other.
		"InnerBegin(pay)\nInnerFee(0)\nout:\nfor on { for j := range x { InnerNext(pay)\nInnerFee(0)\nif j > 3 { continue out } }\nx-- }\nInnerSubmit()",
	} {
		builds(sugared(body))
	}
	// Every path of these returns.
	for _, body := range []string{
		"switch {\ncase x > 1:\nreturn 1\ndefault:\nreturn 2\n}",
		"switch x {\ndefault:\nreturn 1\ncase 1, 2:\nreturn 2\n}",
		"switch x {\ndefault:\nreturn 1\ncase 1:\nTrap()\n}",
		"switch {\ndefault:\nreturn 1\n}",
		"if x > 1 { return 1 } else if x > 0 { return 2 } else { return 3 }",
		"if v := x; v > 1 { return v } else { return 0 }",
		"out:\nfor { for { if x > 3 { x--\ncontinue out }\nreturn x } }",
		"for { switch x {\ncase 1:\nbreak\ndefault:\nreturn 1\n} }",
	} {
		builds(returning(body))
	}
	// A signature program and a clear program can use all of this.
	const forms = "out:\nfor range 3 { for { n++\nif n > 7 { continue out }\nif n == 5 { break out } } }\nswitch {\ncase n > 6, n < 2:\nn -= 1\ndefault:\n}\n"
	mustBuild(t, "//tealgo:lsig\npackage p\n//tealgo:sign pay allow=close,fee,group\nfunc Run(n uint64) bool {\n"+forms+"return txn.RekeyTo == Zero() && n < 5\n}\n")
	mustBuild(t, head+route+"//tealgo:clear\nfunc Clear() bool {\nn := 1\n"+forms+"return n > 3\n}\n")
}

// The bound of a loop holds with jumps to an outer one, and the place of a loop
// without a bound is its own head.
func TestSugarBounds(t *testing.T) {
	cost := func(body string) string {
		t.Helper()
		src := head + "//tealgo:bare call NoOp\nfunc Run() {\nx, y := Btoi(txn.ApplicationArgs[0]), 0\n" + body + "\nLog(Itob(y))\n}\n" + tail
		m := regexp.MustCompile(`"cost":(\d+|\{"at":\[(\d+),(\d+)\])`).FindStringSubmatch(string(mustBuild(t, src).Files["manifest.json"]))
		if m == nil {
			t.Fatal("no cost")
		}
		if m[2] == "" {
			return m[1]
		}
		from, _ := strconv.Atoi(m[2])
		to, _ := strconv.Atoi(m[3])
		return src[from:to]
	}
	for body, want := range map[string]string{
		"out:\nfor { for j := range 4 { if x == j { continue out } }\nbreak }":                               "for",
		"out:\nfor i := range 4 { for x > i { x--\nif x == 7 { continue out } } }":                           "for x > i",
		"out:\nfor range x { for range 4 { y++\nif y == 7 { break out } } }":                                 "for range x",
		"out:\nfor range x % 5 { in:\nfor j := range 4 { switch {\ncase j == x:\nbreak in\n}\nbreak out } }": "",
	} {
		if got := cost(body); want != "" && got != want || want == "" && strings.HasPrefix(got, "for") {
			t.Errorf("%s: %q, want %q", body, got, want)
		}
	}
	// A turn that ends early is no longer than a whole one.
	whole := cost("_ = x\nfor range 5 { for j := range 6 { y += j }\ny *= 2 }")
	early := cost("out:\nfor range 5 { for j := range 6 { if x == j { continue out }\ny += j }\ny *= 2 }")
	a, _ := strconv.Atoi(whole)
	b, _ := strconv.Atoi(early)
	if tests := b - a; tests < 5*6*4 || tests > 5*6*6 { // load, load, == and a jump for each inner turn
		t.Errorf("bounds %s and %s", whole, early)
	}
}

// With names of the same length the maps are equal too, so each step leads to
// the declaration that it belongs to.
func TestNamesAgainInMap(t *testing.T) {
	const form = "if v, ok := found(x); ok { y = v } else if v, ok := found(v + 1); ok { y = v * 2 } else if v := tag + tag; on { data = v } else { data = v + tag }"
	long := strings.NewReplacer("v, ok := found(v + 1); ok { y = v * 2 }", "w, no := found(v + 1); no { y = w * 2 }", "v := tag + tag; on { data = v } else { data = v + tag }", "u := tag + tag; on { data = u } else { data = u + tag }").Replace(form)
	for _, o := range levels {
		a, err := BuildWith("p.go", []byte(sugared(form)), o)
		if err != nil {
			t.Fatal(err)
		}
		b, err := BuildWith("p.go", []byte(sugared(long)), o)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{"approval.bin", "approval.map.json"} {
			if !bytes.Equal(a.Files[file], b.Files[file]) {
				t.Errorf("AVM %d, plain %v: other %s", o.AVM, o.Plain, file)
			}
		}
	}
}

func returning(body string) string {
	return head + "//tealgo:method\nfunc Run(x uint64, on bool) uint64 {\n" + body + "\n}\n" + tail
}

func TestRejectSugar(t *testing.T) {
	for _, tc := range []struct{ id, at, body string }{
		{"E_SYNTAX", "+= 1, 2", "x, y += 1, 2"},
		{"E_SYNTAX", "goto", "a:\nfor on { goto a }"},
		{"E_SYNTAX", "fallthrough", "switch x {\ncase 1:\nfallthrough\ncase 2:\n}"},
		{"E_SYNTAX", "default:\n}", "switch x {\ndefault:\ncase 1:\ndefault:\n}"},
		{"E_SYNTAX", "a:", "a:\nif on {}"},
		{"E_SYNTAX", "a:", "a:\nx++"},
		{"E_SYNTAX", "_:", "_:\nfor on {}"},
		{"E_NAME", "a:", "a:\nfor on {}"},
		{"E_NAME", "a }", "for on { break a }"},
		{"E_NAME", "a:\nfor x", "a:\nfor on { break a }\na:\nfor x < 3 { break a }"},
		{"E_NAME", "x := 1", "if x := 1; on {}"},
		// Only the first statement of an else if can use a name again.
		{"E_NAME", "v := 1; on", "v := x\nif on {} else if v := 1; on { y = v }"},
		{"E_NAME", "v := 1; on", "v := x\nif w := y; on { y = w } else if v := 1; on { y = v }"},
		{"E_NAME", "v, w := 1, 2", "v := x\nif w := y; on { y = w } else if v, w := 1, 2; on { y = v + w }"},
		{"E_NAME", "x := 1", "if v := y; on { y = v } else if x := 1; on { y = x }"},
		{"E_NAME", "total := 1", "if v := y; on { y = v } else if total := 1; on { y = total }"},
		{"E_NAME", "v := 2", "if v := x; on { y = v } else { v := 2\ny = v }"},
		{"E_NAME", "v := 2", "if v := x; v > 1 { v := 2\ny = v }"},
		{"E_NAME", "v := 2", "if v := x; v > 1 {} else if v := y; v > 1 { v := 2\ny = v }"},
		{"E_NAME", "v := 2", "if v := x; v > 1 {} else { if v := 2; on { y = v } }"},
		{"E_NAME", "v := 2", "if v := x; v > 1 {} else if on { if v := 2; on { y = v } }"},
		{"E_NAME", "v := 2", "if v := x; v > 1 {} else if on { if w := 1; w > x {} else if v := 2; on { y = v } }"},
		{"E_NAME", "v := range v", "if v := xs; on {} else { for i, v := range v { y = i + v } }"},
		{"E_NAME", "v bool", "if v := x; v > 1 {} else if on { var v bool\non = v }"},
		{"E_NAME", "v := 1, 2", "if v := x; v > 1 {} else if v, v := 1, 2; on { y = v }"},
		{"E_TYPE", "y = v\n", "if v := x; on { y = v } else if v := data; on { y = v\n}"},
		{"E_TYPE", "v = data", "if v := x; on { y = v } else if v = data; on { y = v }"},
		{"E_NAME", "nope()", "if v := x; on { y = v } else if v := nope(); v { on = v }"},
		{"E_NAME", "v := 2", "switch v := x; {\ncase on:\nv := 2\n}"},
		{"E_NAME", "v\n", "if v := 1; on { y = v }\nx = v\n"},
		{"E_NAME", "nope", "switch {\ncase on, nope:\n}"},
		{"E_NAME", "nope", "switch x {\ncase 1, nope:\n}"},
		{"E_NAME", "nope", "nope += 1"},
		{"E_FLOW", "a\n}", "a:\nfor on { break a }\nfor on {\nbreak a\n}"},
		{"E_FLOW", "a\n}", "a:\nswitch {\ncase on:\ncontinue a\n}"},
		{"E_FLOW", "break", "if on { break }"},
		{"E_FLOW", "continue", "switch {\ncase on:\ncontinue\n}"},
		{"E_FLOW", "x = 1", "a:\nfor { if on { break }\nfor { continue a }\nx = 1 }"},
		{"E_FLOW", "x = 1", "switch {\ncase on:\nbreak\nx = 1\n}"},
		{"E_FLOW", "x = 1", "a:\nfor { for { if on { continue a }\nreturn } }\nx = 1"},
		{"E_TYPE", "funds.Must(who) += 1", "funds.Must(who) += 1"},
		{"E_TYPE", "table.Must(1).Amount++", "table.Must(1).Amount++"},
		{"E_TYPE", "Group(0)", "Group(0).Amount++"},
		{"E_TYPE", "next(1)", "next(1)++"},
		{"E_TYPE", "top", "top++"},
		{"E_TYPE", "i++", "for i := range 3 { i++ }"},
		{"E_TYPE", "++", "m++"},
		{"E_TYPE", "--", "data--"},
		{"E_TYPE", "+= 1", "m += 1"},
		{"E_TYPE", "+= on", "on += on"},
		{"E_TYPE", "+= data", "text += data"},
		{"E_TYPE", "&= m", "m &= m"},
		{"E_TYPE", "data[0]", "data[0] += 1"},
		{"E_TYPE", "Nope++", "row.Nope++"},
		{"E_TYPE", "on]", "xs[on]++"},
		{"E_TYPE", "data)", "xs[next(data)]++"},
		{"E_TYPE", "\"a\"", "switch x {\ncase 1, \"a\":\n}"},
		{"E_TYPE", "1:\n}", "switch x {\ncase 1, 2, 1:\n}"},
		{"E_TYPE", "1:\n}", "switch x {\ndefault:\ncase 1:\ncase 3, 1:\n}"},
		{"E_TYPE", "x:", "switch {\ncase on, x:\n}"},
		{"E_TYPE", "true:\n}", "switch {\ncase true:\ncase true:\n}"},
	} {
		src := sugared(tc.body)
		want(t, tc.id, tc.at, src, strings.Index(src, tc.body))
		if _, err := Build("x.go", []byte(src)); err != nil && strings.Contains(err.Error(), "\n") {
			t.Errorf("one mistake, but\n%v", err)
		}
	}
	// Some path of these does not return.
	for _, body := range []string{
		"switch {\ncase x > 1:\nreturn 1\n}",
		"switch x {\ncase 1:\nreturn 1\n}",
		"switch x {\ncase 1:\nif on { break }\nreturn 2\ndefault:\nreturn 1\n}",
		"if x > 1 { return 1 } else if x > 0 { return 2 }",
		"out:\nfor { for { break out } }",
		"out:\nswitch {\ndefault:\nfor { break out }\n}",
	} {
		want(t, "E_FLOW", "}\n\n//tealgo:clear", returning(body), 0)
	}
	says(t, sugared("funds.Must(who) += 1"), "write it with Set")
	says(t, sugared("m++"), "++ counts in unsigned integers")
	says(t, sugared("a:\nfor on { goto a }"), "use a loop with break or continue")
}

// says requires a text in the first error.
func says(t *testing.T, src, text string) {
	t.Helper()
	if _, err := Build("x.go", []byte(src)); err == nil || !strings.Contains(strings.Split(err.Error(), "\n")[0], text) {
		t.Errorf("got %v, want %q", err, text)
	}
}
