package compiler

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Bit operators on wide integers and loops with a start and a step.

func TestWideBitPairs(t *testing.T) {
	const kinds = "type Flags uint256\nconst mine Flags = 6\nconst six = 6\nfunc id(w uint256) uint256 { Log(Encode(w))\nreturn w }\n"
	const show = "\nLog(Encode(wide))"
	for _, p := range [][2]string{
		{"wide &= wide2", "wide = wide & wide2"},
		{"wide |= wide2", "wide = wide | wide2"},
		{"wide ^= wide2", "wide = wide ^ wide2"},
		{"wide &^= wide2", "wide = wide &^ wide2"},
		{"wide = wide &^ wide2", "wide = wide & ^wide2"},
		{"wide = 6 | wide", "wide = uint256(6) | wide"},
		{"wide = wide ^ six", "wide = wide ^ 6"},
		{"wide = uint256(Flags(wide) & mine | ^Flags(wide2))", "wide = wide & 6 | ^wide2"},
		{"rows := [2]uint256{wide, 0}\nrows[small64(on) - 1] &= id(wide2)\nwide = rows[0]", "rows := [2]uint256{wide, 0}\nj := small64(on) - 1\nrows[j] = rows[j] & id(wide2)\nwide = rows[0]"},
	} {
		same(t, p[0], contest(kinds, p[0]+show), contest(kinds, p[1]+show))
	}
	for _, bits := range []int{72, 80, 120} { // the operators stand for the functions on bytes, whose lengths need no check here
		form := fmt.Sprintf("p, q := Decode[uint%d](data[:%d]), Decode[uint%[1]d](data[x:])\n", bits, bits/8)
		for _, p := range [][2]string{
			{"p &= q", "p = p & q"}, {"p |= q", "p = p | q"}, {"p ^= q", "p = p ^ q"}, {"p &^= q", "p = p &^ q"}, {"p = p &^ q", "p = p & ^q"},
		} {
			same(t, fmt.Sprint(p[0], " of ", bits), contest("", form+p[0]+"\nLog(Encode(p))"), contest("", form+p[1]+"\nLog(Encode(p))"))
		}
	}
	const stored = "var masks = BoxMap[uint64, uint256](\"m\")\n"
	same(t, "a mask in a box", contest(stored, "masks[x] |= wide"), contest(stored, "masks.Set(x, masks.Must(x) | wide)"))
}

