package algopy

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/AlgoNode/tealgo/compiler"
)

func build(t *testing.T, text string, options compiler.Options) ([]Contract, string) {
	t.Helper()
	all, err := Compile("a.py", []byte(text), options)
	if err != nil {
		return nil, err.Error()
	}
	return all, ""
}

// TestExamples builds what run.sh compares on the ledger.
func TestExamples(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.py")
	if len(files) < 3 {
		t.Fatal("no examples")
	}
	for _, file := range files {
		for _, options := range []compiler.Options{{AVM: 14}, {AVM: 13}, {AVM: 14, Plain: true}} {
			options.Templates = given(t, file)
			all, err := CompileFile(file, options)
			if err != nil {
				t.Fatalf("%s %+v: %v", file, options, err)
			}
			if all[0].Files["program.bin"] != nil {
				continue
			}
			plain := all[0].Name == "Raw" || all[0].Name == "Plain"
			for _, name := range []string{"approval.bin", "clear.bin", "approval.map.json", "contract.arc56.json", "manifest.json"} {
				if len(all[0].Files[name]) == 0 && (name != "contract.arc56.json" || !plain) {
					t.Errorf("%s: no %s", file, name)
				}
			}
			if _, err := compiler.ClientSpec(all[0].Files); err != nil && !plain {
				t.Error(err)
			}
		}
	}
}

const head = "from algopy import ARC4Contract, GlobalState, String, UInt64, arc4, subroutine\nclass A(ARC4Contract):\n"

const helpers = `
@subroutine
def half(a: UInt64) -> UInt64:
    return a // 2
@subroutine
def spin(a: UInt64) -> UInt64:
    while a:
        a //= 2
    return a
`

const method = head + "  @arc4.abimethod\n  def m(self, a: UInt64) -> UInt64:\n    "

func TestRefused(t *testing.T) {
	for text, want := range map[string]string{
		method + "return UInt64(-1)":                                             "a.py:5:19: E_TYPE: -1 does not fit a UInt64",
		method + "return a + 2 ** 64":                                            "a.py:5:16: E_TYPE: 18446744073709551616 does not fit",
		method + "if a:\n      return a":                                         "a.py:4:3: E_FLOW: m can end without a result",
		method + "x = String('" + strings.Repeat("a", 4097) + "')\n    return a": "a.py:5:16: E_TYPE: the constant has more than 4096 bytes",
		"from algopy import UInt64\n":                                            "a.py:1:1: E_INPUT: the module has no contract",
		"from algopy import Nothing\n":                                           "a.py:1:20: E_UNSUPPORTED: algopy.Nothing is not supported yet",
		"class A(\n":                                                             "a.py:3:1: E_PARSE: ",
		strings.Replace(method, "A(ARC4Contract)", "A(ARC4Contract, name='../x')", 1) + "return a":                  "a.py:2:1: E_NAME: \"../x\" cannot name a directory",
		head + "  @arc4.baremethod\n  def a(self) -> None: pass\n  @arc4.baremethod\n  def b(self) -> None: pass\n": "a.py:6:3: E_ROUTE: two bare methods",
	} {
		if _, got := build(t, text+"\n", compiler.Options{}); !strings.Contains(got, want) {
			t.Errorf("%q:\ngot  %s\nwant %s", text, got, want)
		}
	}
}

const records = `from algopy import *
from typing import Literal as L
class R(Struct):
    a: UInt64
    on: Array[bool]
    n: Array[UInt64]
@subroutine
def other(x: Array[UInt64]) -> None:
    x.append(UInt64(1))
class A(ARC4Contract):
    def __init__(self) -> None:
        self.box = Box(R)
        self.state = GlobalState(R)
    @arc4.abimethod
    def m(self, a: UInt64) -> None:
        `

