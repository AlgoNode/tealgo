package compiler

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestAcceptedLoops(t *testing.T) {
	for _, body := range []string{
		"for x < 9 { x = x + 1 }",
		"for on && x < 9 || helper(x) == 3 { x = x + 1\nif x == 4 { continue }\nif x == 5 { break } }",
		"for { x = x + 1\nif x == 3 { break } }\nx = 2",
		"for { x = x + 1\nif x == 3 { return } }",
		"for { switch x {\ncase 1:\nreturn\ndefault:\ncontinue\n} }",
		"for { for { if on { break }\nreturn } }",
		"for {}",
		"for true {}",
		"for { for {} }",
		"for { for x > 1 {} }",
		"for { continue }",
		"for false {}\nx = 1",
		"for on { break }\nx = 1",
		"for i := 0; i < x; i++ { x = x - 1 }",
		"for i := 0; i < x - i; i++ {}",
		"for i := 0; i < helper(x); i++ {}",
		"for i := 0; i < i; i++ {}",
		"for i := range x { x = i }",
		"for i := range (3) { x = i }",
		"for i := range top + 1 { x = i }",
		"for i := range Len(data) { x = x + ByteAt(data, i) }",
		"xs := []uint64{x, 2}\nfor i, v := range xs { xs[i] = v + 1\nxs = append(xs, v) }",
		"for i := range []bool{on} { x = i }",
		"for _, v := range []string{text} { Log(StringBytes(v)) }",
		"for _, v := range [][]string{[]string{text}} { x = Len(v) }",
		"xs := []uint8{1}\nxs = append(xs, 2, 255)\nlast := Narrow[uint8](x)\nxs, last = Pop(xs)\nx = Narrow[uint64](last)",
		"xs := avm.append([]string{}, text, AsString(\"b\"))\nxs = append(xs, xs...)\nrest, last := avm.Pop(xs)\nx = Len(rest) + Len(StringBytes(last))",
		"xs := append([]bool{}, on, true)\nxs = append(xs, xs...)\n_, on = Pop(xs)",
		"xs := append([][2]uint64{}, [2]uint64{x, 1})\nx = Len(xs)",
		"xs := append([]address{who}, who)\nx = Len(append(xs, append(xs, who)...))",
	} {
		src := inBody(body)
		for _, v := range []int{13, 14} {
			for _, plain := range []bool{false, true} {
				if _, err := BuildWith("x.go", []byte(src), Options{AVM: v, Plain: plain}); err != nil {
					t.Errorf("AVM %d, plain %v: %v:\n%s", v, plain, err, body)
				}
			}
		}
	}
	// A loop without a condition or break ends the path, as in Go.
	mustBuild(t, head+"//tealgo:method\nfunc Run(x uint64) uint64 { for { x = x + 1\nif x > 9 { return x } } }\n"+tail)
	// A signature program and a clear program can use all of this.
	const forms = "xs = append(xs, xs...)\nfor Len(xs) > 2 { xs, n = Pop(xs) }\nfor i := range n { n = i }\nfor _, x := range xs { n = n + x }\n"
	mustBuild(t, "//tealgo:lsig\npackage p\n//tealgo:sign pay allow=close,fee,group\nfunc Run(xs []uint64, n uint64) bool {\n"+forms+"return txn.RekeyTo == Zero() && n < 5\n}\n")
	mustBuild(t, head+route+"//tealgo:clear\nfunc Clear() bool {\nn, xs := 1, []uint64{3, 4}\n"+forms+"return n > 3\n}\n")
	// The names of the contract come first.
	mustBuild(t, head+"func append(n uint64) uint64 { return n }\n//tealgo:method\nfunc Run() uint64 { return append(1) }\n"+tail)
}