// Every width from 72 to 512 has the operators, in constants too. They take
// fewer bytes than the functions on bytes with a check of the length.
func TestWideBits(t *testing.T) {
	for bits := 72; bits <= 512; bits += 8 {
		top := fmt.Sprintf("type Own uint%d\nconst flag Own = 0xf0 | 1<<70\nconst rest Own = flag &^ (1 << 70) ^ ^flag\nfunc mix(x, y Own) Own { return x & y | x ^ rest &^ y | ^x }\n", bits)
		body := "Log(Encode(mix(flag, Decode[Own](data))))"
		for _, o := range levels {
			if _, err := BuildWith("p.go", []byte(contest(top, body)), o); err != nil {
				t.Fatalf("uint%d: %v", bits, err)
			}
		}
	}
	for op, long := range map[string]string{"&": "BytesAnd(%s, %s)", "|": "BytesOr(%s, %s)", "^": "BytesXor(%s, %s)", "&^": "BytesAnd(%s, BytesNot(%s))"} {
		for _, o := range levels {
			short, err := BuildWith("p.go", []byte(contest("", "r := wide "+op+" wide2\nLog(Encode(r))")), o)
			if err != nil {
				t.Fatal(err)
			}
			other, err := BuildWith("p.go", []byte(contest("", "r := Decode[uint256]("+fmt.Sprintf(long, "Encode(wide)", "Encode(wide2)")+")\nLog(Encode(r))")), o)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s: %d bytes and %d units, with functions %d and %d", op, short.Size["approval"], units(t, short), other.Size["approval"], units(t, other))
			if short.Size["approval"] >= other.Size["approval"] || units(t, short) >= units(t, other) {
				t.Errorf("%s is not smaller", op)
			}
		}
	}
	for op, want := range map[string]string{"&": "b&", "|": "b|", "^": "b^", "&^": "b~\nb&"} {
		text := string(mustBuild(t, contest("", "r := wide "+op+" wide2\nLog(Encode(r))")).Files["approval.teal"])
		if !strings.Contains(text, "\nassert\n"+want+"\nlog\n") {
			t.Errorf("%s: want %s\n%s", op, want, text)
		}
	}
	// Functions over several types, a clear program and a signature program.
	mustBuild(t, contest("func low[T ~uint64 | uint128 | ~uint256](a, b T) T { return a &^ b | ^a ^ b }\n", "Log(Itob(low(x, y)) + Encode(low(wide, wide2)))"))
	mustBuild(t, contest("func low[T ~uint64 | uint72 | ~uint120](a, b T) T { return a &^ b | ^a ^ b }\n", "w := Narrow[uint72](wide)\nLog(Itob(low(x, y)) + Encode(low(w, 1)))"))
	mustBuild(t, head+route+"//tealgo:clear\nfunc Clear() bool {\nw := Decode[uint128](ZeroBytes(16))\nreturn ^w | 1 != w\n}\n")
	mustBuild(t, "//tealgo:lsig\npackage p\n//tealgo:sign pay allow=close,fee,group\nfunc Run(w uint256) bool {\nreturn txn.RekeyTo == Zero() && w & 7 == 3\n}\n")
}

// A loop with a start or a step has the program of a loop with a condition that
// keeps its index by hand. Unlike that one it has a bound.
func TestClimbPairs(t *testing.T) {
	const top = "type Place uint64\nconst five Place = 5\nconst last Place = 30\nconst three = 3\n"
	for form, long := range map[string]string{
		"for i := y; i < x; i++ { Log(Itob(i)) }":                                 "if true { i := y\nfor i < x { Log(Itob(i))\ni++ } }",
		"for i := y + 2; i < next(x); i += 8 { Log(Itob(i)) }":                    "if true { i := y + 2\nfor i < next(x) { Log(Itob(i))\ni += 8 } }",
		"for i := 0; i < x; i += three * 2 { if i == y { break }\nLog(Itob(i)) }": "if true { i := 0\nfor i < x { if i == y { break }\nLog(Itob(i))\ni += 6 } }",
	} {
		for _, avm := range []int{13, 14} { // -O 0 keeps a jump to the step
			a, err := BuildWith("p.go", []byte(contest(top, form)), Options{AVM: avm})
			if err != nil {
				t.Fatal(err)
			}
			b, err := BuildWith("p.go", []byte(contest(top, long)), Options{AVM: avm})
			if err != nil {
				t.Fatal(err)
			}
			if string(a.Files["approval.bin"]) != string(b.Files["approval.bin"]) {
				t.Errorf("AVM %d: other bytes, %d and %d: %s", avm, a.Size["approval"], b.Size["approval"], form)
			}
			if units(t, b) >= 0 {
				t.Errorf("AVM %d: a bound for %s", avm, long)
			}
		}
	}
	for _, p := range [][2]string{
		{"for i := 0; i < x; i += 1 { if i == 3 { continue }\nLog(Itob(i)) }", "for i := 0; i < x; i++ { if i == 3 { continue }\nLog(Itob(i)) }"},
		{"for i := (0); i < 9; i++ { Log(Itob(i)) }", "for i := range 9 { Log(Itob(i)) }"},
		{"for i := five; i < last; i += five { Log(Itob(uint64(i))) }", "for i := 5; i < 30; i += 5 { Log(Itob(i)) }"},
		{"for i := Place(x); i < last; i += 2 { Log(Itob(uint64(i))) }", "for i := x; i < 30; i += 2 { Log(Itob(i)) }"},
	} {
		same(t, p[0], contest(top, p[0]), contest(top, p[1]))
	}
	for _, body := range []string{
		"out:\nfor i := y; i < x; i += 2 { for j := i; j < x; j++ { if j == 7 { continue out }\nif j == 9 { break out }\nLog(Itob(j)) } }",
		"for i := x; i < y; i++ {}\nfor i := y; i < x; i += 3 {}\ni := on\n_ = i", // the name ends with the loop
		"for i := Len(data); i < 4096; i += SizeOf[Row2]() { Assert(i > 0) }",
		"for i := 1; i < 18446744073709551615; i += 9223372036854775808 { Log(Itob(i)) }",
		"for i := 5; i < 5; i++ { Log(Itob(i)) }",
		"p := Pair{A: x, B: y}\nfor i := p.A; i < p.B; i += 2 { p.B = p.B - 1 }",
	} {
		for _, o := range levels {
			if _, err := BuildWith("p.go", []byte(contest("type Row2 struct { A uint64; B uint64 }\n", body)), o); err != nil {
				t.Errorf("%v\n%s", err, body)
			}
		}
	}
	mustBuild(t, contest("func sum[T ~uint64](from, to T) T { s := from\nfor i := from; i < to; i += 2 { s += i }\nreturn s }\ntype Place uint64\n", "Log(Itob(sum(x, y) + uint64(sum(Place(x), 9))))"))
	// Calls that change a variable stand in the start and in the bound.
	const turns = "type Turn struct { N uint64 }\nfunc (t *Turn) Next() uint64 { t.N += 2\nreturn t.N }\n"
	mustBuild(t, contest(turns, "t := Turn{N: x}\nfor i := t.Next(); i < 40 + t.Next(); i += 3 { Log(Itob(i + t.N)) }"))
	mustBuild(t, head+route+"//tealgo:clear\nfunc Clear() bool {\nn := 1\nfor i := 3; i < 20; i += 4 { n += i }\nreturn n > 3\n}\n")
	mustBuild(t, "//tealgo:lsig\npackage p\n//tealgo:sign pay allow=close,fee,group\nfunc Run(n uint64) bool {\ns := 0\nfor i := n; i < 20; i += 4 { s += i }\nreturn txn.RekeyTo == Zero() && s > 9\n}\n")
}

