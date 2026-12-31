package compiler

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const otherHead = `//tealgo:app
package p
type Row struct { Who address; N uint64; On bool; Off bool }
var rows = BoxMap[uint64, Row]("r")
var note = Box[string]("note")
var long = Box[[300]Row]("long")
var total = Global[uint64]("total")
func away(vault uint64, id uint64) { rows.Other(vault).Part(id).N = 1 }
func grant(on bool) { AppParamSet(AppForeignBoxReads, on) }
`

func otherBody(directive, body string) string {
	return otherHead + directive + "\nfunc Run(who address, x uint64, y uint64, row Row, on bool, b bytes) {\n" + body + "\n}\n" + tail
}

func TestOtherBoxes(t *testing.T) {
	for body, op := range map[string]string{
		"_ = rows.Other(x).Must(y)\n_ = rows.Other(x).GetOr(y, row)": "app_box_get",
		"_, on = rows.Other(x).Get(y)":                               "app_box_get",
		"on = rows.Other(x).Exists(y)":                               "app_box_len",
		"rows.Other(x).Set(y, row)":                                  "app_box_put",
		"on = rows.Other(x).Create(y)":                               "app_box_create",
		"on = rows.Other(x).Delete(y)":                               "app_box_del",
		"on = rows.Other(x).Part(y).On":                              "app_box_extract",
		"rows.Other(x).Part(y).On = on":                              "app_box_replace",
		"long.Other(x + 1).Part()[y] = row":                          "app_box_replace",
		"note.Other(1234).Set(note.Other(x).Must())":                 "app_box_put",
		"b, on = OtherBoxGet(x, b)":                                  "app_box_get",
		"y, on = OtherBoxLen(x, b)":                                  "app_box_len",
		"b = OtherBoxExtract(x, b, 0, 8)":                            "app_box_extract",
		"on = OtherBoxCreate(x, b, 8)":                               "app_box_create",
		"on = avm.OtherBoxDelete(x, b)":                              "app_box_del",
		"OtherBoxPut(x, b, b)":                                       "app_box_put",
		"OtherBoxResize(x, b, 8)":                                    "app_box_resize",
		"OtherBoxReplace(x, b, 0, b)":                                "app_box_replace",
		"OtherBoxSplice(x, b, 0, 1, b)":                              "app_box_splice",
		"AppParamSet(AppForeignBoxReads, true)":                      "app_params_set AppForeignBoxReads",
		"AppParamSet(AppFamilyBoxAccess, x > y)":                     "app_params_set AppFamilyBoxAccess",
	} {
		for _, options := range []Options{{}, {Plain: true}, {AVM: 13}} {
			a, err := BuildWith("p.go", []byte(otherBody("//tealgo:method", body)), options)
			if err != nil {
				t.Fatalf("%s: %v", body, err)
			}
			if !strings.Contains(string(a.Files["approval.teal"]), "\n"+op+"\n") {
				t.Errorf("%s has no %s", body, op)
			}
		}
	}
}

