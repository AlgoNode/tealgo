package compiler

import (
	"bytes"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const described = `// Package shop sells rows.
//
//tealgo:app local=1,2
package shop

// Row has no place for this comment.
type Row struct {
	Amount uint64
	On     bool
}

type Note struct {
	Title string
	First Row
	Rest  []Row
}

type Spare struct{ N uint64 }

type Line struct{ At uint16 }

type Sum struct{ Total uint64 }

type AVMBytes struct{ Data bytes }

// The price in cents,
// before tax.
var price = Global[uint64]("price")
var owner = Global[address]("\x00o")
var memo = Local[bytes]("m")

//tealgo:bare create NoOp
//tealgo:bare create OptIn
func Start() {}

//tealgo:bare call CloseOut
func Leave() {}

// Opens a shop.
//
// It uses "quotes" & <signs>.
//
//tealgo:method create NoOp,DeleteApplication name=make
//tealgo:method call OptIn name=make
func Build(n Note, rows [2]Row) {}

//tealgo:readonly
func Both(on bool, who Raw[account]) (Row, Sum) { return Row{Amount: 1, On: on}, Sum{Total: 2} }

//tealgo:method
func Same(r Raw[Row]) Raw[Row] { return RawResult[Row](RawBytes(r)) }

//tealgo:method
func Hidden(x AVMBytes, lines [][2]Line) AVMBytes { return x }

//tealgo:clear
func Clear() bool { return true }
`

// The expected text follows from the ARC-56 definition by hand.
const description = `{
"arcs": [22],
"bareActions": {"call": ["CloseOut"], "create": ["NoOp", "OptIn"]},
"desc": "Package shop sells rows.",
"events": [],
"methods": [
{"actions": {"call": ["OptIn"], "create": ["NoOp", "DeleteApplication"]},
 "args": [{"name": "n", "struct": "Note", "type": "(string,(uint64,bool),(uint64,bool)[])"}, {"name": "rows", "type": "(uint64,bool)[2]"}],
 "desc": "Opens a shop.\n\nIt uses \"quotes\" & <signs>.", "name": "make", "returns": {"type": "void"}},
{"actions": {"call": ["NoOp"], "create": []},
 "args": [{"name": "on", "type": "bool"}, {"name": "who", "type": "account"}],
 "name": "both", "readonly": true, "returns": {"type": "((uint64,bool),(uint64))"}},
{"actions": {"call": ["NoOp"], "create": []},
 "args": [{"name": "r", "struct": "Row", "type": "(uint64,bool)"}],
 "name": "same", "returns": {"struct": "Row", "type": "(uint64,bool)"}},
{"actions": {"call": ["NoOp"], "create": []},
 "args": [{"name": "x", "type": "(byte[])"}, {"name": "lines", "type": "(uint16)[2][]"}],
 "name": "hidden", "returns": {"type": "(byte[])"}}],
"name": "shop",
"networks": {},
"state": {
"keys": {"box": {}, "global": {
 "owner": {"key": "AG8=", "keyType": "AVMBytes", "valueType": "address"},
 "price": {"desc": "The price in cents,\nbefore tax.", "key": "cHJpY2U=", "keyType": "AVMString", "valueType": "AVMUint64"}},
 "local": {"memo": {"key": "bQ==", "keyType": "AVMString", "valueType": "AVMBytes"}}},
"maps": {"box": {}, "global": {}, "local": {}},
"schema": {"global": {"bytes": 1, "ints": 1}, "local": {"bytes": 2, "ints": 1}}},
"structs": {
"Line": [{"name": "At", "type": "uint16"}],
"Sum": [{"name": "Total", "type": "uint64"}],
"Note": [{"name": "Title", "type": "string"}, {"name": "First", "type": "Row"}, {"name": "Rest", "type": "(uint64,bool)[]"}],
"Row": [{"name": "Amount", "type": "uint64"}, {"name": "On", "type": "bool"}]}
}`

const arc56File = "contract.arc56.json"

// sameJSON wants the canonical bytes of the expected value.
func sameJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(want), &v); err != nil {
		t.Fatal(err)
	}
	text, err := encode(v)
	if err != nil || !bytes.Equal(got, text) {
		t.Fatalf("%v\n got %s\nwant %s", err, got, text)
	}
}

