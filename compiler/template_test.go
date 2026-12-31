package compiler

import (
	"bytes"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// tariff holds a value for each template of the ledger fixture.
var tariff = map[string]string{"FEE": "1_000", "ROUNDS": "0x3", "OPEN": "true", "KEY": `"p\x00é"`, "CAP": "340282366920938463463374607431768211455", "TIER": "0"}

// A build with values equals a build with the same literals in the source.
func TestTemplateEqualsLiteral(t *testing.T) {
	data, err := os.ReadFile("../m1/testdata/templates/tariff.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	pasted := src
	for name, value := range tariff {
		form := regexp.MustCompile(` *= Template\[(\w+)\]\("` + name + `"\)`)
		if pasted = form.ReplaceAllString(pasted, " $1 = "+value); !strings.Contains(pasted, " = "+value) {
			t.Fatal(name)
		}
	}
	if strings.Contains(pasted, "Template") {
		t.Fatal(pasted)
	}
	same := func(a, b *Artifact) {
		t.Helper()
		for _, file := range []string{"approval.bin", "approval.teal", "clear.bin", "clear.teal"} {
			if !bytes.Equal(a.Files[file], b.Files[file]) {
				t.Errorf("%s differs:\n%s\n%s", file, a.Files[file], b.Files[file])
			}
		}
		for _, key := range []string{"slots", "schema", "routes", "bytes"} {
			if !reflect.DeepEqual(parsed(t, a)[key], parsed(t, b)[key]) {
				t.Error("manifest differs in", key)
			}
		}
	}
	build := func(values map[string]string) *Artifact {
		t.Helper()
		a, err := BuildWith("tariff.go", data, Options{Templates: values})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := build(tariff)
	same(a, mustBuild(t, pasted))
	if !reflect.DeepEqual(a.Files, build(tariff).Files) {
		t.Fatal("unstable build")
	}
	if qualified, err := BuildWith("tariff.go", bytes.ReplaceAll(data, []byte(" Template["), []byte(" avm.Template[")), Options{Templates: tariff}); err != nil {
		t.Error(err)
	} else {
		same(a, qualified)
	}
	m := parsed(t, a)
	got, err := json.Marshal(m["templates"])
	if err != nil || m["language"] != Language || string(got) != `[{"name":"CAP","type":"uint128","value":"340282366920938463463374607431768211455"},`+
		`{"name":"FEE","type":"uint64","value":"1000"},{"name":"KEY","type":"bytes","value":"0x7000c3a9"},{"name":"OPEN","type":"bool","value":"true"},`+
		`{"name":"ROUNDS","type":"uint64","value":"3"},{"name":"TIER","type":"uint8","value":"0"}]` {
		t.Fatalf("%v %s", m["language"], got)
	}
	// The manifest's own values build the same programs.
	again := map[string]string{}
	for _, row := range m["templates"].([]any) {
		row := row.(map[string]any)
		again[row["name"].(string)] = row["value"].(string)
	}
	if !reflect.DeepEqual(a.Files, build(again).Files) {
		t.Fatal("values of the manifest give another build")
	}
}

func TestRejectTemplate(t *testing.T) {
	one := func(kind string) string { return head + "const a = Template[" + kind + "](\"A\")\n" + route + tail }
	const call = "Template["
	for _, tc := range []struct{ id, at, src, value string }{
		{"E_SYNTAX", "app." + call, strings.Replace(one("uint64"), call, "app."+call, 1), ""},
		{"E_SYNTAX", call, strings.Replace(one("uint64"), `"A"`, `"a"`, 1), "1"},
		{"E_SYNTAX", call, strings.Replace(one("uint64"), `"A"`, `"A B"`, 1), "1"},
		{"E_SYNTAX", call, strings.Replace(one("uint64"), `"A"`, `"A", 1`, 1), "1"},
		{"E_SYNTAX", call, strings.Replace(one("uint64"), `"A"`, ``, 1), "1"},
		{"E_SYNTAX", call, strings.Replace(one("uint64"), `"A"`, `A`, 1), "1"},
		{"E_SYNTAX", call, one("uint64"), "010"},
		{"E_SYNTAX", call, head + "const a uint64 = 1 + Template[uint64](\"A\")\n" + route + tail, "1"},
		{"E_NAME", "Template[uint64](\"A\")\nfunc", head + "const a = Template[uint64](\"A\")\nconst b = Template[uint64](\"A\")\nfunc run() {}\n" + tail, "1"},
		{"E_NAME", "Template(x", head + "func Template(x uint64) {}\n" + route + tail, ""},
		{"E_NAME", "//tealgo:app", head + route + tail, "1"},
		{"E_NAME", "//tealgo:app", head + route + tail, "1"},
		{"E_NAME", call, one("uint64"), ""},
		{"E_TYPE", call, one("string"), `"x"`},
		{"E_TYPE", call, one("[32]byte"), known},
		{"E_TYPE", call, one("address"), `"x"`},
		{"E_TYPE", call, one("address"), strconv.Quote(known)},
		{"E_TYPE", call, one("address"), strings.ToLower(known)},
		{"E_TYPE", call, one("address"), known + "="},
		{"E_TYPE", call, one("address"), " " + known},
		{"E_TYPE", call, one("address"), known[:57]},
		{"E_TYPE", call, one("address"), "Z" + known[1:]},  // another account with this checksum
		{"E_TYPE", call, one("address"), known[:57] + "B"}, // the same bytes, but not the text of the address
		{"E_TYPE", call, one("address"), "0x" + strings.Repeat("00", 32)},
		{"E_TYPE", call, one("address"), "Zero()"},
		{"E_TYPE", call, one("address"), "Address(\"" + known + "\")"},
		{"E_TYPE", call, one("bytes"), known},
		{"E_TYPE", call, one("biguint"), "1"},
		{"E_TYPE", call, one("uint8"), "256"},
		{"E_TYPE", call, one("uint64"), "18446744073709551616"},
		{"E_TYPE", call, one("uint64"), "-1"},
		{"E_TYPE", call, one("uint64"), "+1"},
		{"E_TYPE", call, one("uint64"), " 1"},
		{"E_TYPE", call, one("uint64"), "1//x"},
		{"E_TYPE", call, one("uint64"), "(1)"},
		{"E_TYPE", call, one("uint64"), "1.0"},
		{"E_TYPE", call, one("uint64"), "true"},
		{"E_TYPE", call, one("uint64"), "top"},
		{"E_TYPE", call, one("bool"), "1"},
		{"E_TYPE", call, one("bool"), "True"},
		{"E_TYPE", call, one("bytes"), "true"},
		{"E_TYPE", call, one("bytes"), "'x'"},
		{"E_TYPE", call, one("bytes"), "0xabc"},
		{"E_TYPE", call, one("bytes"), "0x" + strings.Repeat("00", 4097)},
		{"E_SYNTAX", "Template(\"X\")\n}", head + "//tealgo:method\nfunc Run() {\nTemplate(\"X\")\n}\n" + tail, ""},
		// Checks after substitution see the real value.
		{"E_TYPE", "a:\ndefault", head + "const a = Template[uint64](\"A\")\n//tealgo:method\nfunc Run(x uint64) {\nswitch x {\ncase 7:\ncase a:\ndefault:\n}\n}\n" + tail, "7"},
		{"E_SCHEMA", "a)\n", head + "const a = Template[bytes](\"A\")\nvar x = Global[uint64](\"k\")\nvar y = Global[uint64](a)\n" + route + tail, "0x6b"},
		{"E_SCHEMA", "a)\n", head + "const a = Template[bytes](\"A\")\nvar y = Global[uint64](a)\n" + route + tail, "0x" + strings.Repeat("00", 65)},
	} {
		values := map[string]string{}
		if tc.value != "" {
			values["A"] = tc.value
		}
		wantWith(t, tc.id, tc.at, tc.src, 0, values)
	}
	wantWith(t, "E_TYPE", call, one("uint64"), 0, map[string]string{"A": ""})
}

func TestTemplateMessages(t *testing.T) {
	src := head + "const a = Template[bytes](\"A\")\nconst b = Template[uint64](\"B\")\n" + route + tail
	for _, secret := range []string{"hunter2", `"hunter2`, "0xhunter2", "'hunter2'"} {
		_, err := BuildWith("x.go", []byte(src), Options{Templates: map[string]string{"A": secret, "B": "1"}})
		if err == nil || strings.Contains(err.Error(), "hunter2") || !strings.Contains(err.Error(), "x.go:3:11: E_TYPE: the value of template A ") {
			t.Error(err)
		}
	}
	// Neither does a check that runs after substitution.
	for id, use := range map[string]string{
		"E_SCHEMA": "var x = Global[uint64](a)\nvar y = Global[uint64](a)\n" + route,
		"E_ABI":    "//tealgo:method\nfunc Run() { Log(Selector(a)) }\n",
	} {
		_, err := BuildWith("x.go", []byte(head+"const a = Template[bytes](\"A\")\n"+use+tail), Options{Templates: map[string]string{"A": `"hunter2"`}})
		if err == nil || strings.Contains(err.Error(), "hunter2") || !strings.Contains(err.Error(), id) {
			t.Error(err)
		}
	}
	// All missing and unknown names come at once.
	_, err := BuildWith("x.go", []byte(src), Options{Templates: map[string]string{"C": "1", "D": "1"}})
	if err == nil || strings.Count(err.Error(), "E_NAME") != 4 {
		t.Error(err)
	}
}

const known = "Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA"

// An address from the build is the constant that Address makes in the source,
// also in a type of the source, and in another program.
func TestTemplateAddress(t *testing.T) {
	const zero = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAY5HFKQ"
	source := func(a, b string) string {
		return head + "type Owner address\nconst owner = " + a + "\nconst payee = " + b + "\nvar kept = Global[address](\"k\")\n" +
			"var sums = BoxMap[address, uint64](\"s\")\n//tealgo:method\nfunc Run(x address, o Owner) (bool, bytes) {\nAssert(txn.Sender == payee)\nkept = payee\nsums[payee] = 5\n" +
			"switch x {\ncase payee:\nreturn o == owner, AddressBytes(payee)\ncase address(owner):\nreturn true, Encode(owner)\n}\nreturn payee == Zero(), \"\"\n}\n" + tail
	}
	src := source(`Template[Owner]("OWNER")`, `avm.Template[address]("PAYEE")`)
	written := strings.NewReplacer(`Template[Owner]("OWNER")`, `Owner(Address("`+zero+`"))`, `avm.Template[address]("PAYEE")`, `Address("`+known+`")`).Replace(src)
	for _, o := range []Options{{}, {AVM: 13}, {Plain: true}} {
		literal, err := BuildWith("x.go", []byte(written), o)
		if err != nil {
			t.Fatal(err)
		}
		o.Templates = map[string]string{"OWNER": zero, "PAYEE": known}
		a, err := BuildWith("x.go", []byte(src), o)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"approval.bin", "approval.teal"} {
			if !bytes.Equal(a.Files[name], literal.Files[name]) {
				t.Errorf("%s:\n%s\n%s", name, a.Files[name], literal.Files[name])
			}
		}
		row := func(name, value string) any { return map[string]any{"name": name, "type": "address", "value": value} }
		if got := parsed(t, a)["templates"]; !reflect.DeepEqual(got, []any{row("OWNER", zero), row("PAYEE", known)}) {
			t.Error(got) // these values repeat the build
		}
		var c struct {
			TemplateVariables map[string]struct{ Type, Value string }
		}
		if err := json.Unmarshal(a.Files["contract.arc56.json"], &c); err != nil {
			t.Fatal(err)
		}
		raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(known)
		if got := c.TemplateVariables["PAYEE"]; err != nil || got.Type != "address" || got.Value != base64.StdEncoding.EncodeToString(raw[:32]) {
			t.Error(got)
		}
	}
	// A message names the template and not its value.
	_, err := BuildWith("x.go", []byte(src), Options{Templates: map[string]string{"OWNER": zero, "PAYEE": "hunter2"}})
	if err == nil || !strings.Contains(err.Error(), "E_TYPE: the value of template PAYEE is no address: that is 58 characters, A to Z and 2 to 7") || strings.Contains(err.Error(), "hunter2") {
		t.Error(err)
	}
}

// The one form of a template has its type at the call. The messages for every
// other form have the line to write.
func TestTemplateForm(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{`const fee uint64 = Template("FEE")`, `a template names its type at the call: write fee = Template[uint64]("FEE"), or run tealgo fix`},
		{`const role Role = avm.Template("ROLE")`, `a template names its type at the call: write role = Template[Role]("ROLE"), or run tealgo fix`},
		{"const (\na = 1\nto address = Template(\"TO\")\n)", `a template names its type at the call: write to = Template[address]("TO"), or run tealgo fix`},
		{`const fee = Template("FEE")`, `a template names its type at the call: write fee = Template[uint64]("FEE"), or run tealgo fix`},
		{`const fee uint64 = Template[uint64]("FEE")`, `the type of a template stands only at the call: write fee = Template[uint64]("FEE")`},
		{`const _ = Template[bool]("OPEN")`, `a template needs a constant with a name, as in fee = Template[bool]("OPEN")`},
	} {
		_, err := BuildWith("x.go", []byte(head+"type Role uint8\n"+tc.line+"\n"+route+tail), Options{Templates: map[string]string{}})
		if err == nil || !strings.HasSuffix(err.Error(), "E_SYNTAX: "+tc.want) {
			t.Errorf("%s: %v", tc.line, err)
		}
	}
	// Names of a list and a repeated line keep their own rules.
	a, err := BuildWith("x.go", []byte(head+"type Role uint8\nconst (\na, b = Template[Role](\"A\"), avm.Template[uint64](\"B\")\n)\n//tealgo:method\nfunc Run() uint64 { return uint64(a) + b }\n"+tail),
		Options{Templates: map[string]string{"A": "1", "B": "2"}})
	if err != nil || !strings.Contains(string(a.Files["approval.teal"]), " 3\n") {
		t.Error(err)
	}
	if _, err := BuildWith("x.go", []byte(head+"const (\na = Template[uint64](\"A\")\nb\n)\n"+route+tail), Options{Templates: map[string]string{"A": "1"}}); err == nil ||
		!strings.Contains(err.Error(), "x.go:5:1: E_NAME: b repeats an expression: template A is already used by a") {
		t.Error(err)
	}
}