func TestOtherBoxRules(t *testing.T) {
	const method, readonly = "//tealgo:method", "//tealgo:readonly"
	for _, tc := range []struct{ id, at, kind, body string }{
		{"E_TYPE", "who)", method, "_ = rows.Other(who).Must(y)"},
		{"E_TYPE", "who)", method, "_ = rows.Other(x).Must(who)"},
		{"E_TYPE", "rows.Other()", method, "_ = rows.Other().Must(y)"},
		{"E_TYPE", "rows.Other(x, y)", method, "_ = rows.Other(x, y).Must(y)"},
		{"E_TYPE", "rows.Other(x)", method, "_ = rows.Other(x)"},
		{"E_TYPE", "rows.Other(x)", method, "_ = rows.Other(x).N"},
		{"E_TYPE", "rows.Other(x).Part(y)", method, "_ = rows.Other(x).Part(y)"},
		{"E_TYPE", "Other(y)", method, "_ = rows.Other(x).Other(y).Must(y)"},
		{"E_TYPE", "Len", method, "_ = rows.Other(x).Len(y)"},
		{"E_TYPE", "Must()", method, "_ = long.Other(x).Must()"},
		{"E_TYPE", "Create()", method, "_ = note.Other(x).Create()"},
		{"E_TYPE", "Other(x)", method, "_ = total.Other(x).Must()"},
		{"E_TYPE", "OtherBoxGet(b)", method, "b, on = OtherBoxGet(b)"},
		{"E_TYPE", "b, x)", method, "b, on = OtherBoxGet(b, x)"},
		{"E_TYPE", "AppCreator", method, "AppParamSet(AppCreator, true)"},
		{"E_TYPE", "1)", method, "AppParamSet(AppForeignBoxReads, 1)"},
		{"E_TYPE", "AppParamSet(x", method, "AppParamSet(x, AppForeignBoxReads, true)"},
		{"E_TYPE", "x, true", method, "AppParamSet(x, true)"},
		{"E_READONLY", "AppParamSet", readonly, "AppParamSet(AppForeignBoxReads, on)"},
		{"E_READONLY", "grant", readonly, "grant(on)"},
		{"E_READONLY", "away", readonly, "away(x, y)"},
		{"E_READONLY", "rows.Other(x).Set", readonly, "rows.Other(x).Set(y, row)"},
		{"E_READONLY", "rows.Other(x).Create", readonly, "_ = rows.Other(x).Create(y)"},
		{"E_READONLY", "rows.Other(x).Delete", readonly, "_ = rows.Other(x).Delete(y)"},
		{"E_READONLY", "rows.Other(x).Part(y).N", readonly, "rows.Other(x).Part(y).N = 1"},
		{"E_READONLY", "OtherBoxResize", readonly, "OtherBoxResize(x, b, 1)"},
		{"E_READONLY", "OtherBoxSplice", readonly, "OtherBoxSplice(x, b, 1, 1, b)"},
	} {
		src := otherBody(tc.kind, tc.body)
		want(t, tc.id, tc.at, src, strings.Index(src, "{\n"+tc.body))
	}
	mustBuild(t, otherBody(readonly, "_ = rows.Other(x).Must(y)\n_ = long.Other(x).Part()[y].On\nb, on = OtherBoxGet(x, b)\n_, _ = AppParam(x, AppFamilyBoxAccess)"))
	// The ledger lets a clear program change the settings, but not use a box.
	clear := func(body string) string {
		return otherHead + route + "\n//tealgo:clear\nfunc Clear() bool {\n" + body + "\nreturn true\n}\n"
	}
	mustBuild(t, clear("grant(false)"))
	for at, body := range map[string]string{"OtherBoxLen": "_, _ = OtherBoxLen(1, \"b\")", "rows.Other(1).Must": "_ = rows.Other(1).Must(1)", "away(": "away(1, 1)"} {
		src := clear(body)
		want(t, "E_CLEAR", at, src, strings.Index(src, body))
	}
	// A signature program has neither.
	sign := func(body string) string {
		return "//tealgo:lsig\npackage p\n//tealgo:sign appl allow=rekey,fee\nfunc Sign() bool {\n" + body + "\nreturn true\n}\n"
	}
	want(t, "E_TARGET", "OtherBoxDelete", sign("_ = OtherBoxDelete(1, \"b\")"), 0)
	want(t, "E_TARGET", "AppParamSet", sign("AppParamSet(AppForeignBoxReads, true)"), 0)
}