// TestRefusedData lists what only the lowering of stored and encoded values can
// refuse. The state takes what a box refuses.
func TestRefusedData(t *testing.T) {
	const at = "a.py:16:9: E_UNSUPPORTED: "
	for text, want := range map[string]string{
		"self.box.value.on.append(a > 1)":                           at + "an array of bool in a box cannot change its length",
		"self.box.value.on.pop()":                                   at + "an array of bool in a box cannot change its length",
		"self.box.value.on += (True, False)":                        at + "an array of bool in a box cannot change its length",
		"self.state.value.on.append(a > 1)":                         "",
		"self.box.value.on[0] = a > 1":                              "",
		"self.box.value.n.append(a)":                                "",
		"x = GlobalState(UInt64(1), key='k')\n        x.value += a": "a.py:16:13: E_UNSUPPORTED: only a member can have an initial value",
		"x = Box(UInt64)\n        x.value += a":                     "a.py:16:13: E_TYPE: a Box[UInt64] that is no member needs a key",
		"x = FixedArray[UInt64, L[2]]((a, a, a))\n        log(x)":   "a.py:16:13: E_TYPE: want 2 elements, got 3",
		"log(FixedBytes[L[2]].from_hex('aabbcc'))":                  "a.py:16:39: E_TYPE: want 2 bytes, got 3",
		"pass\n    @arc4.abimethod\n    def f(self, x: ReferenceArray[UInt64]) -> None:\n        pass":                           "a.py:18:5: E_TYPE: a method cannot take ReferenceArray",
		"pass\n    @subroutine\n    def f(self) -> FixedBytes[L[4097]]:\n        return Box(FixedBytes[L[4097]], key='k').value": "a.py:19:16: E_UNSUPPORTED: Box has 4097 bytes",
		"x = ReferenceArray[String]()":             "a.py:16:13: E_TYPE: a ReferenceArray can only hold immutable elements of a fixed size",
		"x = ReferenceArray(Array[bool]())":        "a.py:16:13: E_UNSUPPORTED: a ReferenceArray cannot take the packed values",
		"x = Box(ReferenceArray[UInt64], key='k')": "a.py:16:13: E_TYPE: an array, a Struct or the storage cannot hold ReferenceArray",
		"pass\n    @subroutine\n    def f(self, x: Array[UInt64]) -> None:\n        x.append(UInt64(1))\n        x = Array[UInt64]()\n        return": "a.py:21:9: E_UNSUPPORTED: a return is not supported in a function that changes x",
	} {
		_, got := build(t, records+text+"\n", compiler.Options{})
		if want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%q:\ngot  %s\nwant %s", text, got, want)
		}
		if strings.Contains(got, "without a result") {
			t.Errorf("%q: one mistake has two errors: %s", text, got)
		}
	}
}

// TestUnused checks that an unused result goes away even where it could fail,
// as with PuyaPy, and that nothing else does.
func TestUnused(t *testing.T) {
	count := func(body, op string) int {
		all, reason := build(t, method+body+"\n"+helpers, compiler.Options{Plain: true})
		if reason != "" {
			t.Fatalf("%q: %s", body, reason)
		}
		return strings.Count("\n"+string(all[0].Files["approval.teal"]), "\n"+op+"\n")
	}
	for body, want := range map[string]int{
		"a // 0\n    return a":                             0,
		"x = a // 7\n    x = a\n    return x":              0,
		"x = a // 7\n    y = x\n    return a":              0,
		"half(a)\n    return a":                            0,
		"spin(a)\n    return a":                            1,
		"x = a // 7\n    return x":                         1,
		"x = a\n    if a:\n      x = a // 7\n    return x": 1,
		"while a // 7:\n      a -= 1\n    return a":        1,
		"assert a // 7, 'some'\n    return a":              1,
	} {
		if got := count(body, "/"); got != want {
			t.Errorf("%q: %d divisions, want %d", body, got, want)
		}
	}
}

