package check

import (
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

const head = "import typing; from algopy import *\n" +
	"class A(ARC4Contract):\n" +
	"  def __init__(self) -> None:\n    self.n = UInt64(1)\n    self.s = GlobalState(String)\n" +
	"  @arc4.abimethod\n  def m(self, a: UInt64, b: String) -> UInt64:\n    "

const tail = "\nclass P(typing.NamedTuple):\n  x: UInt64\n  y: String\n@subroutine\ndef free(a: UInt64) -> UInt64:\n  return a\nK = 5\n"

const stored = "import typing; from algopy import *\n" +
	"class R(Struct):\n  x: UInt64\n  y: String\n" +
	"class I(Struct, frozen=True):\n  x: UInt64\n" +
	"@subroutine\ndef change(a: Array[UInt64], b: Array[UInt64]) -> None:\n  a.append(b[0])\n  b.append(a[0])\n" +
	"class A(ARC4Contract):\n" +
	"  def __init__(self) -> None:\n    self.a = Array[UInt64]()\n    self.g = GlobalState(R)\n    self.l = LocalState(UInt64)\n    self.b = BoxMap(UInt64, R)\n    " +
	"%s\n  @arc4.abimethod\n  def m(self, a: Array[UInt64], r: R, i: UInt64) -> None:\n    "

func refusal(t *testing.T, text string) string {
	t.Helper()
	f, err := syntax.Parse("a.py", []byte(text))
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	if _, err = Module(f); err != nil {
		return err.Error()
	}
	return ""
}

func TestAccepted(t *testing.T) {
	for _, body := range []string{
		"return a + 1", "return 1 + a", "self.n += a\n    return self.n", "x = 2 < a\n    return a if x else UInt64(2 ** 63)",
		"del self.s.value\n    return self.m(a, b=b)",
		"x: UInt64\n    x = a + True\n    return x", "t = (a, (b, True))\n    (c, (d, e)) = t\n    return c if e else t[-2]",
		"for i, (x, y) in uenumerate(((a, b), (a, b))):\n      a += i + x\n    else:\n      pass\n    return a",
		"for c in reversed(b.bytes):\n      if c == b'x':\n        continue\n      break\n    return a",
		"match b:\n      case 'x' | String('y'):\n        pass\n      case _:\n        return a\n    return a",
		"x = BigUInt(a) * a + 3\n    return a if x == True or 5 < x else a", "assert a or b or 'x', 'text' + '!'\n    return a",
		"if (c := a // 2) in (a, c, UInt64(1)):\n      return c\n    return op.bitlen(a and 4) + op.bitlen(b'x')",
		"return a + ((1 if a else 2) - 1)",
		"return UInt64(1 and 2) + ('abc'[1:] == 'bc')", "p = P(x=a, y=b)\n    q = p._replace(x=a + 1)\n    return q.x + q[0] if p != q else a",
		"op.err('no')", "logged_err('e1', 'text', prefix='AER')",
	} {
		if got := refusal(t, head+body+tail); got != "" {
			t.Errorf("%q: %s", body, got)
		}
	}
}

// The body of the constructor, that of the method and the refusal.
func TestStored(t *testing.T) {
	for _, x := range [][3]string{
		{"pass", "self.g.value = r.copy()\n    self.l[0] = i\n    self.b[i] = self.g.value.copy()", ""},
		{"pass", "x = a.copy()\n    change(a, x)\n    r.y += 'x'\n    a.extend(x)", ""},
		{"pass", "f = I(i)\n    g = f\n    t = (f, g)\n    assert t[0] == g", ""},
		{"pass", "assert (a, r) == (a.copy(), r) and a[-1] == 1 and i in (i, i)", ""},
		{"pass", "a[i] = self.g.value.y", "a.py:20:12: E_TYPE: want UInt64, got String"},
		{"pass", "x = r._replace(x=i)", "E_NAME: R has no member _replace"},
		{"pass", "x = FixedBytes.from_bytes(self.g.value.y.bytes)", "a.py:20:9: E_TYPE: FixedBytes needs its size in brackets here"},
		{"pass", "x = arc4.UIntN[typing.Literal[12]](1)", "a.py:20:9: E_TYPE: algopy.arc4.UIntN cannot have this size"},
		{"pass", "x = arc4.Tuple((arc4.Bool(True), arc4.UInt8(1)))[0:1]", "a.py:20:9: E_TYPE: arc4.Tuple[arc4.Bool, arc4.UIntN[Literal[8]]] cannot be sliced"},
		{"pass", "x, y = arc4.Tuple((arc4.Bool(True), arc4.UInt8(1)))", "a.py:20:5: E_TYPE"},
		{"pass", "x = a", "a.py:20:9: E_TYPE: a value that can change needs .copy() when it is"},
		{"pass", "self.g.value = r", "a.py:20:20: E_TYPE: a value that can change needs .copy()"},
		{"pass", "x = self.b[i]", "a.py:20:9: E_TYPE: a value that can change needs .copy()"},
		{"pass", "x = (a, i)", "a.py:20:10: E_TYPE: a value that can change needs .copy() when it is put into a tuple"},
		{"pass", "change(a, a)", "a.py:20:15: E_TYPE: a value that can change cannot be passed twice"},
		{"pass", "a.copy().append(i)", "a.py:20:5: E_TYPE: this value cannot change"},
		{"pass", "a += (i,)\n    a += a", ""},
		{"pass", "I(i).x = i", "a.py:20:5: E_TYPE: the fields of I are frozen"},
		{"pass", "f = I(i)\n    f.x = i", "a.py:21:5: E_TYPE: the fields of I are frozen"},
		{"pass", "r.x = 'a'", "a.py:20:11: E_TYPE: a Python str cannot be stored"},
		{"pass", "x = Array[R]()\n    for y in x:\n      pass", "a.py:21:14: E_TYPE: a loop cannot go over elements that can change"},
		{"pass", "x = FixedArray[UInt64, typing.Literal[65536]]()", "E_UNSUPPORTED: an array of 65536 elements"},
		{"pass", "x = Array[Array[bool]]()\n    x[i] = a", "a.py:21:12: E_TYPE: a value that can change needs .copy()"},
		{"self.z = GlobalState(UInt64, key='g')", "pass", "E_SCHEMA: z has the key of g"},
		{"self.z = GlobalState(UInt64, key='" + strings.Repeat("k", 65) + "')", "pass", "E_SCHEMA: a key has at most 64 bytes"},
		{"self.l = LocalState(UInt64)", "pass", "a.py:17:5: E_UNSUPPORTED: l cannot be replaced"},
	} {
		if got := refusal(t, strings.Replace(stored, "%s", x[0], 1)+x[1]+"\n"); x[2] == "" && got != "" || !strings.Contains(got, x[2]) {
			t.Errorf("%q %q: got %s, want %s", x[0], x[1], got, x[2])
		}
	}
}

// Where PuyaPy runs the parts of a statement in another order than Python, a
// program in which one can see the order is refused.
func TestOrder(t *testing.T) {
	const orders = "import typing; from algopy import *\n" +
		"@subroutine\ndef f(a: Array[UInt64]) -> UInt64:\n  a.append(UInt64(1))\n  return a.length\n" +
		"class A(ARC4Contract):\n  def __init__(self) -> None:\n    self.n = UInt64(1)\n    self.k = UInt64(1)\n    self.g = GlobalState(Array[UInt64])\n" +
		"  @subroutine\n  def up(self) -> UInt64:\n    self.n += 1\n    return self.n\n" +
		"  @arc4.abimethod\n  def m(self, a: Array[UInt64], b: Bytes, s: String, i: UInt64, k: UInt64) -> None:\n    "
	const index, part = "an index that depends on the order of the targets", "this part of the comparison runs before the left side is complete"
	for body, want := range map[string]string{
		"a[i] = i = k":                            index,
		"i = a[i] = k":                            index,
		"a[k] = i = k":                            "",
		"a[f(a)] = i = k":                         index,
		"a[self.n] = self.n = k":                  index,
		"a[self.n] = self.k = k":                  "",
		"a[k] = a[i] = k":                         "",
		"(a[k], i) = (i, k) = (k, k)":             "i gets two values here, use two statements",
		"(a[k], a[i]) = (k, k)":                   "",
		"i = k = f(a)":                            "",
		"assert (f(a), k) == (f(a), k)":           "",
		"assert (f(a), k) == (k, i)":              "",
		"assert (f(a), k) == (a.length, i)":       "",
		"assert (k, f(a)) == (a.length, i)":       part,
		"assert (k, (i := k)) == (i, k)":          part,
		"assert (k, self.up()) == (self.n, i)":    part,
		"assert (k, i) != (f(a), f(a))":           "",
		"assert (k, (i, f(a))) != (f(a), (i, i))": part,
		"assert i in (k, (i := k))":               "i gets another value here before in has read it",
		"assert i not in ((i := k), k)":           "i gets another value here before in has read it",
		"assert i + 1 in (k, (i := k))":           "",
		"assert (i := i + 1) in (k, i)":           "",
		"assert k in (i, (i := k))":               "",
		"assert self.n in (k, self.up())":         "",
		"log(k, i, sep=b)":                        "",
		"log(k, f(a), sep=b)":                     "",
		"log(k, a[0], sep=op.itob(f(a)))":         "the separator runs before this value",
		"log(k, sep=op.itob(f(a)))":               "the separator does not run with a single value",
		"log(k, sep=b)":                           "",
		"s = s.join((s, s))":                      "",
		"s = String.from_bytes(op.itob(f(a))).join((String.from_bytes(op.itob(f(a))), s))": "the separator runs after the first text",
	} {
		if got := refusal(t, orders+body+"\n"); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%q: got %s, want %s", body, got, want)
		}
	}
}

