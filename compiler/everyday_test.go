package compiler

import (
	"strings"
	"testing"
)

// Statements and declarations of everyday Go work together. Each source has
// the programs of its long form.
func TestEverydayTogether(t *testing.T) {
	const state = "type State uint64\n"
	const group = state + "const (\nIdle State = iota\nBusy\nDone\n)\nconst mask = 7 &^ 2\n"
	for _, c := range []struct{ name, top, body, longTop, long string }{
		{"switch over a number type", group, "s := State(x)\nswitch s {\ncase Idle:\nx = 1\ncase Busy + 1:\nx = 2\ncase 9:\nx = 3\n}\nLog(Itob(x))",
			"", "s := x\nswitch s {\ncase 0:\nx = 1\ncase 2:\nx = 2\ncase 9:\nx = 3\ndefault:\n}\nLog(Itob(x))"},
		{"several constants of a number type", group, "s := State(x)\nswitch s {\ncase Idle, Busy + 1, 2 + 1:\nx = 1\ncase mask, State(7):\nx = 2\n}\nLog(Itob(x))",
			"", "s := x\nswitch s {\ncase 0, 2, 3:\nx = 1\ncase 5, 7:\nx = 2\n}\nLog(Itob(x))"},
		{"operators on a number type", group, "s := State(x)\ns += Busy\ns++\ns <<= 2\ns &^= 1\nLog(Itob(uint64(s)))",
			"", "s := x\ns = s + 1\ns = s + 1\ns = s << 2\ns = s & ^uint64(1)\nLog(Itob(s))"},
		{"operators on a named result", "func f(a uint64) (sum uint64, ok bool) {\nfor i := range 4 {\nif i == a { return }\nsum += i\n}\nok = sum > 2\nreturn\n}", "n, ok := f(x)\nLog(Itob(n) + Encode(ok))",
			"func f(a uint64) (uint64, bool) {\nsum := 0\nok := false\nfor i := range 4 {\nif i == a { return sum, ok }\nsum = sum + i\n}\nok = sum > 2\nreturn sum, ok\n}", "n, ok := f(x)\nLog(Itob(n) + Encode(ok))"},
		{"first statement with a built-in", "", "if least := min(x, y); least > 3 {\nLog(Itob(least))\n} else if most := max(x, y); most > len(data) {\nLog(Itob(most))\n}",
			"", "least := min(x, y)\nif least > 3 {\nLog(Itob(least))\n} else {\nmost := max(x, y)\nif most > Len(data) {\nLog(Itob(most))\n}\n}"},
		{"fields of a zero value", "", "var p Pair\np.A += x\np.B--\nLog(Encode(p))", "", "p := Pair{}\np.A = p.A + x\np.B = p.B - 1\nLog(Encode(p))"},
	} {
		same(t, c.name, declared(c.top, c.body), declared(c.longTop, c.long))
	}

	// The compiler knows the values of the cases, however they are written.
	twice := declared(group, "switch State(x) {\ncase mask, 1:\nx = 1\ncase State(5):\nx = 2\n}")
	want(t, "E_TYPE", "State(5)", twice, 0)

	// A panic ends a path of every new form.
	for _, body := range []string{
		"switch { case a > 3: return 1\ndefault: panic(\"no\") }",
		"switch a { case 1, 2: panic(\"low\")\ndefault: return a }",
		"if b := a; b > 3 { return b } else if b > 2 { panic(\"two\") } else { return 0 }",
		"outer:\nfor {\nfor { if a > 9 { break outer }\na++ }\n}\npanic(\"after\")",
	} {
		mustBuild(t, declared("func f(a uint64) (r uint64) {\n"+body+"\n}", "x = f(y)"))
	}
	open := declared("func f(a uint64) (r uint64) {\nswitch { case a > 3: panic(\"no\") }\n}", "x = f(y)")
	want(t, "E_FLOW", "}", open, strings.Index(open, "panic(")+13)
}
