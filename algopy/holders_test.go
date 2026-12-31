package algopy

import (
	"bytes"
	"crypto/sha512"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
)

const holds = `from algopy import *
@logicsig
def sig() -> bool:
    return Txn.fee < TemplateVar[UInt64]("X") and TemplateVar[Bytes]("T", prefix="P_").length < 9
@logicsig
def free() -> UInt64:
    return Txn.fee
@subroutine
def text(b: Bytes) -> CompiledContract:
    return compile_contract(C, template_vars={"N": b})
class C(ARC4Contract, avm_version=13):
    @arc4.abimethod
    def name(self) -> String:
        return TemplateVar[String]("N")
class A(ARC4Contract):
    @arc4.abimethod
    def m(self, a: UInt64, b: Bytes) -> None:
        `

func TestHoldersRefused(t *testing.T) {
	given := compiler.Options{Templates: map[string]string{"X": "5", "P_T": `"x"`, "N": `"n"`}}
	plain := strings.Replace(holds, "    return compile_contract(C, template_vars={\"N\": b})", "    return compile_contract(C)", 1)
	for line, want := range map[string]string{
		`compile_logicsig(sig).account`:         "",
		`compile_logicsig(logicsig=sig)`:        "18:9: E_TYPE: want a function with the decorator algopy.logicsig",
		`compile_logicsig(text)`:                "18:9: E_TYPE: want a function with the decorator algopy.logicsig",
		`compile_logicsig(C)`:                   "18:9: E_TYPE: want a function with the decorator algopy.logicsig",
		`compile_contract(sig)`:                 "18:9: E_TYPE: want the class of a contract",
		`compile_logicsig(sig, global_uints=1)`: "18:31: E_TYPE: there is no parameter global_uints",
		`compile_logicsig(sig, template_vars={"X": UInt64(5), "Y": UInt64(5)})`:                                              `18:67: E_NAME: no template is named "TMPL_Y"`,
		`compile_logicsig(sig, template_vars={"T": b"x"})`:                                                                   "18:51: E_TYPE: a template cannot have a value of type bytes",
		`compile_logicsig(sig, template_vars={"T": Bytes(b"x")})`:                                                            `18:51: E_NAME: no template is named "TMPL_T"`,
		`compile_logicsig(sig, template_vars={"T": Bytes(b"x")}, template_vars_prefix="P_")`:                                 "",
		`compile_logicsig(sig, template_vars={"X": 5})`:                                                                      "18:51: E_TYPE: a template cannot have a value of type int",
		`compile_logicsig(sig, template_vars={"X": a})`:                                                                      "18:51: E_UNSUPPORTED: the value of a template must be a constant",
		`compile_logicsig(sig, template_vars={"X": TemplateVar[UInt64]("X")})`:                                               "18:51: E_UNSUPPORTED: the value of a template must be a constant",
		`compile_logicsig(sig, template_vars={"X": UInt64(5) + 1})`:                                                          "18:51: E_UNSUPPORTED: the value of a template must be a constant",
		`compile_logicsig(sig, template_vars={"X": Bytes(b"x")})`:                                                            "4:22: E_TYPE: the value of the template X is no UInt64",
		`compile_logicsig(sig, template_vars={"X": UInt64(5), "X": UInt64(5)})`:                                              "18:62: E_NAME: the template has a value already",
		`compile_logicsig(sig, template_vars={**{"X": UInt64(5)}})`:                                                          "18:45: E_UNSUPPORTED: a dict inside",
		`compile_logicsig(sig, template_vars=a)`:                                                                             "18:45: E_TYPE: want a dict",
		`compile_logicsig(sig, template_vars={b: a})`:                                                                        "18:46: E_TYPE: the name of a template is a constant str",
		"x = UInt64(1)\n        compile_logicsig(sig, template_vars={'X': x})":                                               "",
		"x = UInt64(1)\n        x += 1\n        compile_logicsig(sig, template_vars={'X': x})":                               "20:51: E_UNSUPPORTED: the value of a template must be a constant",
		"x = UInt64(1)\n        if a > 1:\n            x = UInt64(2)\n        compile_logicsig(sig, template_vars={'X': x})": "21:51: E_UNSUPPORTED: the value of a template must be a constant",
	} {
		_, got := build(t, plain+line+"\n", given)
		if want != "" {
			want = "a.py:" + want
		}
		if want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s\ngot  %s\nwant %s", line, got, want)
		}
	}
	if _, got := build(t, holds+"text(b)\n", given); !strings.Contains(got, "a.py:10:52: E_UNSUPPORTED: the value of a template must be a constant") {
		t.Error(got)
	}
	if _, got := build(t, plain+"compile_contract(C)\n", compiler.Options{Templates: map[string]string{"X": "5", "N": `"n"`}}); !strings.Contains(got, "a.py:4:51: E_NAME: the template P_T needs a value") {
		t.Error(got)
	}
	cycle := "from algopy import *\n@logicsig\ndef sig() -> bool:\n    return compile_logicsig(sig).account == Txn.sender\n"
	if _, got := build(t, cycle, compiler.Options{}); !strings.Contains(got, "a.py:4:12: E_CYCLE: the programs of sig would contain themselves") {
		t.Error(got)
	}
}

// TestHeldAccount compares the account in a contract with that of the same
// signature program from the command line.
func TestHeldAccount(t *testing.T) {
	account := func(x string) []byte {
		all, got := build(t, strings.Replace(holds, "{\"N\": b}", "{\"N\": Bytes(b\"held\")}", 1)+"log(compile_logicsig(sig, template_vars={'X': UInt64(7)}).account)\n        log(text(b).approval_program[0])\n",
			compiler.Options{Templates: map[string]string{"X": x, "P_T": `"x"`, "N": `"n"`}})
		if got != "" {
			t.Fatal(got)
		}
		for _, c := range all {
			if c.Name == "A" {
				a := account7(t, all)
				if x == "7" != bytes.Contains(c.Files["approval.bin"], a[:]) {
					t.Errorf("X=%s: the account of the program is in the contract: %t", x, x != "7")
				}
				if !bytes.Contains(c.Files["approval.bin"], []byte("held")) || c.Files["approval.bin"][0] != 14 {
					t.Error("the contract does not hold the other one with its value")
				}
				if at := bytes.Index(c.Files["approval.bin"], []byte("held")); !bytes.Contains(c.Files["approval.bin"][1:at], []byte{13}) {
					t.Error("the other one is not for its own version")
				}
				return c.Files["approval.bin"]
			}
		}
		t.Fatal("no contract")
		return nil
	}
	if !bytes.Equal(account("7"), account("8")) {
		t.Error("the value of the command line counts although the source gives one")
	}
}

func account7(t *testing.T, all []Contract) [32]byte {
	for _, c := range all {
		if c.Name == "sig" {
			return sha512.Sum512_256(append([]byte("Program"), c.Files["program.bin"]...))
		}
	}
	t.Fatal("no signature program")
	return [32]byte{}
}