// TestRecursion checks that functions which call each other keep what they
// need on the stack, and that all others stay as they are.
func TestRecursion(t *testing.T) {
	const pair = head + "  @arc4.abimethod\n  def m(self, a: UInt64, b: String) -> UInt64:\n    return even(a, b) + half(a)\n" + helpers + `
@subroutine
def even(n: UInt64, text: String) -> UInt64:
    if not n:
        return n
    kept = n * 3
    return odd(n - 1, text + "x") + kept
@subroutine
def odd(n: UInt64, text: String) -> UInt64:
    return even(n // 2, text) if n else half(n)
`
	for _, options := range []compiler.Options{{}, {AVM: 13}, {Plain: true}} {
		all, reason := build(t, pair, options)
		if reason != "" {
			t.Fatal(reason)
		}
		text := string(all[0].Files["approval.teal"])
		if n := len(regexp.MustCompile(`callsub f_\.(even|odd)\nswap\nstore`).FindAllString(text, -1)); options.Plain && n != 1 {
			t.Errorf("%d variables come back from the stack, want 1:\n%s", n, text)
		}
	}
	if _, reason := build(t, method+"return self.m(a)\n", compiler.Options{}); reason != "" {
		t.Error(reason)
	}
	// A loop after the call has values in slots, which are empty at the call.
	for _, loop := range []string{"for i in urange(n):\n        r += i", "for i in urange(n):\n        r += i\n    for j in urange(r):\n        n += j", "for i, c in uenumerate(Bytes(b'ab')):\n        r += i + c.length",
		"for i in urange(n):\n        r += g(n - 1) + i"} {
		text := "from algopy import Bytes, uenumerate, urange\n" + head + "  @arc4.abimethod\n  def m(self, a: UInt64) -> UInt64:\n    return g(a)\n@subroutine\ndef g(n: UInt64) -> UInt64:\n    if n == 0:\n        return n\n    r = g(n - 1)\n    " + loop + "\n    return r + n\n"
		for _, options := range []compiler.Options{{}, {AVM: 13}, {Plain: true}} {
			if _, reason := build(t, text, options); reason != "" {
				t.Errorf("%s: %s", loop, reason)
			}
		}
	}
}

func TestSeveral(t *testing.T) {
	two := head + "  pass\nclass B(ARC4Contract, name='C'):\n  pass\n"
	all, reason := build(t, two, compiler.Options{})
	if reason != "" || len(all) != 2 || all[0].Name != "A" || all[1].Name != "C" {
		t.Error(reason, len(all))
	}
	if _, reason = build(t, strings.Replace(two, "'C'", "'A'", 1), compiler.Options{}); !strings.Contains(reason, "two programs have the name A") {
		t.Error(reason)
	}
}

