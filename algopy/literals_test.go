package algopy

import (
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
)

// TestCases checks the bytes of a constant of Python in a case. The kit module
// compares them on a ledger with ==, in and if, see literals_test.go there.
func TestCases(t *testing.T) {
	const head = `from typing import Literal
from algopy import *
Odd = arc4.UIntN[Literal[24]]
Wide = arc4.BigUIntN[Literal[72]]
Fixed = arc4.UFixedNxM[Literal[32], Literal[4]]
class A(ARC4Contract):
    @arc4.abimethod
    def m(self, x: `
	for _, c := range [][3]string{
		{"arc4.Byte", "5", "pushbytes 0x05"},
		{"arc4.UInt8", "255", "pushbytes 0xff"},
		{"arc4.UInt8", "256", "a.py:10:18: E_TYPE: 256 does not fit uint8"},
		{"arc4.UInt8", "-1", "a.py:10:18: E_TYPE: -1 does not fit uint8"},
		{"Odd", "5", "pushbytes 0x000005"},
		{"arc4.UInt64", "5", "pushbytes 0x0000000000000005"},
		{"arc4.UInt64", "0", "pushbytes 0x0000000000000000"},
		{"Wide", "5", "pushbytes 0x000000000000000005"},
		{"arc4.UInt64", "True", "a.py:10:18: E_TYPE: want a case of type"},
		{"arc4.UInt64", `"5"`, "a.py:10:18: E_TYPE: want a case of type"},
		{"Fixed", `"1.5"`, "pushbytes 0x00003a98"},
		{"Fixed", `"1.23456"`, `a.py:10:18: E_TYPE: "1.23456" does not fit ufixed32x4`},
		{"Fixed", "5", "a.py:10:18: E_TYPE: want a case of type"},
		{"arc4.Bool", "True", "pushbytes 0x80"},
		{"arc4.Bool", "1", "a.py:10:18: E_TYPE: want a case of type"},
		{"arc4.String", `"ab"`, "pushbytes 0x00026162"},
		{"arc4.String", "5", "a.py:10:18: E_TYPE: want a case of type"},
		{"arc4.DynamicBytes", `b"ab"`, "pushbytes 0x00026162"},
		{"FixedBytes[Literal[2]]", `b"ab"`, "pushbytes 0x6162"},
		{"FixedBytes[Literal[2]]", `b"abc"`, "a.py:10:18: E_TYPE: want 2 bytes, got 3"},
		{"arc4.DynamicArray[arc4.UInt64]", "5", "a.py:10:18: E_TYPE: want a case of type"},
	} {
		text := head + c[0] + ") -> UInt64:\n        match x:\n            case " + c[1] + ":\n                return UInt64(1)\n        return UInt64(0)\n"
		all, got := build(t, text, compiler.Options{Plain: true})
		if got == "" {
			got = strings.ReplaceAll(string(all[0].Files["approval.teal"]), "bytec_0", "")
		}
		if !strings.Contains(got, c[2]) {
			t.Errorf("case %s for %s: no %q in\n%s", c[1], c[0], c[2], got)
		}
	}
}

// TestChoices has constants that a test of the program chooses. Each of them
// must fit, also into a type wider than 64 bits.
func TestChoices(t *testing.T) {
	const zero = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAY5HFKQ"
	for text, want := range map[string]string{
		"arc4.UInt8(255 if a else 6)":                                "",
		"arc4.UInt8(256 if a else 6)":                                "a.py:5:20: E_TYPE: 256 does not fit uint8",
		"arc4.UInt256(2 ** 200 if a else 6)":                         "",
		"arc4.DynamicBytes(1, 2 if a else 3)":                        "",
		"Account('" + zero + "' if a else '" + zero + "')":           "",
		"Account('" + zero + "' if a else 'A')":                      "a.py:5:17: E_TYPE: this is no address",
		"arc4.Address('" + zero + "' if a else '" + zero[1:] + "A')": "a.py:5:22: E_TYPE: the checksum",
	} {
		source := strings.Replace(method, "import ", "import Account, log, ", 1) + "log(" + text + ")\n    return a\n"
		if _, got := build(t, source, compiler.Options{}); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s\ngot  %s\nwant %s", text, got, want)
		}
	}
}