// A descriptor that only describes boxes elsewhere is no storage of this
// application. It can share names with others.
func TestOtherBoxInterface(t *testing.T) {
	const decl = "//tealgo:app\npackage p\nvar mine = BoxMap[uint64, uint64](\"k\")\nvar vault = BoxMap[uint64, bool](\"k\")\nvar pool = Box[bool](\"k12345678\")\n"
	build := func(body string) string {
		return decl + "//tealgo:method\nfunc Run(x uint64) {\n" + body + "\n}\n" + tail
	}
	a := mustBuild(t, build("mine.Set(1, mine.Other(x).Must(1))\n_ = vault.Other(x).Must(1)\n_ = pool.Other(1234).Delete()\n_, _ = OtherBoxLen(x, \"n\")\nAppParamSet(AppFamilyBoxAccess, true)"))
	state := member(t, a.Files[arc56File], "state")
	sameJSON(t, member(t, member(t, state, "maps"), "box"), `{"mine":{"keyType":"uint64","prefix":"aw==","valueType":"uint64"}}`)
	sameJSON(t, member(t, member(t, state, "keys"), "box"), `{}`)
	manifest := a.Files["manifest.json"]
	sameJSON(t, member(t, manifest, "access"), `{"reads":["app_box_get","app_box_len"],"writes":["app_box_del"],"settings":["AppFamilyBoxAccess"]}`)
	sameJSON(t, member(t, manifest, "slots"), `[{"keyHex":"6b","keyType":"uint64","name":"mine","scope":"box","type":"uint64"},
		{"keyHex":"6b","keyType":"uint64","name":"vault","other":true,"scope":"box","type":"bool"},
		{"keyHex":"6b3132333435363738","name":"pool","other":true,"scope":"box","type":"bool"}]`)
	if text := string(manifest); strings.Contains(text, "overlappingPrefixes") || !strings.Contains(text, `"partial":["box"]`) {
		t.Error(text)
	}
	resources := member(t, member(t, manifest, "resources"), "approval")
	sameJSON(t, member(t, resources, "settings"), `["AppFamilyBoxAccess"]`)
	var others struct {
		Count        int
		Written      int
		Names        []string
		Prefixes     []string
		Applications struct {
			Constant []int
			Unknown  [][2]int
		}
	}
	if err := json.Unmarshal(member(t, resources, "otherBoxes"), &others); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(others.Count, others.Written, others.Names, others.Prefixes, others.Applications.Constant, len(others.Applications.Unknown)); got !=
		"4 0 [6b0000000000000001 6b3132333435363738 6e] [] [1234] 3" {
		t.Error(got)
	}
	// One use for a box of its own makes the descriptor storage again.
	want(t, "E_SCHEMA", "\"k\")\nvar pool", build("mine.Set(1, 1)\n_ = vault.Other(x).Must(1)\n_ = vault.Must(1)\n_ = pool.Other(x).Exists()"), 0)
	want(t, "E_SCHEMA", "\"k\")\nvar pool", build(""), 0)
	want(t, "E_SCHEMA", "Box[bool]", build("_ = vault.Other(x).Must(1)\n_ = pool.Exists()"), 0)
	if s := string(mustBuild(t, head+route+tail).Files["manifest.json"]); strings.Contains(s, `"access"`) {
		t.Error("nothing to say about", s)
	}
}

// Only an ID that the source fixes is certainly that of another application.
// Every other box can be one of this application that the interface leaves out.
func TestOtherBoxPartial(t *testing.T) {
	const vars = "//tealgo:app\npackage p\nconst vault uint64 = 1234\nconst nobody uint64 = 0\nvar rows = BoxMap[uint64, uint64](\"r\")\nvar gone = BoxMap[uint64, bool](\"g\")\nvar total = Global[uint64](\"total\")\n"
	for body, want := range map[string]string{
		"OtherBoxPut(app.ID, \"hidden\", \"X\")":                                                   `["box"]`,
		"OtherBoxPut(x, \"hidden\", \"X\")":                                                        `["box"]`,
		"_, _ = avm.OtherBoxGet(x, \"hidden\")":                                                    `["box"]`,
		"_, _ = OtherBoxLen(nobody, \"hidden\")":                                                   `["box"]`,
		"id := vault\nOtherBoxResize(id, \"hidden\", 9)":                                           `["box"]`,
		"OtherBoxPut(vault, \"away\", \"X\")":                                                      `[]`,
		"_ = OtherBoxDelete((1234), \"away\")":                                                     `[]`,
		"gone.Other(app.ID).Set(1, true)":                                                          `["box"]`,
		"_ = gone.Other(x).Must(1)":                                                                `["box"]`,
		"_ = gone.Other(vault).Must(1)":                                                            `[]`,
		"_ = gone.Other(vault).Must(1)\ngone.Other(x).Set(1, true)\n_ = gone.Other(vault).Must(2)": `["box"]`,
		// The interface has this descriptor, whoever owns the box.
		"rows.Set(1, 2)\nrows.Other(x).Set(1, 2)\n_ = rows.Other(app.ID).Exists(1)": `[]`,
		// State is readable elsewhere, but only the application writes its own.
		"_, _ = OtherGlobal[uint64](x, \"hidden\")":                 `[]`,
		"_, _ = OtherGlobal[uint64](vault, \"hidden\")":             `[]`,
		"_, _ = OtherGlobal[uint64](app.ID, \"total\")":             `[]`,
		"_, _ = OtherGlobal[uint64](app.ID, \"hidden\")":            `["global"]`,
		"_, _ = OtherGlobal[uint64](0, \"hidden\")":                 `["global"]`,
		"_, _ = OtherLocal[uint64](app.ID, txn.Sender, \"hidden\")": `["local"]`,
		"_, _ = OtherLocal[uint64](x, txn.Sender, \"hidden\")":      `[]`,
		"AppParamSet(AppFamilyBoxAccess, true)":                     `[]`,
	} {
		a := mustBuild(t, vars+"//tealgo:method\nfunc Run(x uint64) {\n"+body+"\n}\n"+tail)
		if got := strings.TrimSpace(string(member(t, member(t, a.Files["manifest.json"], "arc56"), "partial"))); got != want {
			t.Errorf("%s: partial %s, want %s", body, got, want)
		}
	}
}