// The bound counts turns: what the loop does in Go with the lowest start and
// the highest limit that the program lets through.
func TestClimbBounds(t *testing.T) {
	cost := func(o Options, head, loop string) int {
		t.Helper()
		a, err := BuildWith("p.go", []byte(contest("", head+"\ns := 0\n"+loop+" { s += Btoi(Extract(Hash(sha256, Itob(i)), 0, 8)) % 7 }\nLog(Itob(s))")), o)
		if err != nil {
			t.Fatal(err)
		}
		return units(t, a)
	}
	for _, o := range levels {
		for _, by := range []uint64{1, 2, 7, 8, 40} {
			loop := fmt.Sprintf("for i := y; i < x; i += %d", by)
			given := func(from, to uint64) string { return fmt.Sprintf("Assert(x <= %d && y >= %d)", to, from) }
			// One turn and two turns say what each turn costs.
			one, two := cost(o, given(3, 4), loop), cost(o, given(3, 4+by), loop)
			for _, p := range [][2]uint64{{3, 3 + by}, {3, 4 + 2*by}, {0, 80}, {0, 81}, {1, 80}, {5, 6 + 9*by}, {5, 5 + 9*by}, {77, 80}} {
				turns := 0
				for i := p[0]; i < p[1]; i += by {
					turns++
				}
				if got, want := cost(o, given(p[0], p[1]), loop), one+(turns-1)*(two-one); got != want || two <= one {
					t.Errorf("AVM %d, plain %v, from %d to %d by %d: cost %d, want %d for %d turns", o.AVM, o.Plain, p[0], p[1], by, got, want, turns)
				}
				// With constants alone the turns are known without the analysis.
				fixed := fmt.Sprintf("for i := %d; i < %d; i += %d", p[0], p[1], by)
				if got, want := cost(o, "", fixed), cost(o, "", fmt.Sprintf("for i := range %d", turns)); got != want {
					t.Errorf("AVM %d, plain %v, %s: cost %d, want %d", o.AVM, o.Plain, fixed, got, want)
				}
			}
		}
		if n := cost(o, "", "for i := y; i < x; i += 8"); n >= 0 {
			t.Errorf("AVM %d, plain %v: cost %d without a limit", o.AVM, o.Plain, n)
		}
	}
}