// member returns one member of a JSON object.
func member(t *testing.T, text []byte, name string) []byte {
	t.Helper()
	var all map[string]json.RawMessage
	if err := json.Unmarshal(text, &all); err != nil {
		t.Fatal(err)
	}
	return append(all[name], '\n')
}

func TestInterface(t *testing.T) {
	a := mustBuild(t, described)
	sameJSON(t, a.Files[arc56File], description)
	m := parsed(t, a)
	if m["files"].(map[string]any)[arc56File] != digest(a.Files[arc56File]) {
		t.Error("wrong digest")
	}
	rows := m["routes"].([]any)
	both, same := rows[3].(map[string]any), rows[4].(map[string]any)
	if !reflect.DeepEqual(both["uncheckedInputs"], []any{1.0}) || both["uncheckedResult"] != nil || same["uncheckedResult"] != true || both["unverified"] != nil {
		t.Error("raw values are not marked", both, same)
	}
	sameJSON(t, member(t, a.Files["manifest.json"], "arc56"), `{"partial":[]}`)
}

func TestCommentsOnlyDescribe(t *testing.T) {
	var lines []string
	for _, line := range strings.Split(described, "\n") {
		if !strings.HasPrefix(line, "//") || strings.HasPrefix(line, "//tealgo:") {
			lines = append(lines, line)
		}
	}
	with, without := mustBuild(t, described), mustBuild(t, strings.Join(lines, "\n"))
	for _, file := range []string{"approval.bin", "approval.teal", "clear.bin", "clear.teal"} {
		if !bytes.Equal(with.Files[file], without.Files[file]) {
			t.Error("a comment changed", file)
		}
	}
	if bytes.Contains(without.Files[arc56File], []byte(`"desc"`)) {
		t.Error("invented a description")
	}
}

// The numbers name ARC-22 for readonly methods and ARC-28 for events, also
// for events that only the clear program or a manual router logs.
func TestInterfaceStandards(t *testing.T) {
	const (
		event   = "type Sold struct { N uint64 }\n"
		get     = "//tealgo:readonly\nfunc Get() uint64 { return 1 }\n"
		sell    = "//tealgo:method\nfunc Sell() { Emit(Sold{N: 1}) }\n"
		plain   = "//tealgo:method\nfunc Run() {}\n"
		clear   = "\n//tealgo:clear\nfunc Clear() bool { Emit(Sold{N: 1}); return true }\n"
		router  = "//tealgo:router\n//tealgo:wire call NoOp get()uint64\nfunc Approve() bool { Emit(Sold{N: 1}); return true }\n"
		version = "//tealgo:app\npackage p\n"
	)
	for _, c := range []struct{ source, want string }{
		{plain + tail, `[]`},
		{event + plain + tail, `[]`}, // a record that nothing logs
		{get + tail, `[22]`},
		{event + sell + tail, `[28]`},
		{event + get + sell + tail, `[22,28]`},
		{event + get + clear, `[22,28]`},
		{event + router + tail, `[28]`},
	} {
		sameJSON(t, member(t, mustBuild(t, version+c.source).Files[arc56File], "arcs"), c.want)
	}
}

