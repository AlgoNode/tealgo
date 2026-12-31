package algopy

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
)

// tree writes sources that belong together, "--- name" before each of them.
func tree(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	for _, part := range strings.Split(text, "--- ")[1:] {
		name, body, _ := strings.Cut(part, "\n")
		name = filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const user = "--- a.py\nfrom algopy import *\n"
const entry = "\nclass A(ARC4Contract):\n  @arc4.abimethod\n  def m(self, a: UInt64) -> UInt64:\n    return "
const one = "\n--- p/__init__.py\n--- p/one.py\nfrom algopy import *\nK = 1\n_H = 2\n@subroutine\ndef f(a: UInt64) -> UInt64:\n  return a + K\n"

// TestSources builds programs of several files, or names the refusal with the
// file that has it.
func TestSources(t *testing.T) {
	for text, want := range map[string]string{
		user + "from p.one import f" + entry + "f(a)\n" + one:                                                                                                       "",
		user + "from p import one as o, one" + entry + "o.f(a) + one.K\n" + one:                                                                                     "",
		user + "import p.one" + entry + "p.one.f(a)\n" + one:                                                                                                        "",
		user + "from p.one import *" + entry + "f(a) + K\n" + one:                                                                                                   "",
		user + "from p.one import *" + entry + "f(a) + _H\n" + one:                                                                                                  "a.py:6:19: E_NAME: _H is not defined",
		user + "from p.one import g" + entry + "a\n" + one:                                                                                                          "a.py:2:19: E_NAME: the module p.one has no name g",
		user + "import p.two" + entry + "a\n" + one:                                                                                                                 "a.py:2:8: E_UNSUPPORTED: imports of p.two need its source",
		user + "from . import p" + entry + "a\n" + one:                                                                                                              "a.py:2:1: E_NAME: there is no package for this import",
		user + "import p.one" + entry + "p.one.g(a)\n" + one:                                                                                                        "a.py:6:12: E_NAME: the module p.one has no name g",
		user + "from p.one import f\nfrom p.two import f" + entry + "f(a)\n" + one + "--- p/two.py\nfrom p.one import f\n":                                          "",
		user + "from p.one import *\nfrom p.two import *" + entry + "f(a)\n" + one + "--- p/two.py\nK = 2\n":                                                        "a.py:3:1: E_NAME: K is already defined",
		user + "from p.one import f\nf = 3" + entry + "a\n" + one:                                                                                                   "a.py:3:1: E_NAME: f is already defined",
		user + "from p.two import f" + entry + "f(a)\n" + one + "--- p/two.py\nfrom .one import f\nx: UInt64 = 5\n":                                                 "p/two.py:2:1: E_TYPE: want a constant with its type",
		user + "from p.two import g" + entry + "g(a)\n" + one + "--- p/two.py\nfrom algopy import *\n@subroutine\ndef g(a: UInt64) -> UInt64:\n  return a + b\n":    "p/two.py:4:14: E_NAME: b is not defined",
		user + "import p.two" + entry + "a\n" + one + "--- p/two.py\n\nclass (\n":                                                                                   "p/two.py:2:7: E_PARSE: ",
		user + "from p.two import B" + entry + "B\n" + one + "--- p/two.py\nfrom p.three import C\nB = C + 1\n--- p/three.py\nfrom p.two import B\nC = B + 1\n":     "p/three.py:2:5: E_NAME: B is not defined",
		user + "from p.two import B" + entry + "UInt64(B)\n" + one + "--- p/two.py\nB = 1\nfrom p.three import C\n--- p/three.py\nfrom p.two import B\nC = B + 1\n": "",
		user + entry + "f(a)\n    from p.one import f\n" + one:                                                                                                      "a.py:6:12: E_NAME: f is not defined",
	} {
		dir := tree(t, text)
		_, err := CompileFile(filepath.Join(dir, "a.py"), compiler.Options{})
		if got := reason(err); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s\ngot  %s\nwant %s", text, got, want)
		}
	}
}

// TestInside compiles files of a package, which see it with its full name.
func TestInside(t *testing.T) {
	body := entry + "f(a)\n"
	dir := tree(t, "--- p/__init__.py\n--- p/q/__init__.py\nfrom algopy import *\nfrom .low import f\n"+body+
		"--- p/q/low.py\nfrom algopy import *\n@subroutine\ndef f(a: UInt64) -> UInt64:\n  return a\n"+
		"--- p/q/a.py\nfrom algopy import *\nfrom p.q.low import f\nfrom . import low\nfrom ..q import low as other\n"+body+
		"--- p/q/b.py\nfrom algopy import *\nfrom ...q import low\n"+body)
	for name, want := range map[string]string{
		"p/q/a.py":        "",
		"p/q/__init__.py": "",
		"p/q/b.py":        "b.py:2:1: E_NAME: there is no package for this import",
		"p/q/none.py":     "none.py:1:1: E_INPUT: ",
	} {
		if _, err := CompileFile(filepath.Join(dir, name), compiler.Options{}); want == "" && err != nil || !strings.Contains(reason(err), want) {
			t.Errorf("%s: got %v, want %s", name, err, want)
		}
	}
	t.Chdir(filepath.Join(dir, "p", "q"))
	if _, err := CompileFile("a.py", compiler.Options{}); err != nil {
		t.Error("from its own directory:", err)
	}
}

// TestCircle compiles each file of a package whose __init__.py names them all,
// so that it needs a file that is not read yet.
func TestCircle(t *testing.T) {
	const m = "  @arc4.abimethod\n  def m%s(self) -> UInt64:\n    return UInt64(%s)\n"
	dir := tree(t, "--- p/__init__.py\nfrom .last import Last\nfrom .first import First\n"+
		"--- p/first.py\nfrom algopy import *\nfrom p.numbers import ONE\nclass First(ARC4Contract):\n"+fmt.Sprintf(m, "1", "ONE")+
		"--- p/last.py\nfrom algopy import *\nfrom p import first\nclass Last(first.First):\n"+fmt.Sprintf(m, "2", "2")+
		"--- p/numbers.py\nONE = 1\n")
	for name, methods := range map[string]int{"first": 1, "last": 2} {
		all, err := CompileFile(filepath.Join(dir, "p", name+".py"), compiler.Options{})
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if got := strings.Count(string(all[0].Files["contract.arc56.json"]), `"returns"`); len(all) != 1 || got != methods {
			t.Errorf("%s: %d contracts, %d methods", name, len(all), got)
		}
	}
}

// TestOtherParameters calls a method that a derived class gives other ones.
func TestOtherParameters(t *testing.T) {
	const start = "from algopy import *\nclass B(ARC4Contract):\n  @subroutine\n  def f(self, a: UInt64) -> UInt64:\n    return a\n  @arc4.abimethod\n  def m(self, a: UInt64) -> UInt64:\n    return "
	const end = "\nclass A(B):\n  @subroutine\n  def f(self, a: UInt64, b: UInt64) -> UInt64: # type: ignore[override]\n    return a + b + B.f(self, a) + super().f(b)\n  @arc4.abimethod\n  def n(self) -> UInt64:\n    return self.f(UInt64(1), UInt64(2))\n"
	for call, want := range map[string]string{
		"B.f(self, a)": "",
		"self.f(a)":    "a.py:8:12: E_TYPE: f has other parameters in A, which this call would run",
	} {
		if _, got := build(t, start+call+end, compiler.Options{}); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s: got %s, want %s", call, got, want)
		}
	}
}

