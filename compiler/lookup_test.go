package compiler

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// many is a contract with n methods and a constant of some bytes.
func many(name string, n, extra, pad int) string {
	var src strings.Builder
	fmt.Fprintf(&src, "//tealgo:app extra=%d\npackage %s\n//tealgo:bare create NoOp\nfunc Start() {}\n", extra, name)
	for i := range n {
		fmt.Fprintf(&src, "//tealgo:method\nfunc M%d() uint64 { return %d }\n", i, i)
	}
	fmt.Fprintf(&src, "//tealgo:method\nfunc Text() bytes { return %q }\n//tealgo:clear\nfunc Clear() bool { return true }\n", strings.Repeat("x", pad))
	return src.String()
}

func lookedUp(t *testing.T, src string, options Options) *Artifact {
	t.Helper()
	a, err := BuildWith("c.go", []byte(src), options)
	if err != nil {
		t.Fatal(options.Lookup, err)
	}
	return a
}

// most counts the labels of the longest match.
func most(a *Artifact) int {
	n := 0
	for _, in := range a.code["approval"] {
		if in.Op == "match" {
			n = max(n, len(in.Imm))
		}
	}
	return n
}

func TestLookupOption(t *testing.T) {
	for _, n := range []int{1, 2, 3, 6, 12, 24, 60} {
		src := many("c", n, 1, 0)
		sizes := map[string]int{}
		for _, how := range Lookups {
			for _, version := range avm.Versions {
				a := lookedUp(t, src, Options{AVM: version, Lookup: how})
				want := any(how)
				if how == "auto" {
					want = nil
				}
				if got := parsed(t, a)["lookup"]; got != want {
					t.Errorf("%s: the manifest says %v", how, got)
				}
				old := lookedUp(t, src, Options{AVM: version, Lookup: "match"})
				same := bytes.Equal(a.Files["approval.bin"], old.Files["approval.bin"])
				if version == 13 && !same {
					t.Errorf("%s changes a program for AVM 13, where match has one price", how)
				}
				if same != (most(a) == n+1) && n > 1 {
					t.Errorf("%s: longest match %d of %d methods", how, most(a), n+1)
				}
				sizes[how] = len(a.Files["approval.bin"])
			}
			plain := lookedUp(t, src, Options{Plain: true, Lookup: how})
			if old := lookedUp(t, src, Options{Plain: true}); !bytes.Equal(plain.Files["approval.bin"], old.Files["approval.bin"]) || parsed(t, plain)["lookup"] != nil {
				t.Errorf("%s without the optimizer changes the program or the manifest", how)
			}
		}
		if small := lookedUp(t, src, Options{}); len(small.Files["approval.bin"]) != sizes["auto"] {
			t.Error("auto is not the default")
		}
		if sizes["match"] > sizes["auto"] || sizes["auto"] > sizes["cheap"] || (n >= 24) != (sizes["match"] < sizes["auto"]) || (n >= 12) && sizes["match"] == sizes["cheap"] {
			t.Error(n+1, "methods:", sizes)
		}
	}
	if _, err := BuildWith("c.go", []byte(many("c", 1, 0, 0)), Options{Lookup: "fast"}); err == nil || !strings.Contains(err.Error(), "E_TARGET") {
		t.Error("unknown lookup:", err)
	}
}

// No method may cost more than with one match, and all together must cost less.
func TestLookupCosts(t *testing.T) {
	costs := func(src, how string) (all []float64) {
		for _, r := range parsed(t, lookedUp(t, src, Options{Lookup: how}))["routes"].([]any) {
			all = append(all, r.(map[string]any)["resources"].(map[string]any)["cost"].(float64))
		}
		return all
	}
	for n := 3; n <= 40; n++ {
		src := many("c", n, 1, 0)
		old := costs(src, "match")
		for _, how := range []string{"auto", "cheap"} {
			sum := 0.0
			for i, cost := range costs(src, how) {
				if sum += cost - old[i]; cost > old[i] {
					t.Errorf("%d methods, %s: route %d costs %v instead of %v", n+1, how, i, cost, old[i])
				}
			}
			if sum > 0 || sum == 0 && (n >= 24 || how == "cheap" && n >= 8) {
				t.Errorf("%d methods, %s: %v units more for all routes", n+1, how, sum)
			}
		}
	}
}