// The check of a type is one routine for all uses. Its rows in the map have the
// place of the first use, as docs/BUILD.md says.
func TestSharedCheckPlace(t *testing.T) {
	const left, right = "left.Other(app.ID).Must()", "right.Other(app.ID).Must()"
	places := func(body, params string) string {
		src := "//tealgo:app\npackage p\ntype Row struct { On bool }\nvar left = Box[Row](\"a\")\nvar right = Box[Row](\"b\")\n" +
			"//tealgo:method\nfunc Run(" + params + ") bool { return " + body + " }\n" + tail
		a, err := BuildWith("p.go", []byte(src), Options{Plain: true})
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			Instructions []struct {
				Start, End int
				Synthetic  string
			}
		}
		if err := json.Unmarshal(a.Files["approval.map.json"], &m); err != nil {
			t.Fatal(err)
		}
		var all []string
		for _, r := range m.Instructions {
			if at := src[r.Start:r.End]; r.Synthetic == "decode" && !slices.Contains(all, at) {
				all = append(all, at)
			}
		}
		return strings.Join(all, "|")
	}
	for _, tc := range [][3]string{
		{left + ".On && " + right + ".On", "", left},
		{right + ".On && " + left + ".On", "", right},
		{right + ".On", "", right},
		{right + ".On && row.On", "row Row", "package p"},
	} {
		if got := places(tc[0], tc[1]); got != tc[2] {
			t.Errorf("%s with (%s): place %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}
}

// The application is the first operand, then the key, the indices and the value.
func TestOtherBoxOrder(t *testing.T) {
	for _, body := range []string{
		"_ = rows.Other(x + 101).GetOr(y + 102, Row{Who: who, N: x + 103, On: on, Off: on})",
		"rows.Other(x + 101).Set(y + 102, Row{Who: who, N: x + 103, On: on, Off: on})",
		"rows.Other(x + 101).Part(y + 102).N = x + 103",
		"many.Other(x + 101).Part(y + 102)[x + 103].N = y + 104",
		"OtherBoxSplice(x + 101, Itob(y + 102), x + 103, y + 104, Itob(x + 105))",
	} {
		src := strings.Replace(otherBody("//tealgo:method", body), "var note", "var many = BoxMap[uint64, [300]Row](\"m\")\nvar note", 1)
		for _, plain := range []bool{false, true} {
			a, err := BuildWith("p.go", []byte(src), Options{Plain: plain})
			if err != nil {
				t.Fatal(err)
			}
			at := 0
			for n := 101; strings.Contains(body, fmt.Sprint(n)); n++ {
				next := strings.Index(string(a.Files["approval.teal"]), fmt.Sprintf("int %d\n", n))
				if next < at {
					t.Errorf("%s evaluates %d out of order", body, n)
				}
				at = next
			}
		}
	}
}

// Bounds count each reference and the bytes that a write leaves behind.
func TestOtherBoxBounds(t *testing.T) {
	for body, bounds := range map[string]string{
		"_ = rows.Other(5).Exists(1)\n_ = rows.Other(5).Must(1)":                                               "1 0",
		"_ = rows.Other(5).Exists(1)\n_ = rows.Other(6).Exists(1)":                                             "2 0",
		"_ = rows.Other(x).Exists(1)\n_ = rows.Other(x).Exists(1)":                                             "2 0",
		"_ = rows.Other(5).Exists(x)\n_ = rows.Other(5).Exists(y)":                                             "2 0",
		"for i := range 4 { rows.Other(x).Set(i, row) }":                                                       "4 164",
		"OtherBoxResize(5, \"b\", 100)\n_ = OtherBoxCreate(5, \"b\", 50)\nOtherBoxPut(5, \"b\", ZeroBytes(9))": "1 159",
	} {
		var others struct{ Count, Written int }
		a := mustBuild(t, otherBody("//tealgo:method", body))
		resources := member(t, member(t, a.Files["manifest.json"], "resources"), "approval")
		if err := json.Unmarshal(member(t, resources, "otherBoxes"), &others); err != nil || fmt.Sprint(others.Count, others.Written) != bounds {
			t.Errorf("%+v, want %s: %s", others, bounds, body)
		}
		if strings.Contains(string(resources), `"boxes"`) {
			t.Error("these are no boxes of its own:", body)
		}
	}
}