// TestHighest looks for the first package: the highest directory with an
// __init__.py. The ones below it need none, but then an import has to be able to
// name them. PuyaPy 5.10.1 answers the same for each.
func TestHighest(t *testing.T) {
	const file = "from algopy import *\nfrom .x import K" + entry + "a + K\n"
	none := "c.py:2:1: E_NAME: there is no package for this import"
	for text, want := range map[string]string{
		"p/q/ p/":         "",
		"p/q/r/ p/":       "",
		"p-q/r/ p-q/":     "",
		"p/q-r/ p/ p/q-r": "",
		"p/q/":            none,
		"p/q-r/s/ p/":     none,
	} {
		at, packs, _ := strings.Cut(text, " ")
		all := "--- " + at + "c.py\n" + file + "--- " + at + "x.py\nK = 1\n"
		for _, p := range strings.Fields(packs) {
			all += "--- " + strings.TrimSuffix(p, "/") + "/__init__.py\n"
		}
		dir := tree(t, all)
		if _, err := CompileFile(filepath.Join(dir, at, "c.py"), compiler.Options{}); want == "" && err != nil || !strings.Contains(reason(err), want) {
			t.Errorf("%s: got %v, want %s", text, err, want)
		}
	}
}

// TestReaders compiles what a contract can say to its readers: a text between
// the statements of a module, and the types of its members in the class.
func TestReaders(t *testing.T) {
	const start = "from algopy import *\n\"\"\"a text\"\"\"\n\"\"\"and another\"\"\"\nclass A(ARC4Contract):\n  x: GlobalState[UInt64]\n  y: Box[UInt64]\n  z: LocalState[UInt64]\n  def __init__(self) -> None:\n"
	for body, want := range map[string]string{
		"    self.x = GlobalState(UInt64)\n    self.y = Box(UInt64)\n    self.z = LocalState(UInt64)\n": "",
		"    self.x = GlobalState(UInt64)\n    self.w = GlobalState(UInt64, key='x')\n":                 "a.py:10:5: E_SCHEMA: w has the key of x",
		"    self.w = GlobalState(UInt64, key='x')\n    self.x = GlobalState(UInt64)\n":                 "a.py:10:5: E_SCHEMA: x has the key of w",
	} {
		_, err := Compile("a.py", []byte(start+body), compiler.Options{})
		if want == "" && err != nil || !strings.Contains(reason(err), want) {
			t.Errorf("%s: got %v, want %s", body, err, want)
		}
	}
	for _, line := range []string{"...", "5", "assert True"} { // refused by both
		if _, err := Compile("a.py", []byte("from algopy import *\n"+line+"\nclass A(ARC4Contract):\n  pass\n"), compiler.Options{}); !strings.Contains(reason(err), "a.py:2:1: E_TYPE: a module cannot have this statement") {
			t.Errorf("%s: got %v", line, err)
		}
	}
}

