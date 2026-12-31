package algopy

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
)

// given reads the values of the templates of an example.
func given(t *testing.T, file string) map[string]string {
	text, err := os.ReadFile(strings.TrimSuffix(file, ".py") + ".values")
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for line := range strings.Lines(string(text)) {
		name, value, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		values[name] = value
	}
	return values
}

const all = "from algopy import *\n"

func contract(options string) string {
	return all + "class A(ARC4Contract" + options + "):\n    @arc4.abimethod\n    def m(self, a: UInt64) -> UInt64:\n        return a\n"
}

// TestVersion covers what avm_version means together with the options.
func TestVersion(t *testing.T) {
	const wants = "a.py:2:23: E_TARGET: "
	for _, c := range []struct {
		option string
		asked  int
		want   any
	}{
		{"", 0, 14}, {"", 13, 13}, {"", 14, 14},
		{", avm_version=13", 0, 13}, {", avm_version=14", 0, 14},
		{", avm_version=13", 14, 14}, {", avm_version=11", 13, 13}, {", avm_version=10", 14, 14},
		{", avm_version=14", 13, wants + "the source wants AVM 14, this build is for AVM 13"},
		{", avm_version=11", 0, wants + "there are only builds for AVM 13 and 14. Ask for one with -avm"},
		{", avm_version=9", 14, wants + "avm_version is a number from 10 to 14"},
		{", avm_version=15", 14, wants + "avm_version is a number from 10 to 14"},
	} {
		built, reason := build(t, contract(c.option), compiler.Options{AVM: c.asked})
		if want, ok := c.want.(string); ok {
			if !strings.Contains(reason, want) {
				t.Errorf("%+v: got %s", c, reason)
			}
			continue
		}
		if reason != "" {
			t.Fatal(reason)
		}
		if got := int(built[0].Files["approval.bin"][0]); got != c.want {
			t.Errorf("%+v: got version %d", c, got)
		}
	}
	if _, err := Compile("a.py", []byte(contract("")), compiler.Options{AVM: 12}); err == nil {
		t.Error("a build for AVM 12")
	}
}

