package compiler

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/docs"
)

// TestSpecificationTable has a program for every row of "Invalid source or
// program" in docs/TealGo.md. The document gives the diagnostic.
func TestSpecificationTable(t *testing.T) {
	doc, err := os.ReadFile("../docs/TealGo.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, ok := strings.Cut(string(doc), "| Invalid source or program | Required diagnosis |\n|---|---|\n")
	table, _, _ = strings.Cut(table, "\n\n")
	if !ok {
		t.Fatal("missing table")
	}
	entry := func(params, body string) string {
		return head + "//tealgo:method\nfunc F(" + params + ") {\n" + body + "\n}\n" + tail
	}
	tests := map[string][][2]string{ // marker, source
		"Two unannotated helpers with no approval entry": {{"//tealgo:app", head + "func a() {}\nfunc b() {}\n" + tail}},
		"Method accepting `Raw[pay]` or a raw packed-tail parameter": {
			{"pay]", entry("a Raw[pay]", "")},
			{"(a uint64", entry("a uint64, b uint64, c uint64, d uint64, e uint64, f1 uint64, g uint64, h uint64, i uint64, j uint64, k uint64, l uint64, m uint64, n uint64, o Raw[bool], q bool", "")}},
		"`x, y := MulWide(1, 2)` followed by `z := x + true`": {{"+ true", entry("", "x, y := MulWide(1, 2)\nz := x + true\n_ = y\n_ = z")}},
		"`if 1 {}` or `GPut(\"k\", true)`":                    {{"1 {", entry("", "if 1 {}")}, {"true", strings.Replace(entry("", "GPut(\"k\", true)"), "//tealgo:app", "//tealgo:app global=1,1", 1)}},
		"Duplicate wire selector for one phase/action":        {{"//tealgo:method\nfunc G", head + "//tealgo:method call NoOp name=g\nfunc F(a uint64) {}\n//tealgo:method\nfunc G(a uint64) {}\n" + tail}},
		"`BigDiv(LegacyMul(x,y),z)` with legacyuint inputs x and y": {
			{"LegacyMul", entry("a uint64", "x := Legacy(a)\ny := Legacy(a)\nz := Big(a)\n_ = BigDiv(LegacyMul(x,y),z)")}},
		"`price.Set(true)` on Global[uint64]":            {{"true", inBody("price.Set(true)")}},
		"Low-level GPut with omitted global reservation": {{"GPut", entry("", "GPut(\"k\", 1)")}},
		"`itxn.Payment` without Fee in Submit":           {{"", entry("a address", "itxn.Submit(itxn.Payment{Receiver: a, Amount: 1})")}},
		"Readonly entry calls helper with Local.Set":     {{"g(a)\n", head + "var s = Local[uint64](\"s\")\nfunc g(a address) { s.Set(a, 1) }\n//tealgo:readonly\nfunc F(a address) {\ng(a)\n}" + tail}},
		"Value function with a missing return path":      {{"", head + "func g(on bool) uint64 {\nif on { return 1 }\n}\n" + route + tail}},
		"Inner member without a fee choice":              {{"", entry("", "InnerBegin(pay)\nInnerSubmit()")}},
		"Clear calls a helper that touches a box":        {{"", head + route + "func g() { _ = BoxDelete(\"b\") }\n//tealgo:clear\nfunc Clear() bool {\ng()\nreturn true\n}"}},
		"Serialized pair exceeds the declared pages":     {{"", entry("", "Log(\""+strings.Repeat("a", 1500)+"\")\nLog(\""+strings.Repeat("b", 1500)+"\")")}},
	}
	rows := strings.Split(table, "\n")
	for _, row := range rows {
		cells := strings.Split(row, " | ")
		text, id := strings.TrimPrefix(cells[0], "| "), regexp.MustCompile(`E_[A-Z]+`).FindString(row)
		if len(tests[text]) == 0 || id == "" {
			t.Errorf("no program for %q", text)
		}
		for _, tc := range tests[text] {
			want(t, id, tc[0], tc[1], 0)
		}
	}
	if len(rows) != len(tests) {
		t.Errorf("%d rows, %d tests", len(rows), len(tests))
	}
}

// TestEveryBuiltin calls every listed name in both spellings. One without a
// lowering would panic instead of giving a diagnostic.
func TestEveryBuiltin(t *testing.T) {
	_, rest, _ := strings.Cut(docs.Intrinsics, "## Signatures\n")
	table, _, _ := strings.Cut(rest, "\n## ")
	count := 0
	for _, row := range regexp.MustCompile("(?m)^\\| `([^`]+)` \\|").FindAllStringSubmatch(table, -1) {
		for _, name := range strings.Fields(row[1]) {
			count++
			for _, src := range []string{inBody(name + "()"), inBody("avm." + name + "()"), inBody("_ = " + name + "(1, 2, 3, 4, 5, 6, 7)")} {
				if _, err := Build("p.go", []byte(src)); err != nil && strings.Contains(err.Error(), "E_NAME") {
					t.Errorf("%s: %v", name, err)
				}
			}
		}
	}
	if count != 190 {
		t.Errorf("%d names", count)
	}
}

// TestPageBoundaries fills one, four and eight pages exactly, then adds a byte.
func TestPageBoundaries(t *testing.T) {
	for _, extra := range []int{0, 3, 7} {
		limit := 2048 * (extra + 1)
		source := func(size int) string {
			s := fmt.Sprintf("//tealgo:app extra=%d\npackage p\n//tealgo:method\nfunc Run() {\n", extra)
			blocks := (limit - 700) / 1000 // of 1,000 bytes, then the rest
			for i := range blocks {
				s += "Log(\"" + strings.Repeat(string(rune('a'+i)), 1000) + "\")\n"
			}
			return s + "Log(\"" + strings.Repeat("z", size-1000*blocks) + "\")\n}" + tail
		}
		for _, plain := range []bool{false, true} {
			at, options := limit-400, Options{Plain: plain}
			first, err := BuildWith("p.go", []byte(source(at)), options)
			if err != nil {
				t.Fatal(err)
			}
			at += limit - first.Size["approval"] - first.Size["clear"]
			full, err := BuildWith("p.go", []byte(source(at)), options)
			if err != nil || full.Size["approval"]+full.Size["clear"] != limit {
				t.Fatalf("extra=%d: %v", extra, err)
			}
			_, err = BuildWith("p.go", []byte(source(at+1)), options)
			text := fmt.Sprintf("E_SIZE: approval %d and clear %d bytes need extra=%d, declared %d", full.Size["approval"]+1, full.Size["clear"], extra+1, extra)
			if err == nil || !strings.Contains(err.Error(), text) {
				t.Errorf("got %v, want %s", err, text)
			}
		}
	}
}

// Text and raw bytes have the same encoding but different names.
func TestWireNames(t *testing.T) {
	a := mustBuild(t, head+"//tealgo:method\nfunc F(a string, b bytes, c [32]byte, d [32]uint8, e address) {}\n"+tail)
	if s := string(a.Files["manifest.json"]); !strings.Contains(s, "f(string,byte[],byte[32],uint8[32],address)void") {
		t.Error(s)
	}
}

func TestByteOrderMark(t *testing.T) {
	src := head + route + tail
	if string(mustBuild(t, "\ufeff"+src).Files["approval.bin"]) != string(mustBuild(t, src).Files["approval.bin"]) {
		t.Error("the mark changes the program")
	}
	want(t, "E_DIRECTIVE", "//tealgo:app", "\ufeff/* x */ "+src, 0)
	want(t, "E_PARSE", "\ufeffpackage", "//tealgo:app\n\ufeffpackage p\n"+route+tail, 0)
}

// A jump table reaches 32 KB. Eight pages end long before that.
func TestRejectFarLabels(t *testing.T) {
	var s strings.Builder
	s.WriteString("//tealgo:app extra=7\npackage p\n")
	for i := range 120 {
		fmt.Fprintf(&s, "//tealgo:method\nfunc M%d() { Log(\"%s%04d\") }\n", i, strings.Repeat("z", 400), i)
	}
	for _, plain := range []bool{false, true} {
		if _, err := BuildWith("p.go", []byte(s.String()+tail), Options{Plain: plain}); err == nil || !strings.Contains(err.Error(), "E_LAYOUT") {
			t.Error(plain, err)
		}
	}
}