// The figures of the specification, for programs with one method.
func TestFormSizes(t *testing.T) {
	doc, err := os.ReadFile("../docs/TealGo.md")
	if err != nil {
		t.Fatal(err)
	}
	formRow := ""
	const ten, eighty = "Assert(x <= 10)\ns := 0\n", "Assert(x <= 80)\ns := 0\n"
	for _, r := range [][4]string{
		{"`BytesOr` with 1", "const one uint256 = 1\n", "r := Decode[uint256](BytesOr(Encode(wide), Encode(one)))\nLog(Encode(r))", "`wide | 1`"},
		{"", "", "r := wide | 1\nLog(Encode(r))"},
		{"`BytesAnd`", "", "r := Decode[uint256](BytesAnd(Encode(wide), Encode(wide2)))\nLog(Encode(r))", "`wide & wide2`"},
		{"", "", "r := wide & wide2\nLog(Encode(r))"},
		{"`BytesAnd` and `BytesNot`", "", "r := Decode[uint256](BytesAnd(Encode(wide), BytesNot(Encode(wide2))))\nLog(Encode(r))", "`wide &^ wide2`"},
		{"", "", "r := wide &^ wide2\nLog(Encode(r))"},
		{"`i := y` and `for i < x`", "", ten + "i := y\nfor i < x { s += i\ni++ }\nLog(Itob(s))", "`for i := y; i < x; i++`"},
		{"", "", ten + "for i := y; i < x; i++ { s += i }\nLog(Itob(s))"},
		{"`range x - y` with y added", "", ten + "if y < x { for j := range x - y { s += y + j } }\nLog(Itob(s))", "the same"},
		{"", "", ten + "for i := y; i < x; i++ { s += i }\nLog(Itob(s))"},
		{"`for i < x` with `i += 8`", "", eighty + "i := 0\nfor i < x { s += i\ni += 8 }\nLog(Itob(s))", "`for i := 0; i < x; i += 8`"},
		{"", "", eighty + "for i := 0; i < x; i += 8 { s += i }\nLog(Itob(s))"},
		{"`range (x + 7) / 8` times 8", "", eighty + "for j := range (x + 7) / 8 { s += j * 8 }\nLog(Itob(s))", "the same"},
		{"", "", eighty + "for i := 0; i < x; i += 8 { s += i }\nLog(Itob(s))"},
	} {
		var cost, size []string
		for _, v := range []int{13, 14} {
			a, err := BuildWith("p.go", []byte(contest(r[1], r[2])), Options{AVM: v})
			if err != nil {
				t.Fatal(err)
			}
			n := "unknown"
			if c := units(t, a); c >= 0 {
				n = fmt.Sprint(c)
			}
			cost, size = append(cost, n), append(size, fmt.Sprint(a.Size["approval"]))
		}
		if cost[0] != "unknown" {
			cost[0] += " / " + cost[1]
		}
		cells := " | " + cost[0] + " | " + size[0] + " |"
		if r[0] != "" {
			formRow = "| " + r[0] + cells + " " + strings.ReplaceAll(r[3], "wide | 1", "wide \\| 1")
			continue
		}
		if row := formRow + cells; size[0] != size[1] || !strings.Contains(string(doc), row) {
			t.Errorf("docs/TealGo.md lacks %s, sizes %v", row, size)
		}
	}
}