func TestRefused(t *testing.T) {
	for body, want := range map[string]string{
		"return a + b":                                          "a.py:8:12: E_TYPE: UInt64 has no such operation with String",
		"return a + x":                                          "a.py:8:16: E_NAME: x is not defined",
		"return b":                                              "a.py:8:5: E_TYPE: want a result of type UInt64, got String",
		"return 5":                                              "a.py:8:5: E_TYPE: want a result of type UInt64, got int",
		"x = 5\n    return a":                                   "a.py:8:9: E_TYPE: a Python int cannot be stored",
		"x = (a, 5)\n    return a":                              "a.py:8:9: E_TYPE: a Python tuple[UInt64, int] cannot be stored",
		"return self.q":                                         "a.py:8:12: E_NAME: A has no member q",
		"self.n = b\n    return a":                              "a.py:8:14: E_TYPE: want UInt64, got String",
		"a = b\n    return a":                                   "a.py:8:9: E_TYPE: want UInt64, got String",
		"a.foo()\n    return a":                                 "a.py:8:5: E_UNSUPPORTED: UInt64.foo is not supported yet",
		"return self.m(a)":                                      "a.py:8:12: E_TYPE: the argument b is missing",
		"return self.m(a, b, a)":                                "a.py:8:25: E_TYPE: too many arguments",
		"return self.m(a, c=b)":                                 "a.py:8:22: E_TYPE: there is no parameter c",
		"return self.m(a, b, b=b)":                              "a.py:8:25: E_TYPE: b is given twice",
		"return self.m(*(a, b))":                                "a.py:8:19: E_TYPE: arguments cannot come from a sequence",
		"return self.m(b, b)":                                   "a.py:8:19: E_TYPE: want UInt64, got String",
		"return free(3)":                                        "a.py:8:17: E_TYPE: want UInt64, got int",
		"return UInt64(a)":                                      "a.py:8:19: E_TYPE: want int, got UInt64",
		"break":                                                 "a.py:8:5: E_FLOW: there is no loop to leave",
		"assert a, a\n    return a":                             "a.py:8:15: E_TYPE: the message must be a constant str",
		"self.s = GlobalState(String)":                          "a.py:8:5: E_UNSUPPORTED: s cannot be replaced",
		"self = self\n    return a":                             "a.py:8:12: E_TYPE: this is no value",
		"return a < b":                                          "a.py:8:12: E_TYPE: UInt64 has no such operation with String",
		"return (True & (a > 1)) + a":                           "a.py:8:13: E_TYPE: bool has no such operation with bool",
		"return a if BigUInt(1) == (a > 1) else a":              "a.py:8:17: E_TYPE: BigUInt has no such operation with bool",
		"return a / 2":                                          "a.py:8:12: E_TYPE: there is no operation /, use // for a division",
		"return a if a is a else a":                             "a.py:8:17: E_TYPE: use == or != to compare values",
		"return [a][0]":                                         "a.py:8:12: E_TYPE: lists, dictionaries and sets",
		"return a or 4":                                         "a.py:8:5: E_TYPE: want a result of type UInt64, got UInt64 | int",
		"x = a or b\n    return a":                              "a.py:8:9: E_TYPE: a value that is UInt64 | String",
		"return a if a else 4":                                  "a.py:8:12: E_TYPE: a choice between UInt64 and int",
		"return (a, b)[a]":                                      "a.py:8:19: E_TYPE: the place in a tuple must be a constant int",
		"return (a, b)[2]":                                      "a.py:8:12: E_TYPE: the index is out of range",
		"return (a, b)[2:]":                                     "a.py:8:12: E_TYPE: the slice is empty",
		"x, y = a, b, a\n    return a":                          "a.py:8:5: E_TYPE: tuple[UInt64, String, UInt64] has not 2 parts",
		"x, *y = a, b\n    return a":                            "a.py:8:8: E_TYPE: a target cannot have a star",
		"_ = a\n    return a":                                   "a.py:8:5: E_NAME: _ cannot be the name of a variable",
		"for i in b:\n      pass\n    return a":                 "a.py:8:14: E_TYPE: a loop cannot go over String",
		"for i in range(3):\n      pass\n    return a":          "a.py:8:14: E_NAME: range is not defined",
		"for self.n in (a, a):\n      pass\n    return a":       "a.py:8:9: E_TYPE: a loop can only assign to variables",
		"x = urange(3)\n    return a":                           "a.py:8:9: E_TYPE: urange can only be the source of a for loop",
		"match a:\n      case x:\n        pass\n    return a":   "a.py:9:12: E_TYPE: a case can only be a value",
		"match a:\n      case 'x':\n        pass\n    return a": "a.py:9:12: E_TYPE: want a case of type UInt64, got str",
		"match a:\n      case _:\n        pass\n      case 1:\n        pass\n    return a": "a.py:11:12: E_FLOW: an earlier case takes all values",
		"match a:\n      case 1 if a:\n        pass\n    return a":                         "a.py:9:17: E_TYPE: a case cannot have a condition",
		"def g() -> None: pass\n    return a":                                              "a.py:8:5: E_TYPE: a function cannot declare functions",
		"raise a":                                                                          "a.py:8:5: E_TYPE: a program cannot catch errors",
		"x = f'{a}'\n    return a":                                                         "a.py:8:9: E_TYPE: an f-string is only possible in a module",
		"K = 6\n    return a":                                                              "a.py:8:9: E_TYPE: a Python int cannot be stored",
		"x = lambda: a\n    return a":                                                      "a.py:8:9: E_TYPE: a program cannot hold a function",
		"p = P(a, b)\n    p.x = a\n    return a":                                           "a.py:9:5: E_TYPE: this cannot be assigned",
		"return P(a)[0]":                                                                   "a.py:8:12: E_TYPE: the argument y is missing",
		"return a if b in (a, a) else a":                                                   "a.py:8:17: E_TYPE: no part of tuple[UInt64, UInt64] can be equal to String",
	} {
		if got := refusal(t, head+body+tail); !strings.Contains(got, want) {
			t.Errorf("%q: got %s, want %s", body, got, want)
		}
	}
	for text, want := range map[string]string{
		"import os\n":                         "1:8: E_UNSUPPORTED: imports of os",
		"from algopy import Nothing\n":        "1:20: E_UNSUPPORTED: algopy.Nothing is not supported yet",
		"import algopy\nx = algopy.Nothing\n": "2:5: E_UNSUPPORTED: algopy.Nothing is not supported yet",
		"def f() -> None: pass\n":             "1:1: E_TYPE: f needs the decorator",
		"X = 1\nX = True\n":                   "2:1: E_NAME: X is already defined",
		"class A: pass\n":                     "1:1: E_UNSUPPORTED: a class can only be a Contract",
		"from algopy import ARC4Contract, arc4\nclass A(ARC4Contract):\n  @arc4.abimethod(create='x')\n  def m(self) -> None: pass\n": "3:26: E_TYPE: create is",
		"from algopy import *\n@subroutine\ndef f(a: UInt64 = UInt64(1)) -> None: pass\n":                                             "3:7: E_TYPE: parameter a cannot have a default",
		"from algopy import *\n@subroutine\ndef f(*a: UInt64) -> None: pass\n":                                                        "3:1: E_TYPE: f cannot take a variable number",
		"from algopy import *\n@subroutine\ndef f(a: UInt64 | Bytes) -> None: pass\n":                                                 "3:10: E_TYPE: a type cannot be a union",
		"from algopy import *\n@subroutine\ndef f(a: int) -> None: pass\n":                                                            "3:10: E_TYPE: a parameter cannot have the type int",
		"from algopy import *\n@subroutine(inline=3)\ndef f() -> None: pass\n":                                                        "2:13: E_TYPE: the only option is inline",
		"import typing\nfrom algopy import UInt64\nclass P(typing.NamedTuple):\n  count: UInt64\n":                                    "4:3: E_TYPE: count is a member of every such record",
		"from algopy import Struct, UInt64\nclass P(Struct):\n  copy: UInt64\n":                                                       "3:3: E_TYPE: copy is a member of every such record",
		"import typing\nclass P(typing.NamedTuple):\n  x: int = 3\n":                                                                  "3:3: E_TYPE: a record only has fields without a value",
		"X = 2\nY = 'a' + f'{X}{X + Z}'\n":                                                                                            "2:11: E_NAME: Z is not defined",
		"X = [1]\n":                                                                                                                   "1:5: E_TYPE: lists",
		"X = 7 // 0\n":                                                                                                                "1:5: E_TYPE: a division by zero",
		"X = 2 ** -1\n":                                                                                                               "1:5: E_TYPE: a power",
		"X = 'abc'[0]\n":                                                                                                              "1:5: E_TYPE: a module cannot take a part of a constant",
		"X = 1 < 2 < 3\n":                                                                                                             "1:5: E_TYPE: a module cannot chain comparisons",
		"X: str = 5\n":                                                                                                                "1:10: E_TYPE: the constant is int",
		"X = 'a'.upper()\n":                                                                                                           "1:5: E_UNSUPPORTED: this method of a constant",
		"X = 5\nX += 1\n":                                                                                                             "2:1: E_TYPE: a constant cannot change",
	} {
		if got := refusal(t, text); !strings.Contains(got, want) {
			t.Errorf("%q: got %s, want %s", text, got, want)
		}
	}
}