func TestRejectLoops(t *testing.T) {
	for _, tc := range []struct{ id, at, body string }{
		{"E_SYNTAX", "i <= x", "for i := 0; i <= x; i++ {}"},
		{"E_SYNTAX", "for ", "for i := 0; i < x; {}"},
		{"E_SYNTAX", "for ", "for ; x < 3; x++ {}"},
		{"E_TYPE", "x {", "for x {}"},
		{"E_TYPE", "1 {", "for 1 {}"},
		{"E_TYPE", "on {}", "for i := range on {}"},
		{"E_TYPE", "text {}", "for i := range text {}"},
		{"E_TYPE", "text {}", "for i, v := range text {}"},
		{"E_TYPE", "for ", "for i, v := range x {}"},
		{"E_TYPE", "on; i", "for i := 0; i < on; i++ {}"},
		{"E_TYPE", "Big(x)", "for i := range Big(x) {}"},
		{"E_TYPE", "i = 1", "for i := range x { i = 1 }"},
		{"E_TYPE", "v = 1", "for _, v := range []uint64{x} { v = 1 }"},
		{"E_NAME", "i\n", "for i := range x {}\nx = i\n"},
		{"E_NAME", "y < 3", "for y < 3 { y := 1 }"},
		{"E_FLOW", "x = 2", "for {}\nx = 2"},
		{"E_FLOW", "x = 2", "for { if on { return } }\nx = 2"},
		{"E_FLOW", "x = 2", "for { for { break }\nswitch x {\ncase 1:\nreturn\ndefault:\n} }\nx = 2"},
		{"E_FLOW", "x = 2", "for { break\nx = 2 }"},
		// Both are reported although the condition is wrong.
		{"E_TYPE", "x {", "for x { x = on }"},

		{"E_TYPE", "append(", "x = append()"},
		{"E_TYPE", "append(", "_ = append([]uint64{})"},
		{"E_TYPE", "append(", "_ = append([]uint64{}, 1, []uint64{}...)"},
		{"E_TYPE", "x, 1", "_ = append(x, 1)"},
		{"E_TYPE", "data, 1", "_ = append(data, 1)"},
		{"E_TYPE", "[1]uint64{1}, 1", "_ = append([1]uint64{1}, 1)"},
		{"E_TYPE", "on)", "_ = append([]uint64{}, on)"},
		{"E_TYPE", "256)", "_ = append([]uint8{}, 1, 256)"},
		{"E_TYPE", "x)", "_ = append([]uint8{}, x)"},
		{"E_TYPE", "[]uint8{1}...", "_ = append([]uint64{}, []uint8{1}...)"},
		{"E_TYPE", "[1]uint64{1}...", "_ = append([]uint64{}, [1]uint64{1}...)"},
		{"E_SYNTAX", "data...", "Log(data...)"},
		{"E_SYNTAX", "x...", "x = helper(x...)"},
		{"E_TYPE", "x, 1", "for { _ = append(x, 1) }"},
		{"E_TYPE", "data)", "_, _ = Pop(data)"},
		{"E_TYPE", "Pop(", "_, _ = Pop([]uint64{x}, 1)"},
		{"E_TYPE", "Pop(", "_, _ = Pop()"},
		{"E_TYPE", "append(", "append([]uint64{}, 1)"},
	} {
		src := inBody(tc.body)
		from := strings.Index(src, "{\n"+tc.body)
		if strings.Contains(tc.at, "...") { // reported at the dots or the value
			want(t, tc.id, "", src, from)
			continue
		}
		want(t, tc.id, tc.at, src, from)
	}
}

// An open group may cross a loop only in a state that no turn changes.
func TestLoopsAroundGroups(t *testing.T) {
	const open = "InnerBegin(pay)\nInnerFee(0)\n"
	mustBuild(t, inBody(open+"for on { InnerNext(pay)\nInnerFee(0)\non = x > 3\nx = x - 1 }\nInnerSubmit()\nx = InnerField(0, Fee)"))
	mustBuild(t, inBody("for { "+open+"InnerSubmit()\nif on { break } }\nx = InnerField(0, Fee)"))
	for _, tc := range []struct{ at, body string }{
		// No turn of these is certain.
		{"InnerField", open + "for x < 5 { InnerNext(pay)\nInnerFee(0)\nx = x + 1 }\nInnerSubmit()\nx = InnerField(1, Fee)"},
		{"InnerField", open + "for i := range x { InnerNext(pay)\nInnerFee(0) }\nInnerSubmit()\nx = InnerField(1, Fee)"},
		{"InnerField", open + "for i := 0; i < x; i++ { InnerNext(pay)\nInnerFee(0) }\nInnerSubmit()\nx = InnerField(1, Fee)"},
		{"InnerField", "for on { " + open + "InnerSubmit() }\nx = InnerField(0, Fee)"},
	} {
		src := inBody(tc.body)
		want(t, "E_INNER", tc.at, src, strings.Index(src, "{\n"+tc.body))
	}
}

