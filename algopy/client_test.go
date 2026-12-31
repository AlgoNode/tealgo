package algopy

import (
	"bytes"
	"crypto/sha512"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
)

// TestClient writes a class for each contract of the examples. A program that
// uses it must know every method by the selector that the contract has.
func TestClient(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.py")
	seen := 0
	for _, file := range files {
		all, err := CompileFile(file, compiler.Options{AVM: 14, Templates: given(t, file)})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range all {
			raw := c.Files["contract.arc56.json"]
			if raw == nil {
				continue
			}
			text, err := Client(raw)
			if c.Name == "Encoded" && err != nil && strings.Contains(err.Error(), `"()" is no ARC-4 type`) {
				continue // Python has no name for the type of an empty struct in it
			}
			if err != nil {
				t.Errorf("%s: %v", c.Name, err)
				continue
			}
			var spec arc56
			if err := json.Unmarshal(raw, &spec); err != nil {
				t.Fatal(err)
			}
			dir, body := t.TempDir(), "import client\nfrom algopy import *\nclass Caller(ARC4Contract):\n  @arc4.abimethod\n  def go(self) -> None:\n    pass\n"
			for _, m := range spec.Methods {
				body += "    log(arc4.arc4_signature(client." + c.Name + "." + m.Name + "))\n"
			}
			for name, text := range map[string]string{"client.py": text, "caller.py": body} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			built, err := CompileFile(filepath.Join(dir, "caller.py"), compiler.Options{Plain: true})
			if err != nil {
				t.Errorf("%s: %v\n%s", c.Name, err, text)
				continue
			}
			for _, m := range spec.Methods {
				var in []string
				for _, a := range m.Args {
					in = append(in, a.Type)
				}
				sum := sha512.Sum512_256([]byte(m.Name + "(" + strings.Join(in, ",") + ")" + m.Returns.Type))
				if !bytes.Contains(built[0].Files["approval.bin"], sum[:4]) {
					t.Errorf("%s.%s has another signature in the client", c.Name, m.Name)
				}
				seen++
			}
		}
	}
	if seen < 50 {
		t.Error("only", seen, "methods")
	}
}

func TestClientNames(t *testing.T) {
	const spec = `{"name": "9 lives", "desc": "a \"\"\" \\", "structs": {
		"a.Out": [{"name": "in", "type": "a.In"}, {"name": "x", "type": [{"name": "p", "type": "uint8"}, {"name": "q", "type": "bool"}]}],
		"a.In": [{"name": "class", "type": "uint64[]"}]},
		"methods": [
			{"name": "do-it", "args": [{"type": "pay"}, {"type": "account", "name": "self"}, {"type": "((uint64[]),(uint8,bool))", "struct": "a.Out"}], "returns": {"type": "void"}, "actions": {"create": ["OptIn"], "call": []}},
			{"name": "do.it", "desc": "more", "readonly": true, "args": [], "returns": {"type": "ufixed128x3"}, "actions": {"create": ["NoOp"], "call": ["NoOp"]}}]}`
	got, err := Client([]byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"class In(algopy.arc4.Struct):\n    class_: algopy.arc4.DynamicArray[algopy.arc4.UIntN[typing.Literal[64]]]\n\n\nclass Out(",
		"    in_: In\n    x: algopy.arc4.Tuple[algopy.arc4.UIntN[typing.Literal[8]], algopy.arc4.Bool]\n",
		"class x9_lives(algopy.arc4.ARC4Client, typing.Protocol):\n    \"\"\"\n    a \\\"\\\"\\\" \\\\\n",
		"(name=\"do-it\", create=\"require\", allow_actions=[\"OptIn\"], resource_encoding=\"index\")\n    def do_it(self, arg1: algopy.gtxn.PaymentTransaction, self_: algopy.Account, arg3: Out) -> None: ...",
		"(name=\"do.it\", create=\"allow\", readonly=True)\n    def do_it_2(self) -> algopy.arc4.BigUFixedNxM[typing.Literal[128], typing.Literal[3]]:\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	for text, want := range map[string]string{
		`{`:               "no ARC-56",
		`{"name": "A"}`:   "the name or the methods are missing",
		`{"methods": []}`: "the name or the methods are missing",
		`{"name": "A", "methods": [], "structs": {"S": [{"name": "a", "type": "S"}]}}`:                                               `the struct "S" holds itself`,
		`{"name": "A", "methods": [], "structs": {"S": [{"name": "a", "type": "int"}]}}`:                                             `"int" is no ARC-4 type`,
		`{"name": "A", "methods": [], "structs": {"S": [{"name": "a", "type": [{"name": "b", "type": "x"}]}]}}`:                      `"x" is no ARC-4 type`,
		`{"name": "A", "methods": [], "structs": {"S": [{"name": "a", "type": 5}]}}`:                                                 `"5" is no type`,
		`{"name": "A", "methods": [], "structs": {"S": []}}`:                                                                         `the struct "S" is empty`,
		`{"name": "A", "methods": [{"name": "m", "args": [{"type": "x"}]}]}`:                                                         `the method "m": "x" is no ARC-4 type`,
		`{"name": "A", "methods": [{"name": "m", "returns": {"type": "x"}}]}`:                                                        `the method "m": "x" is no ARC-4 type`,
		`{"name": "A", "methods": [{"name": "m", "returns": {"type": "void"}, "actions": {"create": ["NoOp"], "call": ["OptIn"]}}]}`: "creates with other actions",
	} {
		if _, err := Client([]byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", text, err)
		}
	}
}
