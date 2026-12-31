package compiler

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/front"
)

const unusedTop = `
type Leg struct { N uint64; M [2]uint64 }
type Counter struct { N uint64 }
func (c *Counter) Add(by uint64) { c.N += by }
func (c Counter) Get() uint64 { return c.N }
func f(a uint64) uint64 { return a + 1 }
func two(a uint64) (uint64, uint64) { return a, a }
func named(a uint64) (left, right uint64) { return }
`

// unusedStubs is what the bodies need of TealGo, for the compiler of Go. There
// an index and a number without a type are an int, here a uint64.
const unusedStubs = "package p\ntype uint64 = int\ntype bytes []byte\nfunc Log(b bytes) {}\nfunc Itob(n uint64) bytes { return nil }\n"

// unusedInGo asks the type checker of Go. Any other error than an unused
// variable is one of the test.
func unusedInGo(t *testing.T, body string) (out []string) {
	t.Helper()
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, "p.go", unusedStubs+unusedTop+"func run(n uint64) {\n"+body+"\n}\n", 0)
	if err != nil {
		t.Fatalf("%v\n%s", err, body)
	}
	first := files.Position(file.Decls[len(file.Decls)-1].(*ast.FuncDecl).Body.Pos()).Line
	config := types.Config{Error: func(err error) {
		var e types.Error
		name, ok := "", errors.As(err, &e)
		if ok {
			name, ok = strings.CutPrefix(e.Msg, "declared and not used: ")
		}
		if !ok {
			t.Fatalf("Go: %v\n%s", err, body)
		}
		at := files.Position(e.Pos)
		out = append(out, fmt.Sprintf("%s %d:%d", name, at.Line-first, at.Column))
	}}
	config.Check("p", files, []*ast.File{file}, nil)
	slices.Sort(out)
	return out
}

func unusedHere(t *testing.T, body string) (out []string) {
	t.Helper()
	head := "//tealgo:app\npackage p\n" + unusedTop + "//tealgo:method\nfunc Run(n uint64) {\n"
	_, err := Build("p.go", []byte(head+body+"\n}\n"+tail))
	var errs front.Errors
	if err != nil && !errors.As(err, &errs) {
		t.Fatalf("%v\n%s", err, body)
	}
	for _, e := range errs {
		name, _, ok := strings.Cut(e.Reason, " is declared and not used: ")
		if !ok || e.ID != "E_FLOW" {
			t.Fatalf("%v\n%s", e, body)
		}
		out = append(out, fmt.Sprintf("%s %d:%d", name, e.Line-strings.Count(head, "\n"), e.Col))
	}
	slices.Sort(out)
	return out
}

// Go and TealGo find the same unused variables at the same places.
func TestUnusedAsInGo(t *testing.T) {
	found := 0
	check := func(body string) {
		t.Helper()
		want := unusedInGo(t, body)
		if got := unusedHere(t, body); !slices.Equal(got, want) {
			t.Errorf("found %q, Go finds %q in\n%s", got, want, body)
		}
		found += len(want)
	}
	for _, body := range []string{
		"x := n", "var x uint64", "var x uint64 = n", "var x, y = n, n\n_ = y", "x := n\nx = 5", "x := n\n_ = x", "x := n\nx++", "x := n\nx += 2",
		"x := n\nx = x + 1", "x, y := two(n)\nLog(Itob(y))", "x, _ := two(n)", "x, y := two(n)\nx, y = y, x", "x, y := two(n)\nx, z := two(y)\n_ = z",
		"n = 5", "for i := range n {\nLog(Itob(n))\n}", "for i := range n {\nLog(Itob(i))\n}", "for range n {\n}", "for i, v := range [2]uint64{n, n} {\nLog(Itob(v))\n}",
		"for i, v := range [2]uint64{n, n} {\nLog(Itob(i))\n}", "for _, v := range [2]uint64{n, n} {\n}", "for i := n; i < 5; i++ {\n}",
		"leg := Leg{N: n}", "leg := Leg{N: n}\nleg.N = 5", "leg := Leg{N: n}\nleg.M[1] = 5", "leg := Leg{N: n}\nleg = Leg{N: 3}", "list := [2]uint64{n, n}\nlist[0] = 1",
		"list := []uint64{n}\nlist = append(list, n)", "N := n\nleg := Leg{N: 5}\n_ = leg.N", "N := n\nleg := Leg{N: N}\n_ = leg", "M := n\nleg := Leg{N: 5}\n_ = leg.M",
		"c := Counter{N: n}\nc.Add(5)", "c := Counter{N: n}\n_ = c.Get()", "i := n\nlist := [2]uint64{n, n}\nlist[i] = 1",
		"if x := f(n); x > 3 {\n}", "if x, y := two(n); x > 3 {\n}", "if x := f(n); n > 3 {\n} else {\nLog(Itob(x))\n}", "switch x := f(n); x {\ncase 1:\n}", "switch x := f(n); n {\ncase 1:\n}",
		"switch n {\ncase 1:\nx := n\ndefault:\nx := n\n_ = x\n}", "x := n\n{\nx = 5\n}",
		"var a, b uint64\na, b = b, a", "var a, b uint64\na = b", "a, b := n, n\nb, c := a, n\n_ = c", "x := n\nfor x < 5 {\nx = 7\n}",
		"outer:\nfor i := range n {\nfor {\ncontinue outer\n}\n}",
	} {
		check(body)
	}
	// Bodies with nested scopes, which use the same few names again.
	r := rand.New(rand.NewPCG(262, 1))
	for range 400 {
		check(unusedBody(r, []map[string]bool{{"n": true}}, 3))
	}
	if found < 300 {
		t.Errorf("only %d unused variables", found)
	}
}