// The bound of a loop is the number that the program enforces, or none.
func TestRunTimeBounds(t *testing.T) {
	cost := func(body string, plain bool) (n int, reason, at string) {
		t.Helper()
		src := head + "func helper(n uint64) uint64 { return n }\nfunc odd(n uint64) uint64 { if n < 5 { return 4 }\nreturn n }\n//tealgo:method\nfunc Run(x uint64, on bool, xs []uint64) {\n" + body + "\n}\n" + tail
		a, err := BuildWith("x.go", []byte(src), Options{Plain: plain})
		if err != nil {
			t.Fatalf("%v:\n%s", err, body)
		}
		var m struct {
			Routes []struct {
				Signature string
				Resources struct{ Cost json.RawMessage }
			}
		}
		if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
			t.Fatal(err)
		}
		for _, r := range m.Routes {
			var why struct {
				Unknown string
				At      [2]int
			}
			if r.Signature == "" {
				continue
			} else if json.Unmarshal(r.Resources.Cost, &n) != nil {
				if err := json.Unmarshal(r.Resources.Cost, &why); err != nil {
					t.Fatal(err)
				}
			}
			return n, why.Unknown, src[why.At[0]:why.At[1]]
		}
		t.Fatal("no route")
		return
	}
	for _, plain := range []bool{false, true} {
		var base [2]int
		for i, n := range []int{10, 20} {
			base[i], _, _ = cost(fmt.Sprintf("for range %d { Log(\"ab\") }", n), plain)
		}
		turn := (base[1] - base[0]) / 10
		for _, body := range []string{
			"Assert(x <= 10)\nfor range x { Log(\"ab\") }",
			"Assert(x < 11)\nfor i := 0; i < x; i++ { Log(\"ab\") }",
			"if x > 10 { return }\nfor range x { Log(\"ab\") }",
			"for range x % 11 { Log(\"ab\") }",
			"Assert(Len(xs) <= 10)\nfor range xs { Log(\"ab\") }",
			"Assert(Len(xs) <= 10)\nfor range Len(xs) { Log(\"ab\") }",
			"for range 10 { if on { break }\nLog(\"ab\") }",
		} {
			if n, why, _ := cost(body, plain); why != "" || n < 10*turn || n > 17*turn+150 {
				t.Errorf("plain %v: cost %d (%s), one turn %d:\n%s", plain, n, why, turn, body)
			}
		}
		for body, at := range map[string]string{
			"for on { Log(\"ab\") }":                            "for on",
			"for i := 0; i < 9; i++ {}\nfor { Log(\"ab\") }":    "for",
			"for range x { Log(\"ab\") }":                       "for range x",
			"for i := 0; i < x ; i++ { Log(\"ab\") }":           "for i := 0; i < x ; i++",
			"for i := range 3 { for x < 9 { x = x + i } }":      "for x < 9",
			"for { for i := range 3 { if i == x { return } } }": "for",
			// The optimizer lets both loops start in one place.
			"for { for { if on { break }\nLog(\"ab\") }\nif x > 5 { break } }":                             "for",
			"for { for { for { if on { break }\nLog(\"ab\") }\nif x > 5 { break } }\nif x > 7 { break } }": "for",
			"for { for on { Log(\"ab\") }\nif x > 5 { break } }":                                           "for on",
			"for on { for i := range 3 { x = x + i } }":                                                    "for on",
			"for { EnsureBudget(700, GroupCredit) }":                                                       "for",
			"Assert(x <= 10)\nfor on { for range x { Log(\"ab\") } }":                                      "for on",
			"Assert(Len(xs) <= 10)\nfor on { xs = append(xs, 1)\nfor range xs { Log(\"ab\") } }":           "for on",
			"for i := 0; i < odd(x); i++ { Log(\"ab\") }":                                                  "for i := 0; i < odd(x); i++",
			"for i := 0; i < helper(x); i++ { Log(\"ab\") }":                                               "for i := 0; i < helper(x); i++",
			"for range 3 { if on { continue }\nfor { if x > 5 { break }\nx = x + 1 } }\nLog(\"a\")":        "for",
		} {
			if n, why, got := cost(body, plain); why != "a loop without a known bound" || got != at {
				t.Errorf("plain %v: cost %d (%q at %q), want an unknown at %q:\n%s", plain, n, why, got, at, body)
			}
		}
	}
}