// TestDocstrings reads descriptions in three styles. PuyaPy gave the same
// for these methods, and leaves out what is neither a parameter nor the result.
func TestDocstrings(t *testing.T) {
	const head = "from algopy import *\nclass A(ARC4Contract):\n    @arc4.abimethod\n    def m(self, a: UInt64, b: UInt64) -> UInt64:\n        \"\"\""
	for doc, want := range map[string]string{
		"T\n\n        :type x: int\n        :param int a: good\n        :param c: no\n        :note: hm\n        :returns UInt64: res\n        ":                                                                                                       "T|good||res",
		"T\n\n        Note:\n            Here.\n\n        Args:\n            a: good\n              one\n            c: no\n        Text\n        ":                                                                                                    "T\nNote:     Here.|good one||",
		"T\n\n        Raises:\n            X: no\n\n        Returns:\n            UInt64: res\n        ":                                                                                                                                               "T|||res",
		"T\n\n        Notes\n        -----\n        Some\n\n        text\n\n        Returns\n        -------\n        X\n            res\n":                                                                                                            "T|||res",
		"One.\n\n        Two.\n\n        Parameters\n        ----------\n        a : UInt64\n            the a\n            goes on\n        b\n            no type\n\n        Returns\n        -------\n        UInt64\n            result\n        ": "One.\nTwo.|the a goes on|no type|result",
		"One\n\n        :param a: x\n        :raises X: never\n        ":                                                                                                                                                                               "One|x||",
		"One\n\n        Title\n        -----\n        two\n        ":                                                                                                                                                                                   "One\nTitle ----- two|||",
		"One\n\n        Raises\n        ------\n        X\n        ":                                                                                                                                                                                   "One|||",
		"Parameters\n        ----------\n        a, b : UInt64\n            both":                                                                                                                                                                      "|||",
		"T\n\n        Returns:\n            typ.X: res\n        ":                                                                                                                                                                                      "T|||res",
		"T\n\n        Returns:\n            typ.X: res\n            other: more\n        ":                                                                                                                                                             "T|||res other: more",
		"T\n\n        Returns:\n            tuple[a, b]: res\n              goes on\n            x: y\n        ":                                                                                                                                       "T|||res goes on x: y",
		"T\n\n        Returns:\n            a (b): res\n            c (d): more\n        ":                                                                                                                                                             "T|||a (b): res c (d): more",
		"T\n\n        Returns:\n            the thing: res\n            next line: more\n        ":                                                                                                                                                     "T|||the thing: res next line: more",
		"T\n\n        Returns:\n            only text\n            c: more\n        ":                                                                                                                                                                  "T|||only text c: more",
		"\n        T:\n          * a,\n            b\n          * c\n        ":                                                                                                                                                                         "T:\n* a,     b   * c|||",
		"T:\n          * a,\n            b\n          * c\n        ":                                                                                                                                                                                   "T:\n* a,   b * c|||",
		"T \n        one, \n        two\n\n        three  four \n        five\n        ":                                                                                                                                                               "T\none,  two\nthree  four  five|||",
		"T\n\n        Args:\n            a: good \n              one  two \n              three\n            b: x:y z\n        ":                                                                                                                       "T|good  one  two  three|x:y z|",
		"T\n\n        Args:\n            a (UInt64): good\n            b (UInt64, optional): x. Defaults to 3.\n        ":                                                                                                                              "T|good|x. Defaults to 3.|",
		"T\n\n        Args:\n            a (tuple[x: y]): good\n            b [c]: x\n        ":                                                                                                                                                        "T|||",
		"T\n\n        Returns\n        -------\n        a : X\n            first\n        b : Y\n            second\n        ":                                                                                                                         "T|||first",
		"T\n\n        Returns\n        -------\n        X\n            first \n            and more\n\n            next\n        Y\n            second\n        ":                                                                                      "T|||first  and more  next",
		"T\n\n        :param a: x \n          y\n        :returns: r \n          s\n        :returns: t\n        ":                                                                                                                                     "T|x  y||r  s",
		"T\n\n        Returns:\n            typ.X:res\n        ":                                                                                                                                                                                       "T|||res",
		"T\n\n        Returns:\n            typ.X:\n              res\n        ":                                                                                                                                                                       "T|||res",
		"T\n\n        Returns: something here\n        ":                                                                                                                                                                                               "T\nReturns: something here|||",
		"T\n\n        Returns:\n            UInt64\n        ":                                                                                                                                                                                          "T|||UInt64",
		"T\n\n        Returns:\n            typ.X: res\n\n            next: part\n        ":                                                                                                                                                            "T|||res next: part",
		"T\n\n        Returns:\n            one two\n\n            next: part\n        ":                                                                                                                                                               "T|||one two  next: part",
		"T\n\n        Parameters\n        ----------\n        a : X \n            first \n            and more\n        b : Y, optional\n            second\n        a : Z\n            third\n        ":                                               "T|third|second|",
		"T\n\n        :param a: x\n\n          y\n\n        z\n        :param b: q\n\n        ":                                                                                                                                                        "T|x   y  z|q|",
		"T\n\n        Args:\n            a: x\n\n              y\n                z\n              w\n\n            b: q\n\n        After\n\n        Returns:\n            r\n\n        end\n        ":                                                 "T|x y   z w|q|r",
		"T\n\n        Parameters\n        ----------\n        a : X\n            first\n\n              deep\n            q\n\n        text\n\n        Returns\n        -------\n        int\n            r\n        ":                                 "T|first    deep q||r",
		"T\n        text\n        :param a: x\n        more\n        ":                                                                                                                                                                                 "T\ntext|x more||",
		"T\n        text \n        Args:\n            a: x\n            Raises:\n              b\n        ":                                                                                                                                            "T\ntext|x||",
		"T\n\n        Args:\n            a:\n                one\n                two\n            b (int): \n\n                three\n        Raises:\n            X: never\n        Returns:\n            bool: yes\n        ":                       "T|one two|three|yes",
		"T\n\n        Returns:\n            typ.X: res\n              deep\n                deeper\n              deep\n        ":                                                                                                                      "T|||res deep   deeper deep",
		"T\n\n        Returns:\n            one\n              deep\n                deeper\n        ":                                                                                                                                                 "T|||one deep   deeper",
		"T\n\n        Args:\n            a: one\n            a: two\n            b: \n              three\n        ":                                                                                                                                   "T|two|three|",
	} {
		file, err := syntax.Parse("a.py", []byte(head+doc+"\"\"\"\n        return a\n"))
		if err != nil {
			t.Fatal(err)
		}
		info, err := check.Module(file)
		if err != nil {
			if !strings.HasPrefix(err.Error(), want) {
				t.Errorf("%q:\ngot  %s\nwant %s", doc, err, want)
			}
			continue
		}
		m := info.Contracts[0].Methods[0]
		if got := strings.Join([]string{m.Desc, m.Texts["a"], m.Texts["b"], m.Returns}, "|"); got != want {
			t.Errorf("%q:\ngot  %q\nwant %q", doc, got, want)
		}
	}
}