// unusedBody writes statements. Its scopes say which names are variables and not
// the bindings of a loop, which nothing assigns.
func unusedBody(r *rand.Rand, scopes []map[string]bool, depth int) string {
	scopes = append(slices.Clone(scopes), map[string]bool{})
	names := []string{"a", "b", "c", "d", "e", "g", "h"}
	free := func(name string) bool { // a name hides no other one
		return !slices.ContainsFunc(scopes, func(s map[string]bool) bool { _, ok := s[name]; return ok })
	}
	some := func(any bool) string {
		var list []string
		for _, s := range scopes {
			for name, variable := range s {
				if any || variable {
					list = append(list, name)
				}
			}
		}
		slices.Sort(list)
		return list[r.IntN(len(list))]
	}
	known := func() string { return some(true) }
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	inner := func(variable bool, names ...string) string {
		scope := map[string]bool{}
		for _, name := range names {
			scope[name] = variable
		}
		return unusedBody(r, append(slices.Clone(scopes), scope), depth-1)
	}
	for range 2 + r.IntN(4) {
		scope, name, other := scopes[len(scopes)-1], names[r.IntN(len(names))], names[r.IntN(len(names))]
		kind := r.IntN(12)
		if depth == 0 {
			kind %= 7
		}
		switch kind {
		case 0, 1:
			if from := known(); free(name) {
				add("%s := f(%s)", name, from)
				scope[name] = true
			}
		case 2:
			if free(name) && name != other && (free(other) || scope[other]) {
				add("%s, %s := two(%s)", name, other, known())
				scope[name], scope[other] = true, true
			}
		case 3:
			if free(name) {
				add("var %s uint64", name)
				scope[name] = true
			}
		case 4, 5:
			add("%s = %s", some(false), []string{"3", known()}[r.IntN(2)])
		case 6:
			if r.IntN(3) == 0 {
				add("%s++", some(false))
			} else {
				add([]string{"Log(Itob(%s))", "_ = %s"}[r.IntN(2)], known())
			}
		case 7:
			if !free(name) {
				break
			}
			add("for %s := range %s {\n%s\n}", name, known(), inner(false, name))
		case 8:
			if !free(name) {
				break
			}
			add("if %s := f(%s); %s > 3 {\n%s\n}", name, known(), []string{name, "n"}[r.IntN(2)], inner(true, name))
		case 9:
			add("{\n%s\n}", inner(true))
		case 10:
			add("switch %s {\ncase 1:\n%s\ndefault:\n%s\n}", known(), inner(true), inner(true))
		case 11:
			if name != other && free(name) && free(other) {
				add("for %s, %s := range [2]uint64{%s, 1} {\n%s\n}", name, other, known(), inner(false, name, other))
			}
		}
	}
	return strings.Join(out, "\n")
}

// The message names the variable and the repair, and an error elsewhere in the
// function comes alone.
func TestRejectUnused(t *testing.T) {
	refusals(t, []struct{ at, body, reason string }{
		{"a :=", "a := x", "E_FLOW: a is declared and not used: remove it, or write _ = x to run what is on the right alone"},
		{"a uint64", "var a uint64", "E_FLOW: a is declared and not used: remove it"},
		{"a, _", "a, _ := total.Get()", "E_FLOW: a is declared and not used: write _ in its place"},
		{"i :=", "for i := range x { total = x }", "E_FLOW: i is declared and not used: write for range x"},
		{"i, v", "for i, v := range xs { total = v }", "E_FLOW: i is declared and not used: write _ in its place"},
		{"v :=", "for i, v := range xs { total = i }", "E_FLOW: v is declared and not used: leave it out, as in for i := range x"},
		{"a := x\na = y", "a := x\na = y", "E_FLOW: a is declared and not used: remove it, or write _ = x to run what is on the right alone"},
		{"who\n", "a := x\ntotal = who\n", "E_TYPE: want uint64, got address"},
	}, func(body string) string { return strings.Replace(hinted, "%s", body, 1) })
}