func manifest(t *testing.T, c Contract) (m struct {
	Kind, Language string
	AVM            int
	Arguments      []struct{ Name, Type, Encoding string }
	Templates      []struct{ Name, Type, Value string }
	Scratch        []int `json:"exportedScratch"`
}) {
	if err := json.Unmarshal(c.Files["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSlots(t *testing.T) {
	for option, want := range map[string][]int{
		"(1, urange(3), [7, 7][0])": nil,
		"(9, 1, urange(3), 9)":      {0, 1, 2, 9},
		"[urange(250, 256, 2)]":     {250, 252, 254},
		"urange(5, 0, -2)":          {1, 3, 5},
		"urange(0, -1, -1)":         {0},
		"urange(0, -2, -1)":         nil,
		"urange(2, 4)":              {2, 3},
		"()":                        {},
		"(1, 256)":                  nil,
		"(1, -1)":                   nil,
		"urange(3, 3)":              nil,
		"7":                         nil,
		"{1, 2}":                    nil,
		"urange(1, 10, 0)":          nil,
		"(urange(stop=4),)":         nil,
	} {
		built, reason := build(t, contract(", scratch_slots="+option), compiler.Options{})
		if (reason == "") != (want != nil) || reason != "" && !strings.HasPrefix(reason, "a.py:2:") {
			t.Errorf("%s: %s", option, reason)
			continue
		}
		if want != nil && !slices.Equal(manifest(t, built[0]).Scratch, want) {
			t.Errorf("%s: got %v", option, manifest(t, built[0]).Scratch)
		}
	}
}

// TestSlotsApart requires that no variable takes a slot of the source.
func TestSlotsApart(t *testing.T) {
	text, err := os.ReadFile("testdata/scratch.py")
	if err != nil {
		t.Fatal(err)
	}
	for _, options := range []compiler.Options{{}, {Plain: true}, {AVM: 13}} {
		built, reason := build(t, string(text), options)
		if reason != "" {
			t.Fatal(reason)
		}
		free := 0
		// The source names these with constants, the others only in dynamic ones.
		named := []string{"0", "1", "2", "3", "4", "5", "10", "15", "20", "25", "255"}
		for line := range strings.Lines(string(built[0].Files["approval.teal"])) {
			f := strings.Fields(line)
			if len(f) != 2 || f[0] != "load" && f[0] != "store" {
				continue
			}
			if !slices.Contains(named, f[1]) {
				free++
			} else if f[1] == "15" || f[1] == "10" || f[1] == "25" {
				t.Errorf("a variable is in slot %s", f[1])
			}
		}
		// A slot that is only known at run time is looked up in a table with one
		// bit for each slot. PuyaPy has no such check, so no comparison finds it.
		table := make([]byte, 32)
		for _, slot := range manifest(t, built[0]).Scratch {
			table[slot/8] |= 0x80 >> (slot % 8)
		}
		if !strings.Contains(string(built[0].Files["approval.teal"]), "0x"+hex.EncodeToString(table)) {
			t.Error("the program has no table of the slots")
		}
		if text := string(built[0].Files["approval.teal"]); strings.Count(text, "\ngetbit\nassert\n") != strings.Count(text, "\ngetbit\n") {
			t.Error("the program does not check the slot")
		}
		if options.Plain && free == 0 {
			t.Error("no variable is in a slot, so this tests nothing")
		}
	}
}

func TestSignature(t *testing.T) {
	built, reason := build(t, all+"@logicsig(name='Other', avm_version=13)\ndef f(a: UInt64, b: arc4.DynamicBytes, c: tuple[bool, Account]) -> bool:\n    return a == 5\n", compiler.Options{})
	if reason != "" {
		t.Fatal(reason)
	}
	m := manifest(t, built[0])
	if built[0].Name != "Other" || m.Kind != "signature" || m.Language != "Algorand Python" || m.AVM != 13 || len(m.Arguments) != 3 ||
		m.Arguments[0].Encoding != "uint64" || m.Arguments[1].Encoding != "byte[]" || m.Arguments[2].Encoding != "(bool,address)" || m.Arguments[1].Name != "b" {
		t.Fatalf("%s %+v", built[0].Name, m)
	}
	for _, name := range []string{"approval.bin", "clear.bin", "contract.arc56.json"} {
		if built[0].Files[name] != nil {
			t.Errorf("a signature program has %s", name)
		}
	}
	for _, op := range []string{"arg_0", "arg_1", "arg_2"} { // the node wants all of them read
		if !strings.Contains(string(built[0].Files["program.teal"]), op+"\n") {
			t.Errorf("no %s", op)
		}
	}
}

func TestRefusedOptions(t *testing.T) {
	sig := func(options, params, body string) string {
		return all + "@logicsig" + options + "\ndef f(" + params + ") -> bool:\n    " + body + "\n"
	}
	in := func(body string) string {
		return strings.Replace(contract(""), "return a", body, 1)
	}
	for text, want := range map[string]string{
		sig("(name='../x')", "", "return True"):                                                        "a.py:3:1: E_NAME: \"../x\" cannot name a directory",
		sig("(name=5)", "", "return True"):                                                             "a.py:2:11: E_UNSUPPORTED: the option name",
		sig("(validate_encoding='maybe')", "", "return True"):                                          "a.py:2:11: E_UNSUPPORTED: the option validate_encoding",
		sig("(inline=True)", "", "return True"):                                                        "a.py:2:11: E_",
		sig("", "a: Box[UInt64]", "return True"):                                                       "a.py:3:",
		sig("", "a: ReferenceArray[UInt64]", "return True"):                                            "a.py:3:1: E_TYPE: a signature program cannot take ReferenceArray",
		sig("", "", "return op.balance(0) == 1"):                                                       "a.py:4:12: E_TARGET: balance",
		sig("", "", "return Txn.sender.balance == 1"):                                                  "a.py:4:12: E_TARGET: acct_params_get",
		sig("", "", "return True") + "@subroutine\ndef g() -> bool:\n    return f()\n":                 "a.py:7:12: E_",
		strings.Replace(sig("", "", "return True"), "-> bool", "-> Bytes", 1):                          "a.py:3:12: E_TYPE: want bool or UInt64, got Bytes",
		sig("", "", "return True") + sig("(name='f')", "", "return True")[len(all):]:                   "E_NAME",
		contract("") + "@logicsig\ndef A() -> bool:\n    return True\n":                                "a.py:7:1: E_NAME: A is already defined",
		in("return op.arg(0).length"):                                                                  "a.py:5:16: E_TARGET: args can only run in a signature program",
		in("op.Scratch.store(a, a)\n        return a"):                                                 "a.py:5:26: E_TYPE: a slot that is no constant needs scratch_slots",
		in("return TemplateVar[UInt64]('X')"):                                                          "a.py:5:16: E_NAME: the template X needs a value, as in -T X=...",
		in("return TemplateVar('X')"):                                                                  "a.py:5:16: E_",
		in("return TemplateVar[UInt64](String('X'))"):                                                  "a.py:5:36: E_TYPE: want str",
		in("log(TemplateVar[Bytes]('X'))\n        return TemplateVar[UInt64]('X')"):                    "a.py:6:16: E_TYPE: the template X is Bytes in another place",
		in("log(TemplateVar[ReferenceArray[UInt64]]('X').length)\n        return a"):                   "a.py:5:13: E_",
		in("ensure_budget(a, 7)\n        return a"):                                                    "a.py:5:26: E_TYPE",
		all + "class A(ARC4Contract):\n    @arc4.baremethod\n    def f(self) -> None:\n        pass\n": "a.py:2:1: E_ROUTE: no method creates the application",
		all: "a.py:1:1: E_INPUT: the module has no contract and no signature program",
	} {
		if _, got := build(t, text, compiler.Options{}); !strings.Contains(got, want) {
			t.Errorf("%s\ngot  %s\nwant %s", text, got, want)
		}
	}
	if _, got := build(t, all+"class A(ARC4Contract):\n    @arc4.abimethod\n    def m(self) -> None:\n        log(op.sumhash512(b''))\n", compiler.Options{AVM: 13}); !strings.HasPrefix(got, "a.py:5:13: E_TARGET: sumhash512") {
		t.Error(got)
	}
}

// TestTemplates covers the forms of the values.
func TestTemplates(t *testing.T) {
	for _, c := range []struct{ kind, value, want string }{
		{"UInt64", "18446744073709551615", "18446744073709551615"}, {"UInt64", "18446744073709551616", ""}, {"UInt64", "-1", ""}, {"UInt64", "0x10", ""}, {"UInt64", "007", ""}, {"UInt64", "True", ""},
		{"bool", "True", "true"}, {"bool", "0", "false"}, {"bool", "2", ""}, {"bool", "true", ""},
		{"Bytes", `"é\x00"`, "0xc3a900"}, {"Bytes", "0xAB", "0xab"}, {"Bytes", "0xabc", ""}, {"Bytes", "abc", ""}, {"Bytes", "", ""}, {"Bytes", "0x", "0x"},
		{"BigUInt", "0x" + strings.Repeat("01", 64), "0x" + strings.Repeat("01", 64)}, {"BigUInt", "0x" + strings.Repeat("01", 65), ""},
		{"Account", "0x" + strings.Repeat("00", 32), "0x" + strings.Repeat("00", 32)}, {"Account", "0x00", ""},
		{"arc4.UInt16", "0x0102", "0x0102"}, {"arc4.UInt16", "0x01", ""}, {"tuple[bool, UInt64]", "0x800000000000000001", "0x800000000000000001"}, {"tuple[bool, UInt64]", "0x80", ""},
		{"Asset", "7", "7"},
	} {
		text := strings.Replace(contract(""), "return a", "x = TemplateVar["+c.kind+"]('X')\n        y = x\n        return a + UInt64(y == x)", 1)
		built, reason := build(t, text, compiler.Options{Templates: map[string]string{"X": c.value}})
		if c.want == "" {
			if !strings.HasPrefix(reason, "a.py:5:13: E_TYPE: the value of the template X ") || c.value != "" && strings.Contains(reason, c.value) {
				t.Errorf("%+v: %s", c, reason)
			}
			continue
		}
		if reason != "" {
			t.Errorf("%+v: %s", c, reason)
			continue
		}
		if list := manifest(t, built[0]).Templates; len(list) != 1 || list[0].Name != "X" || list[0].Value != c.want {
			t.Errorf("%+v: %+v", c, list)
		}
	}
	text := strings.Replace(contract(""), "return a", "return a + TemplateVar[UInt64]('X', prefix='MY_')", 1)
	if _, reason := build(t, text, compiler.Options{Templates: map[string]string{"MY_X": "1"}}); reason != "" {
		t.Error(reason)
	}
	for _, name := range []string{"X", "TMPL_X"} {
		if _, reason := build(t, text, compiler.Options{Templates: map[string]string{name: "1"}}); !strings.Contains(reason, `E_NAME: no template is named "`+name) {
			t.Error(reason)
		}
	}
	// A function that no program calls needs no value.
	unused := contract("") + "@subroutine\ndef f() -> UInt64:\n    return TemplateVar[UInt64]('X')\n"
	if _, reason := build(t, unused, compiler.Options{}); reason != "" {
		t.Error(reason)
	}
}

// TestSumhash checks the only function for which there is no other compiler yet.
func TestSumhash(t *testing.T) {
	built, reason := build(t, strings.Replace(contract(""), "return a", "log(op.sumhash512(op.itob(a)))\n        return a", 1), compiler.Options{})
	if reason != "" || !strings.Contains(string(built[0].Files["approval.teal"]), "\nsumhash512\nlog\n") {
		t.Fatal(reason, string(built[0].Files["approval.teal"]))
	}
}

// TestInheritedSlots checks that the methods of a base class keep the scratch
// slots that it asked for.
func TestInheritedSlots(t *testing.T) {
	all, reason := build(t, `from algopy import *
class Base(ARC4Contract, scratch_slots=(5, 7)):
    @arc4.abimethod
    def put(self, i: UInt64) -> None:
        op.Scratch.store(i, 9)
class A(Base, scratch_slots=(6,)):
    @arc4.abimethod
    def a(self) -> UInt64:
        return op.Scratch.load_uint64(6)
`, compiler.Options{})
	if reason != "" {
		t.Fatal(reason)
	}
	for _, c := range all {
		if got, want := manifest(t, c).Scratch, map[string][]int{"Base": {5, 7}, "A": {5, 6, 7}}[c.Name]; !slices.Equal(got, want) {
			t.Errorf("%s has the slots %v, want %v", c.Name, got, want)
		}
	}
}

// TestAutosalt requires that the option changes no program. The node takes no
// signature program for whose account a private key can exist, so there is a
// salt wherever one is needed.
func TestAutosalt(t *testing.T) {
	salted := 0
	for n := range 8 {
		var first []byte
		for _, option := range []string{"", "autosalt=False", "autosalt=True", "autosalt=not OFF"} {
			built, reason := build(t, fmt.Sprintf("%sOFF = False\n@logicsig(%s)\ndef f(a: UInt64) -> bool:\n    return a == %d\n", all, option, 1000+n), compiler.Options{})
			if reason != "" {
				t.Fatal(option, reason)
			}
			program := built[0].Files["program.bin"]
			if first == nil {
				first = program
			}
			if !bytes.Equal(program, first) {
				t.Errorf("%s gives another program", option)
			}
			if strings.Contains(string(built[0].Files["program.map.json"]), `"salt"`) {
				salted++
			}
		}
	}
	if salted == 0 {
		t.Error("no program needs a salt, so this tests nothing")
	}
	plain, _ := build(t, contract(""), compiler.Options{})
	for option, want := range map[string]string{
		", autosalt=True": "", ", autosalt=False": "", ", autosalt=not True": "",
		", autosalt=1": "a.py:2:23: E_TYPE: want True or False", ", autosalt='x'": "a.py:2:23: E_TYPE: want True or False",
	} {
		built, reason := build(t, contract(option), compiler.Options{})
		if want != "" {
			if !strings.Contains(reason, want) {
				t.Errorf("%s: got %q", option, reason)
			}
		} else if reason != "" || !bytes.Equal(built[0].Files["approval.bin"], plain[0].Files["approval.bin"]) {
			t.Errorf("%s: %s, or another program", option, reason)
		}
	}
}