func TestRejectForms(t *testing.T) {
	const top = "type Place uint64\nconst small3 uint8 = 3\nconst zero = 0\n"
	for _, tc := range []struct{ id, at, body, text string }{
		{"E_TYPE", "& big", "big := Big(wide)\nbig = big & big", "use BytesAnd on Magnitude(x) and Magnitude(y)"},
		{"E_TYPE", "&^= big", "big := Big(wide)\nbig &^= big", "use BytesAnd and BytesNot on"},
		{"E_TYPE", "| old", "old := Legacy(wide)\nold = old | old", "use BytesOr on"},
		{"E_TYPE", "^= big", "big := Big(wide)\nbig ^= big", "use BytesXor on"},
		{"E_TYPE", "big\n", "big := Big(wide)\nbig = ^big\n", "use BytesNot on Magnitude(x)"},
		{"E_TYPE", "& Narrow", "w := Narrow[uint120](wide)\nw = w & Narrow[uint72](wide)", "operator & on uint120 and uint72"},
		{"E_TYPE", "0x1", "w := Narrow[uint72](wide)\nw = w & 0x1" + strings.Repeat("0", 18), "does not fit uint72"},
		{"E_TYPE", "| w", "w := Decode[ufixed256x2](Encode(wide))\nw = w | w", "is not defined on ufixed256x2"},
		{"E_TYPE", "& Narrow", "wide = wide & Narrow[uint128](wide)", "operator & on uint256 and uint128"},
		{"E_TYPE", "& x", "wide = wide & x", "operator & on uint256 and uint64"},
		{"E_TYPE", "& data", "data = data & data", "is not defined on bytes"},
		{"E_TYPE", "256", "wide = wide << 256", "uint256 has 256 bits, so nothing is left after this shift"},
		{"E_TYPE", "+ small", "wide = wide + small", "operator + on uint256 and uint8"},
		{"E_TYPE", ">> wide", "x = x >> wide", "operator >> on uint64 and uint256"},
		{"E_TYPE", "0x1", "wide = wide & 0x1" + strings.Repeat("0", 64), "does not fit uint256"},

		{"E_SYNTAX", "i--", "for i := 9; i < 10; i-- {}", "counts up"},
		{"E_SYNTAX", "i -= 2", "for i := 9; i < 10; i -= 2 {}", "counts up"},
		{"E_SYNTAX", "i > 0", "for i := x; i > 0; i-- {}", "use n - 1 - j"},
		{"E_SYNTAX", "i >= 0", "for i := x; i >= 0; i-- {}", "use n - 1 - j"},
		{"E_SYNTAX", "i += -1", "for i := 9; i < 10; i += -1 {}", "counts up"},
		{"E_SYNTAX", "i <= y", "for i := x; i <= y; i++ {}", "write i < n + 1"},
		{"E_SYNTAX", "i < y &&", "for i := x; i < y && on; i++ {}", "leave with break"},
		{"E_SYNTAX", "i *= 2", "for i := x; i < y; i *= 2 {}", "i += step"},
		{"E_SYNTAX", "for", "for i := x; i != y; i++ {}", "i += step"},
		{"E_SYNTAX", "for", "for i := x; y > i; i++ {}", "i += step"},
		{"E_SYNTAX", "for", "for i := x; i < y; y++ {}", "i += step"},
		{"E_SYNTAX", "for", "for i := x; i < y; {}", "i += step"},
		{"E_SYNTAX", "for", "for i := x; ; i++ {}", "i += step"},
		{"E_SYNTAX", "for", "for ; x < y; x++ {}", "i += step"},
		{"E_SYNTAX", "for", "for i, j := x, y; i < j; i++ {}", "i += step"},
		{"E_SYNTAX", "for", "for i := x; i < y; next(1) {}", "i += step"},
		{"E_TYPE", "0 {", "for i := x; i < y; i += 0 {}", "at least 1"},
		{"E_TYPE", "zero {", "for i := x; i < y; i += zero {}", "at least 1"},
		{"E_TYPE", "3 - 3", "for i := x; i < y; i += 3 - 3 {}", "at least 1"},
		{"E_TYPE", "x {", "for i := x; i < y; i += x {}", "the step of a loop is a constant"},
		{"E_TYPE", "next(1) {", "for i := x; i < y; i += next(1) {}", "the step of a loop is a constant"},
		{"E_TYPE", "small3 {", "for i := x; i < y; i += small3 {}", "want uint64, got uint8"},
		{"E_TYPE", "uint64(3)", "for i := Place(x); i < 9; i += uint64(3) {}", "want Place, got uint64"},
		{"E_NAME", "nope {", "for i := x; i < y; i += nope {}", ""},
		{"E_NAME", "nope;", "for i := nope; i < y; i += 2 { Log(Itob(i)) }", ""},
		{"E_NAME", "nope;", "for i := x; i < nope; i += 2 { Log(Itob(i)) }", ""},
		{"E_NAME", "i; i", "for i := i; i < y; i += 2 {}", ""},
		{"E_NAME", "x := 1", "for x := 1; x < y; x += 2 {}", "conflicts"},
		{"E_NAME", "i))\n", "for i := 1; i < y; i += 2 {}\nLog(Itob(i))\n", ""},
		{"E_TYPE", "small;", "for i := small; i < 9; i += 2 {}", "counts in uint64 or a type over it, not in uint8"},
		{"E_TYPE", "wide;", "for i := wide; i < 9; i++ {}", "counts in uint64"},
		{"E_TYPE", "small;", "for i := x; i < small; i += 2 {}", "want uint64, got uint8"},
		{"E_TYPE", "Place(y)", "for i := 1; i < Place(y); i += 2 {}", "want uint64, got Place"},
		{"E_TYPE", "18446744073709551616", "for i := 1; i < 18446744073709551616; i += 2 {}", ""},
		{"E_TYPE", "18446744073709551616", "for i := 1; i < y; i += 18446744073709551616 {}", ""},
		{"E_TYPE", "i = 4", "for i := x; i < y; i += 2 { i = 4 }", "loop binding i cannot be assigned"},
		{"E_TYPE", "i++ }", "for i := x; i < y; i += 2 { i++ }", "loop binding i cannot be assigned"},
		{"E_TYPE", "i = 0", "for i := range x { for i = 0; i < 3; i++ { Log(Itob(i)) } }", "loop binding i cannot be assigned"},
		{"E_TYPE", "i = 0", "for i := 1; i < y; i++ { for i = 0; i < 3; i++ { Log(Itob(i)) } }", "loop binding i cannot be assigned"},
	} {
		src := contest(top, tc.body)
		want(t, tc.id, tc.at, src, strings.Index(src, tc.body))
		says(t, src, tc.text)
		if _, err := Build("x.go", []byte(src)); err != nil && strings.Contains(err.Error(), "\n") {
			t.Errorf("one mistake, but\n%v", err)
		}
	}
}