// TestNever looks for a read that only a statement needs which never runs. It
// stays, as in PuyaPy without its optimizer, and the statement goes away.
func TestNever(t *testing.T) {
	for body, want := range map[string]int{
		"if False:\n      log(x)\n":                                        1,
		"if False and x == 1:\n      log(a)\n":                             1,
		"if True:\n      return a\n    log(x)\n":                           1,
		"while False:\n      log(x)\n":                                     1,
		"log(x if False else a)\n":                                         1,
		"if False:\n      y = x\n":                                         0,
		"y = x if False else a\n":                                          0,
		"for y in urange(a):\n      if False:\n        x = y\n    y = x\n": 1,
	} {
		text := "from algopy import *\nclass A(ARC4Contract):\n  @arc4.abimethod\n  def m(self, b: Array[UInt64], a: UInt64) -> UInt64:\n    x = b[7]\n    " + body + "    return a\n"
		for _, options := range []compiler.Options{{}, {AVM: 13}, {Plain: true}} {
			all, reason := build(t, text, options)
			if reason != "" {
				t.Errorf("%s: %s", body, reason)
				continue
			}
			teal := string(all[0].Files["approval.teal"])
			if n := strings.Count(teal, "extract_uint64"); n != want {
				t.Errorf("%s%+v: %d reads, want %d", body, options, n, want)
			}
			if n := strings.Count(teal, "\nlog\n"); !options.Plain && (n == 0 || n > 1 && !strings.HasPrefix(body, "log")) {
				t.Errorf("%s: %d logs", body, n)
			}
		}
	}
	// Another submission that never runs does not come before the read.
	for test, want := range map[string]string{"False": "", "a": "E_INNER"} {
		text := "from algopy import *\nclass A(ARC4Contract):\n  @arc4.abimethod\n  def m(self, a: UInt64) -> Bytes:\n    r = itxn.ApplicationCall(app_id=5).submit()\n    if " + test + ":\n      itxn.Payment(receiver=Txn.sender, amount=1).submit()\n    return r.logs(0)\n"
		if _, reason := build(t, text, compiler.Options{}); reason != "" && want == "" || !strings.Contains(reason, want) {
			t.Errorf("if %s: %q, want %q", test, reason, want)
		}
	}
	// A result is only missing where the end can be reached.
	if _, reason := build(t, method+"if True:\n            return a\n", compiler.Options{}); reason != "" {
		t.Error(reason)
	}
	if _, reason := build(t, method+"if a:\n            return a\n", compiler.Options{}); !strings.Contains(reason, "E_FLOW") {
		t.Error("a missing result was accepted:", reason)
	}
}
