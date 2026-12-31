package compiler

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The optimizer never decides whether a program is accepted. Every form here
// lets it know a way or a failure through a constant, a call or dead code.
var bothLevels = []struct{ name, top, body string }{
	{"switch of a known text", "", "x := \"abc\"\nswitch x {\ncase \"a\":\nreturn 1\ncase \"abc\":\nreturn 2\n}\nreturn 3"},
	{"switch of a known text in a helper", "func kind(x bytes) uint64 {\nswitch x {\ncase \"a\":\nreturn 1\ncase \"b\", \"c\":\nreturn 2\n}\nreturn 3\n}", "return kind(\"b\")"},
	{"switch of a known text without a case", "func kind(x bytes) uint64 {\nswitch x {\ncase \"a\":\nreturn 1\n}\nreturn 3\n}", "return kind(\"\")"},
	{"switch of a known wide number", "", "var x uint256 = 7\nswitch x {\ncase 1:\nreturn 1\ncase 7:\nreturn 2\n}\nreturn 3"},
	{"switch of a zero", "", "var x uint256\nswitch x {\ncase 0:\nreturn 1\n}\nreturn 3"},
	{"switch with the largest number", "", "switch n {\ncase 3:\nreturn 1\ncase 1<<64 - 1:\nreturn 2\n}\nreturn 3"},
	{"function that only fails", "func fail() { panic(\"x\") }", "if n > 100 {\nfail()\n}\nreturn 1"},
	{"function that only fails, in both places", "func fail() { panic(\"x\") }", "if n > 100 {\nfail()\n}\nif n == 50 {\nfail()\n}\nreturn 1"},
	{"function that only fails, in both ways", "func fail() { panic(\"x\") }", "if n > 100 {\nfail()\n} else {\nfail()\n}\nreturn 1"},
	{"function that only fails, in a function", "func fail() { Trap() }\nfunc outer() { fail() }", "if n < 100 {\nreturn 2\n} else {\nouter()\n}\nreturn 1"},
	{"function that only fails, with a result", "func fail(a uint64) uint64 { panic(\"x\") }", "if n > 100 {\nreturn fail(n)\n}\nreturn 1"},
	{"function that only fails, in a loop", "func fail() { panic(\"x\") }", "for i := range n {\nif i > 10 {\nfail()\n}\n}\nreturn 1"},
	{"function that only fails, logged", "var ErrX = errors.Logged(\"X\", \"the x\")\nfunc fail() { panic(ErrX) }", "if n > 100 {\nfail()\n}\nreturn 1"},
	{"method that only fails", "type T uint64\nfunc (t T) fail() { panic(\"x\") }", "if n > 100 {\nT(n).fail()\n}\nreturn 1"},
	{"function that only fails, behind the same test twice", "func fail() { panic(\"x\") }", "if n > 100 {\nfail()\n}\nif n > 100 {\nfail()\n}\nreturn 1"},
	{"function that only fails, behind the test of a loop", "func fail() { panic(\"x\") }", "for range 3 {\nif n > 100 {\nfail()\n}\n}\nreturn 1"},
	{"function that only fails, behind an assertion", "func fail() { panic(\"x\") }", "Assert(n <= 100)\nif n > 100 {\nfail()\n}\nreturn 1"},
	{"function that only fails both ways", "var ErrLow = errors.Logged(\"LOW\", \"low\")\nfunc fail() { panic(ErrLow) }\nfunc need(x, ok bool) bool {\nif !ok {\npanic(\"need\")\n}\nreturn x\n}", "v := n > 5\nif need(v, v || true) || !v {\nfail()\n}\nreturn 1"},
	{"check of a constant", "func check(ok bool) {\nif !ok {\npanic(\"x\")\n}\n}", "if n > 100 {\ncheck(false)\n}\nreturn 1"},
	{"values that nobody uses before a failure", "", "if n > 100 {\nx := AddWrap(n, 5)\ny := txn.Fee\n_ = x\n_ = y\npanic(\"x\")\n}\nreturn 1"},
	{"assignment before a failure", "", "x := n\nif n > 100 {\nx = AddWrap(n, 5)\npanic(\"x\")\n}\nreturn x"},
}

func TestBothLevels(t *testing.T) {
	for _, c := range bothLevels {
		accepted(t, c.name, []byte("//tealgo:app\npackage p\n"+c.top+"\n//tealgo:method\nfunc Run(n uint64) uint64 {\n"+c.body+"\n}\n//tealgo:bare create NoOp\nfunc Create() {}\n//tealgo:clear\nfunc Clear() bool { return true }\n"))
	}
}

// accepted builds a source in every way.
func accepted(t *testing.T, name string, src []byte) {
	t.Helper()
	for _, version := range []int{14, 13} {
		if _, err := BuildWith("p.go", src, Options{AVM: version, Plain: true}); err != nil {
			t.Errorf("%s, AVM %d, not optimized: %v", name, version, err)
		}
		for _, how := range Lookups {
			if _, err := BuildWith("p.go", src, Options{AVM: version, Lookup: how}); err != nil {
				t.Errorf("%s, AVM %d, lookup %s: %v", name, version, how, err)
			}
		}
	}
}

// Generated programs with all kinds of values and statements. TestM1Random runs
// others on the ledger. TEALGO_PROGRAMS sets their number.
func TestGeneratedForms(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("go", "run", "../m1/random", dir, cmp.Or(os.Getenv("TEALGO_PROGRAMS"), "20"), "forms").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	if len(files) < 20 {
		t.Fatal(len(files))
	}
	for _, name := range files {
		t.Run(filepath.Base(name), func(t *testing.T) {
			t.Parallel()
			src, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			accepted(t, name, src)
		})
	}
}