// Only a miss that fails and does nothing else can do without the length.
func TestLookupMiss(t *testing.T) {
	for _, c := range []struct {
		miss  string
		tests bool
	}{{"Trap()", false}, {"return false", true}, {`Assert(false, "none")`, true}, {"Log(\"miss\")\nTrap()", true}} {
		wires, cases := "", ""
		for i := range 30 {
			wires += fmt.Sprintf("//tealgo:wire call NoOp m%d()void\n", i)
			cases += fmt.Sprintf("case Selector(\"m%d()void\"):\nLog(Itob(%d))\n", i, i)
		}
		src := "//tealgo:app\npackage c\n//tealgo:router\n" + wires + "func Approve() bool {\nif txn.ApplicationID == 0 {\nreturn true\n}\nswitch txn.ApplicationArgs[0] {\n" +
			cases + "default:\n" + c.miss + "\n}\nreturn true\n}\n//tealgo:clear\nfunc Clear() bool { return true }\n"
		for _, how := range []string{"auto", "cheap"} {
			a := lookedUp(t, src, Options{Lookup: how})
			tests := slices.ContainsFunc(a.code["approval"], func(in avm.Ins) bool { return in.Op == "len" })
			if most(a) == 30 || tests != c.tests {
				t.Errorf("%s, %s: longest match %d, length tested %v", c.miss, how, most(a), tests)
			}
		}
	}
}

// Without the option, no program may need another page for its lookup. A
// smaller plan is taken if the best one does not fit, and none at the end.
func TestLookupNearPage(t *testing.T) {
	base := lookedUp(t, many("c", 30, 1, 200), Options{Lookup: "match"})
	room := avm.PageBytes - base.Size["approval"] - base.Size["clear"]
	var steps []int
	for _, spare := range []int{60, 42, 41, 40, 30, 19, 18, 17, 1, 0, -1} {
		src := many("c", 30, 1, 200+room-spare)
		old, auto := lookedUp(t, src, Options{Lookup: "match"}), lookedUp(t, src, Options{})
		was, is := old.Size["approval"]+old.Size["clear"], auto.Size["approval"]+auto.Size["clear"]
		if was != avm.PageBytes-spare {
			t.Fatalf("%d bytes with one match, want %d", was, avm.PageBytes-spare)
		}
		if spare >= 0 && is > avm.PageBytes {
			t.Errorf("the lookup adds a page: %d and %d bytes", was, is)
		}
		if !slices.Contains(steps, is-was) {
			steps = append(steps, is-was)
		}
		// One page is all that this contract may use.
		one := strings.Replace(src, "extra=1", "extra=0", 1)
		if _, err := BuildWith("c.go", []byte(one), Options{}); (err == nil) != (spare >= 0) {
			t.Errorf("one page with %d bytes to spare: %v", spare, err)
		}
	}
	t.Log("added bytes on the way to the end of the page:", steps)
	if len(steps) < 3 || !slices.Contains(steps, 0) {
		t.Error("added bytes:", steps)
	}
	// Who asks for the cheaper lookup gets it, or the usual error.
	src := many("c", 30, 0, 200+room-1)
	if _, err := BuildWith("c.go", []byte(src), Options{Lookup: "cheap"}); err == nil || !strings.Contains(err.Error(), "E_SIZE") {
		t.Error("cheap in a full page:", err)
	}
}

// An embedded program has the lookup of its own build with the options of the
// outer one. So its bytes and digest change with the option.
func TestLookupEmbedded(t *testing.T) {
	inner := many("child", 24, 1, 0)
	outer := `//tealgo:app extra=2
package c
var one = Program("child.go")
//tealgo:bare create NoOp
func Start() {}
//tealgo:method
func Trust(id uint64, code bytes) bool { return code == one.Approval() }
//tealgo:method
func Open() { itxn.Submit(itxn.ApplicationCall{Program: one, Fee: 0}) }
//tealgo:clear
func Clear() bool { return true }
`
	size := map[string]int{}
	for _, how := range []string{"", "match", "cheap"} {
		options := Options{Lookup: how, Module: module("child.go", inner)}
		own := lookedUp(t, inner, Options{Lookup: how})
		a := lookedUp(t, outer, options)
		if !pushed(a, own.Files["approval.bin"]) {
			t.Errorf("%q: the outer program does not hold the bytes of the build of the inner one", how)
		}
		if how != "match" && most(own) == 25 {
			t.Errorf("%q: the inner program has one match", how)
		}
		size[how] = a.Size["approval"] - own.Size["approval"]
		t.Logf("%q: %d bytes with %d of the inner program", how, a.Size["approval"], own.Size["approval"])
	}
	if size[""] != size["match"] || size["cheap"] != size["match"] {
		t.Error("the outer program grows by more than the inner one:", size)
	}
}
