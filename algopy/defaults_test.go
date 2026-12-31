package algopy

import (
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
)

// TestDefaultsRefused has the defaults that are not known while compiling. The
// example defaults.py has the others, and its interface is compared.
func TestDefaultsRefused(t *testing.T) {
	for value, want := range map[string]string{
		`op.btoi(b"123456789")`:                 "a.py:14:40: E_UNSUPPORTED",
		`op.exp(0, 0)`:                          "a.py:14:40: E_UNSUPPORTED",
		`op.exp(2, 64)`:                         "a.py:14:40: E_UNSUPPORTED",
		`op.shl(1, 64)`:                         "a.py:14:40: E_UNSUPPORTED",
		`op.getbyte(b"ab", 2)`:                  "a.py:14:40: E_UNSUPPORTED",
		`op.extract_uint16(b"ab", 1)`:           "a.py:14:40: E_UNSUPPORTED",
		`op.extract(b"ab", 1, 2).length`:        "a.py:14:40: E_",
		`op.btoi(op.substring(b"abc", 2, 1))`:   "a.py:14:40: E_UNSUPPORTED",
		`op.btoi(op.replace(b"abc", 2, b"xy"))`: "a.py:14:40: E_UNSUPPORTED",
		`op.getbyte(b"ab", 1)`:                  "",
		`op.btoi(op.setbyte(b"ab", 1, 65))`:     "",
		`op.exp(1, 99)`:                         "",
		`f(UInt64(4))`:                          "",
		`f(UInt64(2))`:                          "14:40: E_UNSUPPORTED: this default is not known", // fails
		`f(UInt64(3))`:                          "14:40: E_UNSUPPORTED: this default is not known", // never ends
		`f(Global.round)`:                       "14:40: E_UNSUPPORTED: this default is not known",
		`TemplateVar[UInt64]("X")`:              "14:40: E_UNSUPPORTED: this default is not known",
		`f(Bytes(b"a"))`:                        "14:42: E_TYPE: want UInt64",
		`String("a")`:                           "E_TYPE",
		`g()`:                                   "14:40: E_NAME: g is not defined",
		`UInt64(1) + 2`:                         "14:40: E_TYPE: want a member, a method or a constant of type UInt64",
		`(UInt64(1), UInt64(2))`:                "14:40: E_TYPE: want a result of type UInt64",
		`UInt64(Global.round)`:                  "14:47: E_TYPE: want int, got UInt64",
	} {
		text := `from algopy import *
@subroutine
def f(n: UInt64) -> UInt64:
    while n == 3:
        pass
    n -= 3
    if n and n != 9:
        return n + 4
    return n



class A(ARC4Contract):
    @arc4.abimethod(default_args={"x": ` + value + `})
    def m(self, x: UInt64) -> None:
        assert x
`
		if strings.HasPrefix(want, "14:") {
			want = "a.py:" + want
		}
		given := compiler.Options{}
		if strings.HasPrefix(value, "TemplateVar") {
			given.Templates = map[string]string{"X": "5"}
		}
		if _, got := build(t, text, given); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s\ngot  %s\nwant %s", value, got, want)
		}
	}
}

// TestDefaultValues has the numbers that operations must give. The comparison
// of defaults.py with PuyaPy covers more of them, but not those that PuyaPy
// refuses as defaults, such as loops and op.getbyte.
func TestDefaultValues(t *testing.T) {
	for value, want := range map[string]string{
		`op.getbyte(b"abcd", 3)`:                        "AAAAAAAAAGQ=",
		`op.btoi(op.setbyte(b"abc", 1, 65))`:            "AAAAAABhQWM=",
		`op.sqrt(17)`:                                   "AAAAAAAAAAQ=",
		`op.exp(3, 4)`:                                  "AAAAAAAAAFE=",
		`op.shl(3, 4)`:                                  "AAAAAAAAADA=",
		`op.shr(48, 3)`:                                 "AAAAAAAAAAY=",
		`op.bitlen(255)`:                                "AAAAAAAAAAg=",
		`op.setbit_uint64(8, 1, True)`:                  "AAAAAAAAAAo=",
		`op.setbit_uint64(10, 1, False)`:                "AAAAAAAAAAg=",
		`op.extract_uint16(b"abcd", 1)`:                 "AAAAAAAAYmM=",
		`op.btoi(op.substring(b"abcd", 1, 3))`:          "AAAAAAAAYmM=",
		`op.btoi(op.extract(b"abcd", 1, 3))`:            "AAAAAABiY2Q=",
		`op.btoi(op.replace(b"abcd", 1, b"zz"))`:        "AAAAAGF6emQ=",
		`op.btoi(op.setbit_bytes(b"abc", 9, False))`:    "AAAAAABhImM=",
		`op.btoi(op.setbit_bytes(b"abc", 8, True))`:     "AAAAAABh4mM=",
		`op.btoi(op.extract(op.sha3_256(b"a"), 0, 4))`:  "AAAAAIAIS/I=",
		`op.btoi(op.extract(op.keccak256(b"a"), 0, 4))`: "AAAAADrCJRY=",
		`op.btoi(op.extract(op.sha256(b"a"), 0, 4))`:    "AAAAAMqXgRI=",
		`big(BigUInt(77))`:                              "AAAAAAAAEFI=",
		`mix(Bytes(b"ab"), Bytes(b"xyz"))`:              "AAAAAAB45+c=",
		`width(Bytes(b"\x00a"), Bytes(b"\x00\x00a"))`:   "AAAAAAAAAU0=",
		`total(UInt64(4))`:                              "AAAAAAAAAAY=",
		`op.btoi(op.concat(b"a", b""))`:                 "AAAAAAAAAGE=",
	} {
		c, err := build(t, `from algopy import *
@subroutine
def total(n: UInt64) -> UInt64:
    s = UInt64(0)
    for i in urange(n):
        s += i
    return s
@subroutine
def big(n: BigUInt) -> UInt64:
    assert n > 2 and n != 5
    return op.btoi(((n * 300 + 7 - n // 3) % 1000 | BigUInt(4096)).bytes)
@subroutine
def mix(a: Bytes, b: Bytes) -> UInt64:
    return op.btoi(~a ^ b)
@subroutine
def width(a: Bytes, b: Bytes) -> UInt64:
    return (a | b).length * 100 + (a & b).length * 10 + (a ^ b).length
class A(ARC4Contract):
    @arc4.abimethod(default_args={"x": `+value+`})
    def m(self, x: UInt64) -> None:
        assert x
`, compiler.Options{})
		if err != "" {
			t.Errorf("%s: %s", value, err)
		} else if got := string(c[0].Files["contract.arc56.json"]); !strings.Contains(got, `"`+want+`"`) {
			t.Errorf("%s: no %s in\n%s", value, want, got)
		}
	}
}
