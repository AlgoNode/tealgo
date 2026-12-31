package check

import (
	"strings"
	"testing"
)

const copies = `import typing
from algopy import *
B = arc4.DynamicBytes
class S(arc4.Struct):
  n: arc4.UInt64
  b: B
@subroutine
def f(s: S) -> UInt64:
  return s.n.as_uint64()
@subroutine
def g(b: B) -> UInt64:
  return b.length
@subroutine
def two(s: S, b: B) -> UInt64:
  return s.n.as_uint64() + b.length
@subroutine
def grow(b: B) -> UInt64:
  b.append(arc4.Byte(1))
  return b.length
@subroutine
def raises(s: S) -> UInt64:
  s.b.append(arc4.Byte(1))
  return s.b.length
@subroutine
def both(s: S, b: B) -> UInt64:
  b.append(arc4.Byte(1))
  return s.b.length
class A(ARC4Contract):
  def __init__(self) -> None:
    self.m = BoxMap(UInt64, S)
    self.k = BoxMap(S, UInt64)
    self.d = Box(arc4.DynamicArray[S])
    self.b = Box(B)
  @arc4.abimethod
  def go(self, n: arc4.UInt64, b: B, s: S) -> None:
    `

// PuyaPy 5.10.1 gave these answers, but for the last list.
func TestCopies(t *testing.T) {
	for want, list := range map[string][]string{
		"": {
			"arc4.emit(S(n, b))", "arc4.emit('e', S(n, b), (n, b))", "log(S(n, b).bytes)", "x = f(S(n, b))", "x = (g(b), f(S(n, b)))",
			"x = two(S(n, b), b)", "assert S(n, b) == s", "assert S(n, b).n == n", "assert S(n, b) in self.k", "self.k[S(n, b)] = UInt64(1)",
			"self.d.value.append(S(n, b))", "x = S(n, b).bytes.length", "x = op.sha256(S(n, b).bytes)", "arc4.emit(S(n, self.b.value))",
			"itxn.Payment(receiver=Txn.sender, note=S(n, b).bytes).submit()", "x = g(S(n, b).b)", "x = S(n, b.copy())",
		},
		"needs .copy()": {
			"x = S(n, b)", "x = S(n, b).n", "x = S(n, b) == s", "x = S(n, b).bytes", "x = S(n, b) if n == 1 else s.copy()", "if S(n, b) == s:\n      pass",
			"while S(n, b) == s:\n      break", "for i in urange(S(n, b).n.as_uint64()):\n      pass", "self.m[UInt64(1)] = S(n, b)", "x = (b, n)[1]",
			"assert (x := S(n, b)) == s", "x = arc4.DynamicArray(s, S(n, b.copy()))", "x = f(s) + S(n, b).n.as_uint64()", "self.d.value[0] = S(n, b)",
			"self.d.value.append(s)",
			// Here PuyaPy asks for nothing, but Python changes b too, or uses it
			// after the change.
			"x = raises(S(n, b))", "arc4.emit('e', S(n, b), grow(b))", "x = f(S(n, b)) + f(x := S(n, b))", "x = two(S(n, self.b.value), b)", "x = both(S(n, b), b)",
		},
	} {
		for _, body := range list {
			if got := refusal(t, copies+body+"\n"); want == "" && got != "" || !strings.Contains(got, want) {
				t.Errorf("%q: %q", body, got)
			}
		}
	}
}

// What published contracts have and what looks like it.
func TestPublished(t *testing.T) {
	const head = "import typing; from algopy import *\n"
	const base = head + "class B(ARC4Contract):\n  @arc4.abimethod\n  def m(self, a: UInt64) -> UInt64:\n    return a\n  @subroutine\n  def s(self, a: UInt64) -> UInt64:\n    return a\n"
	const f = "@subroutine\ndef f(a: UInt64) -> "
	for text, want := range map[string]string{
		"class A(ARC4Contract):\n  x: UInt64\n  'text'\n  def __init__(self) -> None:\n    self.x = UInt64(1)\n  'more'\n": "",
		"class A(ARC4Contract):\n  x: UInt64\n  5\n":                                                                       "E_UNSUPPORTED: a class cannot run",
		f + "typing.Tuple[UInt64, bool]:\n  return a, True\n":                                                              "",
		f + "typing.Tuple[UInt64, bool]:\n  return a, a\n":                                                                 "E_TYPE: want a result of type",
		f + "arc4.StaticArray[arc4.Byte, typing.Literal[0]]:\n  return arc4.StaticArray[arc4.Byte, typing.Literal[0]]()\n": "",
		f + "arc4.Byte:\n  return arc4.StaticArray[arc4.Byte, typing.Literal[0]]()[0]\n":                                   "E_TYPE: the index is out of range",
		f + "UInt64:\n  [b, (c, d)] = a, (a, a)\n  return b + c + d\n":                                                     "",
		f + "UInt64:\n  [b, c] = a, a, a\n  return b\n":                                                                    "E_TYPE: ",
		f + "UInt64:\n  return a + K\nK = 1\nK = 2\n":                                                                      "",
		"K = 1\nK = 'a'\n": "E_NAME: K is already defined",
		"K = 1\n@subroutine\ndef K() -> None:\n  pass\n": "E_NAME: K is already defined",
	} {
		if got := refusal(t, head+text); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%q: %q", text, got)
		}
	}
	for text, want := range map[string]string{
		"  @arc4.abimethod\n  def m(self, a: UInt64, b: UInt64) -> UInt64: # type: ignore[override]\n    return b\n": "",
		"  @arc4.abimethod\n  def m(self) -> None: # type: ignore\n    pass\n":                                       "",
		"  @subroutine\n  def s(self) -> None: # type: ignore[misc, override] # so\n    pass\n":                      "",
		"  @arc4.abimethod\n  def m(self) -> None:\n    pass\n":                                                      "needs the parameters and the result",
		"  @arc4.abimethod\n  def m(self) -> None: # type: ignore[misc]\n    pass\n":                                 "needs the parameters and the result",
		"  # type: ignore\n  @arc4.abimethod\n  def m(self) -> None:\n    pass\n":                                    "needs the parameters and the result",
	} {
		if got := refusal(t, base+"class A(B):\n"+text); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%q: %q", text, got)
		}
	}
}