func TestManualInterface(t *testing.T) {
	const router = `// Not the description of one method.
//
//tealgo:router
//tealgo:wire create NoOp,OptIn make((uint64,(bool,string)[2])[],pay,asset)void
//tealgo:wire call NoOp get()(uint64,byte[])
//tealgo:wire call DeleteApplication get()(uint64,byte[])
//tealgo:wire call OptIn bare
func Approve() bool { return true }`
	a := mustBuild(t, head+router+tail)
	call := `"actions":{"call":["NoOp","DeleteApplication"],"create":[]}`
	sameJSON(t, member(t, a.Files[arc56File], "methods"), `[{"actions":{"call":[],"create":["NoOp","OptIn"]},
		"args":[{"type":"(uint64,(bool,string)[2])[]"},{"type":"pay"},{"type":"asset"}],"name":"make","returns":{"type":"void"}},
		{`+call+`,"args":[],"name":"get","returns":{"type":"(uint64,byte[])"}}]`)
	sameJSON(t, member(t, a.Files[arc56File], "bareActions"), `{"call":["OptIn"],"create":[]}`)
	sameJSON(t, member(t, a.Files["manifest.json"], "arc56"), `{"partial":["routes"]}`)
	for _, r := range parsed(t, a)["routes"].([]any) {
		if r.(map[string]any)["unverified"] != true {
			t.Error("route is not marked", r)
		}
	}
	none := mustBuild(t, head+"//tealgo:router\nfunc Approve() bool { return true }"+tail)
	if _, ok := none.Files[arc56File]; ok || len(none.Files) != 7 {
		t.Error("described a router without declared routes")
	}
	sameJSON(t, member(t, none.Files["manifest.json"], "arc56"), `{"partial":["routes"]}`)
}

func TestTemplateInterface(t *testing.T) {
	src := head + "const a = Template[uint64](\"A\")\nconst b = Template[uint16](\"B\")\nconst c = Template[uint128](\"C\")\n" +
		"const d = Template[bool](\"D\")\nconst e = Template[bytes](\"E\")\nconst f = Template[byte](\"F\")\nvar slot = Global[uint64](e)\n" + route + tail
	a, err := BuildWith("x.go", []byte(src), Options{Templates: map[string]string{"A": "258", "B": "258", "C": "258", "D": "true", "E": `"k"`, "F": "0"}})
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, member(t, a.Files[arc56File], "templateVariables"), `{
		"A":{"type":"AVMUint64","value":"AAAAAAAAAQI="},"B":{"type":"uint16","value":"AQI="},
		"C":{"type":"uint128","value":"AAAAAAAAAAAAAAAAAAABAg=="},"D":{"type":"bool","value":"gA=="},
		"E":{"type":"AVMBytes","value":"aw=="},"F":{"type":"byte","value":"AA=="}}`)
	if !bytes.Contains(a.Files[arc56File], []byte(`"slot":{"key":"aw=="`)) {
		t.Error("the key is not the template value")
	}
	if bytes.Contains(mustBuild(t, head+route+tail).Files[arc56File], []byte("templateVariables")) {
		t.Error("empty template list")
	}
}

// Only a key that is computed or has no descriptor leaves a scope open.
func TestPartialState(t *testing.T) {
	vars := "//tealgo:app global=2,2 local=2,2\npackage p\nvar g = Global[uint64](\"g\")\nvar l = Local[uint64](\"l\")\nconst k bytes = \"g\"\n"
	for body, want := range map[string]string{
		"g.Set(1)\nGPut(k, 2)\nl.Set(txn.Sender, 1)\n_ = LExists(txn.Sender, \"l\")": `[]`,
		"GPut(\"l\", 2)":                                  `["global"]`,
		"_ = GExists(\"other\")":                          `["global"]`,
		"GDelete(k + k)":                                  `["global"]`,
		"LPut(txn.Sender, \"g\", 1)":                      `["local"]`,
		"_ = LExists(txn.Sender, txn.ApplicationArgs[1])": `["local"]`,
		"helper(k)":                                       `["global"]`,
	} {
		a := mustBuild(t, vars+"func helper(key bytes) { GPut(key, 1) }\n//tealgo:method\nfunc Run() {\n"+body+"\n}"+tail)
		sameJSON(t, member(t, a.Files["manifest.json"], "arc56"), `{"partial":`+want+`}`)
	}
}