// TestConstants compares with what Python 3.13 prints for the same expressions.
func TestConstants(t *testing.T) {
	for expr, want := range map[string]string{
		"-7 // 2": "-4", "-7 % 3": "2", "7 // -2": "-4", "7 % -3": "-2", "-8 // 2": "-4", "~5 & 0xFF": "250", "2 ** 100 >> 98": "4", "True + True": "2",
		"1 if 0 else 'x'": "x", "0 or 'a'": "a", "'' and 5": "", "not 'a'": "False", "'b' * 3 + 'c'": "bbbc", "'x' * -1": "", "'a' < 'b'": "True", "'b' in 'abc'": "True",
		"f'{5:03}|{-5:03}|{5:>4}|{5:<4}|{5:^4}|{5:*^5}'": "005|-05|   5|5   | 5  |**5**", "f'{255:x}|{255:#X}|{5:b}|{8:#o}|{65:c}'": "", "f'{1234567:,}|{-1234567:_}|{255:_b}'": "1,234,567|-1_234_567|1111_1111",
		"f'{5:.2f}|{5:.1%}|{5:+}|{5: }|{5:-9}'": "5.00|500.0%|+5| 5|        5", "f'{\"it\\'s\"!r}|{b\"a\\n\\xff\"!r}|{\"é\"!a}|{True:>6}'": `"it's"|b'a\n\xff'|'\xe9'|     1`,
		"f'{\"abc\":.2}|{\"abc\":>5}|{\"abc\":-<5}|{True}'": "ab|  abc|abc--|True", "'%s%%' % 5": "5%", "'{}-{:>3}-{!r}'.format(1, 2, 'x')": "1-  2-'x'", "'{1}{0}{{}}'.format('a', 'b')": "ba{}", "'-'.join(['a', 'b'])": "a-b",
		"'é'.encode() == b'\\xc3\\xa9'":                                            "True",
		"f'{5:<05}|{-5:>05}|{5:^05}|{5:*<05}|{\"a\":05}|{\"a\":>05}|{\"a\":*^05}'": "50000|000-5|00500|5****|a0000|0000a|**a**", "'{:<05}'.format(5)": "50000",
		"'%%%d%%' % 5": "%5%", "'%%s%s%%s' % 'x'": "%sx%s", "'%s' % '%%'": "%%", "'%05d|' % -5": "-0005|", "'%#x' % 255": "0xff", "'%-5s|' % 'a'": "a    |", "'%.2s' % 'abc'": "ab",
	} {
		f, err := syntax.Parse("a.py", []byte("X = "+strings.ReplaceAll(expr, "\\\\", "\\")+"\n"))
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		info, err := Module(f)
		if err != nil {
			if want != "" {
				t.Errorf("%s: %v", expr, err)
			}
			continue
		}
		if got, _ := info.Consts[f.Body[0].(*parser.Assign).Value].plain(); got != want {
			t.Errorf("%s: got %s, want %s", expr, got, want)
		}
	}
}