// The turns of a loop with constants alone are certain, so their members count.
func TestClimbMembers(t *testing.T) {
	src := func(loop, member string) string {
		return inInner(steps.Replace("BEGIN;FEE;" + loop + " {;NEXT;InnerFee(i);};SUBMIT;x = InnerField(" + member + ", Fee)"))
	}
	for _, tc := range []struct{ loop, last, next string }{
		{"for i := 0; i < 6; i += 2", "3", "4"},
		{"for i := 5; i < 12; i += 3", "3", "4"},
		{"for i := 5; i < 11; i += 3", "2", "3"},
		{"for i := 7; i < 7; i += 3", "0", "1"},
		{"for i := x; i < 12; i += 3", "0", "1"},
		{"for i := 5; i < x; i += 3", "0", "1"},
	} {
		mustBuild(t, src(tc.loop, tc.last))
		want(t, "E_INNER", "InnerField("+tc.next, src(tc.loop, tc.next), 0)
	}
}

// Each planted error in a copy of the front end is noticed by the tests above.
// The forms of blocks_test.go and text_test.go are here too. Those in the
// analysis are in the tests of resource.
func TestSeededForms(t *testing.T) {
	for _, c := range []struct{ name, file, old, new string }{
		{"rises by more than it does", "loop.go", "head.Counts = up.by", "head.Counts = 2 * up.by"},
		{"rises by one", "loop.go", "ir.Const{Type: i.Type, Word: up.by}", "ir.Const{Type: i.Type, Word: 1}"},
		{"one constant turn short", "loop.go", "avm.Rounds(low, high, by), avm.Span{}", "avm.Rounds(low+1, high, by), avm.Span{}"},
		{"last constant turn short", "loop.go", "avm.Rounds(low, high, by), avm.Span{}", "avm.Rounds(low, high-1, by), avm.Span{}"},
		{"start that is no constant", "loop.go", "start && end {", "(start || true) && end {"},
		{"members up to the limit", "innerflow.go", "min(code[1].Const.Word, head.Turns)", "code[1].Const.Word"},
		{"step of zero", "loop.go", "k.Word == 0", "false"},
		{"index not below its limit", "loop.go", "test.Op == token.LEQ:", "false:"},
		{"no complement", "number.go", `y = b.one("b~", y.Type, y)`, ""},
		{"other operator", "number.go", `token.OR: "b|", token.XOR: "b^", token.AND_NOT`, `token.OR: "b^", token.XOR: "b|", token.AND_NOT`},
		{"no uint72", "number.go", "return ok && bits > 64", "return ok && bits > 72"},
		{"block without a scope", "body.go", "\t\tb.block(s.List)\n", "\t\tfor _, s := range s.List {\n\t\t\tb.do(s)\n\t\t}\n"},
		{"range that wants a name", "loop.go", "if value == nil && isBlank(key) {", "if false {"},
		{"values without a name", "syntax.go", "isBlank(s.Key) && (s.Value == nil || isBlank(s.Value)) {", "isBlank(s.Key) && s.Value == nil {"},
		{"comment of the group", "arc56.go", "strings.TrimSpace(s.Doc.Text())", "strings.TrimSpace(d.Doc.Text())"},
		{"characters of one byte", "text.go", "itoa(int(r))", "itoa(int(r) & 255)"},
		{"conversion that keeps the type", "defined.go", "return b.one(ir.OpView, t, v)", "return v"},
		{"constant with a type as a string", "text.go", "c.typ == nil && ", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			planted(t, c.file, c.old, c.new, "WideBits|WideBitPairs|ClimbPairs|ClimbBounds|ClimbMembers|RejectForms|BlockPairs|UnnamedBounds|StorageGroup|RejectBlocks|TextPairs|RejectText")
		})
	}
}

// planted changes one place in a copy of the front end and requires one of the
// tests to fail.
func planted(t *testing.T, name, old, new, tests string) {
	t.Parallel()
	file, err := filepath.Abs(filepath.Join("front", name))
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(source), old) != 1 {
		t.Fatalf("%q does not stand once in %s", old, name)
	}
	dir := t.TempDir()
	broken, overlay := filepath.Join(dir, "broken.go"), filepath.Join(dir, "overlay.json")
	text, _ := json.Marshal(map[string]any{"Replace": map[string]string{file: broken}})
	for name, data := range map[string][]byte{broken: []byte(strings.Replace(string(source), old, new, 1)), overlay: text} {
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command("go", "test", "-overlay", overlay, "-vet=off", "-p=1", "-run", "^Test("+tests+")$", ".").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "--- FAIL: Test") || strings.Contains(string(out), "panic:") {
		t.Fatalf("not caught: %v\n%s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if name, ok := strings.CutPrefix(line, "--- FAIL: "); ok {
			t.Log("caught by", name)
		}
	}
}
