package algopy

import (
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	_ "github.com/AlgoNode/tealgo/internal/nofallback"
)

const views = `from algopy import *
class S(arc4.Struct):
    a: arc4.UInt64
class T(arc4.Struct):
    s: S
@subroutine
def echo(s: S) -> S:
    return s
@subroutine
def edit(s: S) -> UInt64:
    s.a = arc4.UInt64(7)
    return UInt64(1)
@subroutine
def two(t: T, s: S) -> bool:
    return t.s == s
class C(ARC4Contract):
    @arc4.abimethod
    def m(self, t: T, l: arc4.DynamicArray[S], n: arc4.Tuple[arc4.UInt64, arc4.DynamicBytes]) -> None:
        self.g = GlobalState(S)
        `

// TestParts checks where a part of a value can be an argument without a copy,
// and what the native value of an arc4.Tuple is.
func TestParts(t *testing.T) {
	text := strings.Replace(views, "        self.g = GlobalState(S)\n", "", 1)
	for line, want := range map[string]string{
		"assert t.s == echo(t.s)":                         "",
		"assert l[0].a == echo(l[1]).a":                   "",
		"assert two(t, t.s.copy())":                       "",
		"assert two(t, t.s)":                              "23: E_TYPE: a value that can change needs .copy() when it is passed to a function",
		"assert 1 == edit(t.s)":                           "26: E_TYPE: a value that can change needs .copy() when it is passed to a function that changes it",
		"x = echo(t.s)":                                   "18: E_TYPE: a value that can change needs .copy()",
		"assert (x := echo(t.s)).a == 1":                  "27: E_TYPE: a value that can change needs .copy()",
		"log(echo(t.s).a.as_uint64())":                    "18: E_TYPE: a value that can change needs .copy()",
		"a, b = n.native\n        b.append(arc4.Byte(1))": "",
		"b = n.native[1]\n        b.append(arc4.Byte(1))": "",
		"n.native[1].append(arc4.Byte(1))":                "9: E_TYPE: this value cannot change",
	} {
		if want != "" {
			want = "a.py:19:" + want
		}
		if _, got := build(t, text+line+"\n", compiler.Options{}); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s\ngot  %s\nwant %s", line, got, want)
		}
	}
}

// TestLater checks members whose first value stands behind their use.
func TestLater(t *testing.T) {
	const head = `from algopy import *
class C(ARC4Contract):
    @arc4.abimethod
    def m(self) -> UInt64:
        return self.x
    @arc4.abimethod
    def n(self, a: UInt64, b: tuple[UInt64, UInt64]) -> None:
        `
	for body, want := range map[string]string{
		"self.x = a": "",
		"for i in urange(3):\n            if i == a:\n                self.x = i":                             "",
		"while a > 3:\n            match a:\n                case UInt64(7):\n                    self.x = a": "",
		"self.x: UInt64 = a":  "",
		"self.y, self.x = b":  "",
		"self.x += a":         "a.py:5:16: E_NAME: C has no member x",
		"self.x = self.x":     "a.py:8:18: E_NAME: C has no member x",
		"self.x = Txn.sender": "a.py:5:9: E_TYPE: want a result of type UInt64, got Account",
		"other = a":           "a.py:5:16: E_NAME: C has no member x",
	} {
		if _, got := build(t, head+body+"\n", compiler.Options{}); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s\ngot  %s\nwant %s", body, got, want)
		}
	}
}