func TestInterfaceBoxes(t *testing.T) {
	src := head + "type K struct { A uint8; B bool }\n// Rows by key.\nvar rows = BoxMap[K, []K](\"r:\")\n//tealgo:method\nfunc F(k K) { rows.Set(k, []K{k})%s }\n" + tail
	for raw, partial := range map[string]string{"": `[]`, "\nBoxPut(\"b\", \"c\")": `["box"]`} {
		a, err := Build("contract.go", []byte(strings.Replace(src, "%s", raw, 1)))
		if err != nil {
			t.Fatal(err)
		}
		row := `"box":{"rows":{"desc":"Rows by key.","keyType":"K","prefix":"cjo=","valueType":"(uint8,bool)[]"}}`
		if !strings.Contains(string(a.Files["contract.arc56.json"]), row) || !strings.Contains(string(a.Files["manifest.json"]), `"partial":`+partial) {
			t.Errorf("%s\n%s", a.Files["contract.arc56.json"], a.Files["manifest.json"])
		}
	}
}

// A method lists what it or its helpers can log, the contract lists everything.
func TestEventInterface(t *testing.T) {
	events := "// Sold is final.\ntype Sold struct { At Spot; All []Spot }\ntype Spot struct { N uint8 }\ntype Never struct { N uint8 }\ntype Gone struct { N uint8 }\n" +
		"func deep(s Spot) { Emit(s) }\nfunc sell(s Spot) { deep(s)\nEmit(Sold{At: s, All: []Spot{s}}) }\nfunc unused() { Emit(Never{N: 1}) }\n"
	exit := "\n//tealgo:clear\nfunc Clear() bool { Emit(Gone{N: 1})\nreturn true }\n"
	const spot = `{"args":[{"name":"N","type":"uint8"}],"name":"Spot"}`
	const sold = `{"args":[{"name":"At","struct":"Spot","type":"(uint8)"},{"name":"All","type":"(uint8)[]"}],"desc":"Sold is final.","name":"Sold"}`
	const gone = `{"args":[{"name":"N","type":"uint8"}],"name":"Gone"}`
	const at = `"actions":{"call":["NoOp"],"create":[]},"args":[],"returns":{"type":"void"}`
	a := mustBuild(t, head+events+"//tealgo:method\nfunc One() { sell(Spot{N: 1}) }\n//tealgo:method\nfunc Two() { Emit(Spot{N: 2}) }\n//tealgo:method\nfunc Three() {}\n"+exit)
	sameJSON(t, member(t, a.Files[arc56File], "events"), `[`+gone+`,`+sold+`,`+spot+`]`)
	sameJSON(t, member(t, a.Files[arc56File], "methods"), `[{"name":"one","events":[`+sold+`,`+spot+`],`+at+`},{"name":"two","events":[`+spot+`],`+at+`},{"name":"three",`+at+`}]`)
	sameJSON(t, member(t, a.Files["manifest.json"], "events"), `[{"signature":"Gone(uint8)","selector":"`+wireSelector("Gone(uint8)")+`"},
		{"signature":"Sold((uint8),(uint8)[])","selector":"`+wireSelector("Sold((uint8),(uint8)[])")+`"},{"signature":"Spot(uint8)","selector":"`+wireSelector("Spot(uint8)")+`"}]`)
	// A manual router does not say which route logs an event.
	a = mustBuild(t, head+events+"//tealgo:router\n//tealgo:wire call NoOp one()void\nfunc Approve() bool { sell(Spot{N: 1})\nreturn true }\n"+exit)
	sameJSON(t, member(t, a.Files[arc56File], "events"), `[`+gone+`,`+sold+`,`+spot+`]`)
	sameJSON(t, member(t, a.Files[arc56File], "methods"), `[{"name":"one",`+at+`}]`)
}

func wireSelector(signature string) string {
	sum := sha512.Sum512_256([]byte(signature))
	return hex.EncodeToString(sum[:4])
}