func reason(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

const base = `from algopy import *
import abc
import typing
class B(ARC4Contract):
    def __init__(self) -> None:
        self.x = UInt64(1)
    @subroutine
    def f(self, a: UInt64) -> UInt64:
        return a
    @arc4.abimethod
    def m(self, a: UInt64) -> UInt64:
        return self.f(a=a)
    @abc.abstractmethod
    def g(self) -> UInt64: ...
`

func TestInheritanceRefused(t *testing.T) {
	for text, want := range map[string]string{
		"class A(B): pass": "E_INPUT: the module has no contract",
		"class A(B):\n    def g(self) -> UInt64: return self.x":                                                                        "",
		"class A(B):\n    def g(self) -> UInt64: return super().g()":                                                                   "a.py:16:35: E_TYPE: g has no body in B",
		"class A(B):\n    def g(self) -> UInt64: return super().h()":                                                                   "a.py:16:35: E_NAME: no base class has the method h",
		"class A(B):\n    def g(self) -> UInt64: return super(A, self).f(self.x)":                                                      "a.py:16:35: E_TYPE: super takes no arguments here",
		"class A(B):\n    def g(self) -> UInt64: return B.f(self.x)":                                                                   "a.py:16:35: E_TYPE: the first argument has to be self",
		"class A(B):\n    def g(self) -> UInt64: return C.f(self, self.x)\nclass C(B): pass":                                           "a.py:16:35: E_TYPE: C is no base class of A",
		"class A(B):\n    def g(self) -> Bytes: return Bytes()":                                                                        "a.py:16:5: E_TYPE: g needs the parameters and the result that it has in B",
		"class A(B):\n    def g(self) -> UInt64: return self.x\n    @subroutine\n    def f(self, b: UInt64) -> UInt64: return b":       "a.py:12:23: E_TYPE: f has no parameter a in A",
		"class A(B):\n    def g(self) -> UInt64: return self.x\n    @subroutine\n    def f(self, a: Bytes) -> UInt64: return a.length": "a.py:18:5: E_TYPE: f needs the parameters",
		"class A(B):\n    def __init__(self) -> None: self.x = Bytes()\n    def g(self) -> UInt64: return self.x":                      "a.py:16:42: E_TYPE: want UInt64, got Bytes",
		"class A(B):\n    def __init__(self) -> None: self.f = Bytes()\n    def g(self) -> UInt64: return self.x":                      "a.py:16:33: E_NAME: f is already defined",
		"class A(B):\n    x: Bytes\n    def g(self) -> UInt64: return self.x":                                                          "E_NAME: x is declared twice",
		"class C(B): pass\nclass A(B, C): pass":                                                                                        "a.py:16:1: E_TYPE: the base classes have no order",
		"class A(B):\n    y = 5":                                                                                                       "a.py:16:5: E_UNSUPPORTED: this statement is not supported in a class yet",
		"class A(B):\n    @property\n    def g(self) -> UInt64: return self.x":                                                         "a.py:16:6: E_UNSUPPORTED: this decorator is not supported yet",
		"class A(B):\n    log(1)":                   "a.py:16:5: E_UNSUPPORTED: a class cannot run statements so far",
		"class A(B):\n    z: UInt64 = UInt64(1)":    "a.py:16:5: E_TYPE: a class cannot give its members values",
		"class A(B):\n    z: UInt64\n    z: UInt64": "a.py:17:5: E_UNSUPPORTED: a second declaration of z is not supported",
		"class A[T](B): pass":                       "a.py:15:1: E_UNSUPPORTED: decorators and type parameters of a class",
		"class A(B, none=1): pass":                  "a.py:15:12: E_UNSUPPORTED: the option none of a contract",
		"class A(f()): pass":                        "a.py:15:9: E_UNSUPPORTED: this base class is not supported yet",
		"class A(B):\n    @subroutine\n    def h(self) -> None: super().__init__()\n    def g(self) -> UInt64: return self.x":                    "",
		"class A(B):\n    def g(self) -> UInt64:\n        self.x: Bytes\n        return self.x":                                                  "a.py:17:9: E_TYPE: x already has the type UInt64",
		"class A(B):\n    def g(self) -> UInt64:\n        self.f: UInt64\n        return self.x":                                                 "a.py:17:9: E_NAME: f is already defined",
		"class A(B):\n    def g(self) -> UInt64:\n        self.x.y: UInt64\n        return self.x":                                               "a.py:17:9: E_TYPE: only variables and members of self",
		"class A(B):\n    def g(self) -> UInt64:\n        self.z: UInt64\n        self.x: UInt64\n        reveal_type(1)\n        return self.x": "a.py:19:9: E_NAME",
		"class A(B):\n    def g(self) -> UInt64:\n        from algopy import *":                                                                  "a.py:17:9: E_TYPE: a function cannot import with a star",
		"class A(B, typing.Protocol): pass": "E_UNSUPPORTED",
		"class A(B):\n    p: GlobalState[UInt64]\n    def g(self) -> UInt64: return self.p.value":                                                        "a.py:17:35: E_NAME: A has no value for self.p",
		"class C(ARC4Contract):\n    def __init__(self) -> None: self.f = UInt64(1)\nclass A(B, C):\n    def g(self) -> UInt64: return self.f(self.x)":   "E_NAME: f is a method and a value",
		"class C(ARC4Contract):\n    def __init__(self) -> None: self.x = GlobalState(UInt64)\nclass A(B, C):\n    def g(self) -> UInt64: return self.x": "E_NAME: x is declared twice",
	} {
		if _, got := build(t, base+text+"\n", compiler.Options{}); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s\ngot  %s\nwant %s", text, got, want)
		}
	}
}
