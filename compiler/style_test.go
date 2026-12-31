package compiler

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/front"
)

// written applies the changes of one hint on style and adds the import that its
// repair names.
func written(text string, start int, f front.Finding) string {
	for _, e := range slices.Backward(f.Edits) {
		text = text[:e.Start-start] + e.Text + text[e.End-start:]
	}
	if _, name, ok := strings.Cut(f.Repair, ", and import "); ok {
		at := strings.Index(text, "\npackage ") + 1
		end := at + strings.Index(text[at:], "\n")
		text = text[:end] + "\n\nimport \"" + name + "\"" + text[end:]
	}
	return text
}

// Each hint on style names the line to write, and the changed source builds and
// has no such hint any more. The other forms get no hint.
func TestVetStyle(t *testing.T) {
	const (
		app = "//tealgo:app global=8,8\npackage s\nTOP\nvar count = Global[uint64](\"count\")\nvar rows = BoxMap[uint64, uint64](\"r\")\n" +
			"func note(n uint64) { Assert(n != 77) \nLog(Itob(n)) }\nfunc grow(n uint64) uint64 { count++\nreturn n }\n" +
			"//tealgo:create\nfunc C() {}\n//tealgo:clear\nfunc Z() bool { return true }\n//tealgo:method\nfunc M(a, b uint64, data bytes, p pay) {\nBODY\n}\n"
		sig = "//tealgo:lsig\npackage s\nTOP\n//tealgo:sign pay\nfunc Approve(n uint64) bool {\nBODY\nreturn txn.Fee <= 1000 && txn.CloseRemainderTo == Zero()\n}\n"
	)
	const mine = "const (\npays = 1\ncalls = 6\n)"
	for _, c := range []struct {
		name, frame, top, body string
		want                   []string // the rule and the repair
	}{
		{"number", app, "", "Assert(p.TypeEnum == 1)\nAssert(4 != Group(0).TypeEnum)\nAssert(txn.OnCompletion == 0)", []string{
			"named-number: write p.TypeEnum == tx.KindPayment, and import tealgo/tx", "named-number: write tx.KindAssetTransfer != Group(0).TypeEnum, and import tealgo/tx",
			"named-number: write txn.OnCompletion == tx.ActionNoOp, and import tealgo/tx"}},
		{"own constant", app, mine, "Assert(p.TypeEnum == pays && Group(0).TypeEnum != calls)", []string{
			"named-number: write p.TypeEnum == tx.KindPayment, and import tealgo/tx", "named-number: write Group(0).TypeEnum != tx.KindApplicationCall, and import tealgo/tx"}},
		{"case", app, mine, "switch Group(a).TypeEnum {\ncase pays, 6:\nnote(1)\ncase 9:\n}", []string{
			"named-number: write case tx.KindPayment, and import tealgo/tx", "named-number: write case tx.KindApplicationCall, and import tealgo/tx"}},
		{"imported", app, "import \"tealgo/tx\"\n", "Assert(p.TypeEnum == 1 && Group(0).TypeEnum == tx.KindPayment)", []string{"named-number: write p.TypeEnum == tx.KindPayment"}},
		{"other name", app, "import kinds \"tealgo/tx\"\n", "Assert(p.TypeEnum == 1 && txn.TypeEnum == kinds.KindApplicationCall)", []string{"named-number: write p.TypeEnum == kinds.KindPayment"}},
		{"no name", app, "const kind = Template[uint64](\"KIND\")", "Assert(p.TypeEnum != 0 && p.TypeEnum != 9 && p.TypeEnum == kind && p.TypeEnum == a && p.Amount == 1)", nil},
		{"rounds of a template", app, "const kind = Template[uint64](\"KIND\")\nconst more = kind - 1", "for i := range kind {\nnote(i)\n}\nfor range more {\nnote(a)\n}", nil},
		{"name taken", app, "func both(tx uint64) uint64 { return tx + 1 }", "Assert(p.TypeEnum == 1 && both(1) == 2)", nil},
		{"own field", app, "type Row struct{ TypeEnum uint64 }", "r := Row{TypeEnum: a}\nAssert(r.TypeEnum == 1)", nil},

		{"itself", app, "", "Assert(Group(txn.GroupIndex).Fee == 5)\nLog(Group((txn.GroupIndex)).Note)", []string{"shorter-form: write txn.Fee", "shorter-form: write txn.Note"}},
		{"another", app, "", "Assert(Group(txn.GroupIndex-1).Fee == 5 && Group(p.GroupIndex).Fee == 5)", nil},
		{"Len", app, "", "Assert(Len(data) > 5 && avm.Len(data+data) < 9)", []string{"shorter-form: write len(data)", "shorter-form: write len(data+data)"}},
		{"own Len", app, "func len(b bytes) uint64 { return 1 }", "Assert(Len(data) > 5)", nil},
		{"assign", app, "", "a = a + b*2\ncount = count - (b + 1)\nrows[a] = rows[a] * b\nb = b + 1\ncount = count - 1\ndata = data + \"x\"\nnote(a + b + len(data))", []string{
			"shorter-form: write a += b*2", "shorter-form: write count -= b + 1", "shorter-form: write rows[a] *= b", "shorter-form: write b++", "shorter-form: write count--", "shorter-form: write data += \"x\""}},
		{"no assign", app, "", "a = b + a\na = a - b - 1\ncount = count + grow(b)\nrows[grow(a)] = rows[grow(a)] + 1\nrows[a] = rows[b] + 1\nnote(a)", nil},
		{"local assign", app, "", "a = a + grow(b)\nnote(a)", []string{"shorter-form: write a += grow(b)"}},
		{"step", app, "", "for a = a + 1; a < 9; a += 2 {\nnote(a)\n}", nil},
		{"exists", app, "", "_, ok := rows[a+1]\nAssert(!ok)\n_, set := count.Get()\nAssert(set)", []string{"shorter-form: write ok := rows.Exists(a+1)", "shorter-form: write set := count.Exists()"}},
		{"exists in if", app, "", "if _, ok := rows[a]; !ok && b > 3 {\nnote(1)\n}\nif _, ok := rows[b]; ok {\nAssert(ok)\n}", []string{
			"shorter-form: write if !rows.Exists(a) && b > 3", "shorter-form: write ok := rows.Exists(b)"}},
		{"exists behind a call", app, "", "if _, ok := rows[a]; grow(b) > 3 && ok {\nnote(1)\n}", []string{"shorter-form: write ok := rows.Exists(a)"}},
		{"value used", app, "", "v, ok := rows[a]\nAssert(ok && v > 1)", nil},
		{"range", app, "const most = 9", "for i := 0; i < 5; i++ {\nnote(i)\n}\nfor i := uint64(0); i < most; i++ {\nnote(1)\nnote(a)\n}", []string{
			"shorter-form: write for i := range 5", "shorter-form: write for range most"}},
		{"no range", app, "", "for i := 0; i < a; i++ {\nnote(i)\n}\nfor i := 1; i < 5; i++ {\nnote(i)\n}", nil},

		{"loop", app, "", "for i := range 2 {\nnote([2]uint64{a, 7}[i])\n}\nfor _, x := range [2]uint64{a, b} {\nnote(x)\n}\nfor i := range 3 {\nnote(i)\n}\nfor range 2 {\na += b\n}\nnote(a)", []string{
			"short-loop: write note(a); note(7)", "short-loop: write note(a); note(b)", "short-loop: write note(0); note(1); note(2)", "short-loop: write a += b; a += b"}},
		{"loop over a field", app, "type Row struct{ A uint64 }", "r := Row{A: a}\nfor range 2 {\nr.A += b\n}\nnote(r.A)", nil},
		{"no short loop", app, "", "for i := range 4 {\nnote(i)\n}\nfor i := range 2 {\nnote(i)\nnote(a)\n}\nfor _, x := range [2]uint64{grow(a), b} {\nnote(x)\n}\nfor i := range 2 {\nx := i\nnote(x)\n}\n" +
			"for i := range 2 {\nnote([2]uint64{i, b}[i])\n}\nfor _, x := range [2]uint64{a, b} {\na += x\n}\nfor _, x := range [2]uint64{count, b} {\ncount += x\n}\nfor i := range 2 {\nif a > i {\nbreak\n}\n}\nfor i := range 2 {\nnote([2]uint64{a, b}[1-i])\n}\n" +
			"for i := range 2 {\nAssert(i < 1 || a > i-1)\n}\nfor range a {\nnote(1)\n}\nfor range 2 {\nnote([2]uint64{a, 7}[b])\n}\nfor range 2 {\ncount += a\n}\nfor i := range 2 {\nLog(Itob(rows[i]))\n}\nfor i := range 2 {\nLog(\"a text\" + Itob(i))\n}\nfor range 2 {\nLog(data + data + data + data + data + data + data + data + data + data + data + data + data + data)\n}\nnote(a)", nil},

		{"sponsored", sig, "", "Assert(txn.RekeyTo == Zero(), \"rekey\")\nAssert(txn.Fee == 0, \"fee\")\nAssert(txn.GroupIndex > 0, \"first\")\nAssert(n > 0)", []string{
			"lsig-check: write lsig.SponsoredNoRekey() for the same, and import tealgo/lsig"}},
		{"a check between", sig, "", "Assert(txn.RekeyTo == Zero(), \"rekey\")\nAssert(txn.Fee == 0, \"fee\")\nAssert(n > 0)\nAssert(txn.GroupIndex > 0, \"first\")", []string{
			"lsig-check: write lsig.NoRekey() for the same, and import tealgo/lsig"}},
		{"closes", sig, "", "Assert(n > 1 && Zero() == txn.RekeyTo && n > 2, \"a\")\nAssert(txn.CloseRemainderTo == Zero() || txn.CloseRemainderTo == txn.Sender, \"b\")\nAssert((txn.AssetCloseTo == Zero()))", []string{
			"lsig-check: write lsig.NoRekey(); lsig.CloseOnlyTo(txn.Sender); lsig.NoAssetClose() for the same, and import tealgo/lsig"}},
		{"asset close", sig, "", "Assert(txn.RekeyTo == Zero())\nif n > 5 {\nAssert(txn.AssetCloseTo == txn.Sender || txn.AssetCloseTo == Zero())\n}", []string{
			"lsig-check: write lsig.NoRekey() for the same, and import tealgo/lsig", "lsig-check: write lsig.AssetCloseOnlyTo(txn.Sender) for the same, and import tealgo/lsig"}},
		{"no check", sig, "import \"tealgo/lsig\"\n", "lsig.NoRekey()\nAssert(txn.GroupIndex > 0)\nAssert(txn.CloseRemainderTo == txn.Sender || txn.AssetCloseTo == Zero())\nAssert(Group(0).RekeyTo == Zero() || txn.RekeyTo == Zero())\nAssert(Group(0).RekeyTo == Zero())", nil},
		{"no name", sig, "", "to := [2]address{txn.Sender, txn.Receiver}\nAssert(txn.CloseRemainderTo == Zero() || txn.CloseRemainderTo == to[n])\nAssert(txn.RekeyTo == Zero())", []string{"lsig-check: write lsig.NoRekey() for the same, and import tealgo/lsig"}},
		{"no place", sig, "", "Assert(txn.RekeyTo == Zero())\nAssert(txn.Fee == 0)", []string{"lsig-check: write lsig.NoRekey() for the same, and import tealgo/lsig"}},
		{"declared errors", sig, "var errKey = errors.New(\"key\")", "Assert(txn.RekeyTo == Zero(), errKey)", []string{"lsig-check: write lsig.NoRekey() for the same, and import tealgo/lsig"}},
		{"an application", app, "", "Assert(txn.RekeyTo == Zero())", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := strings.NewReplacer("TOP", c.top, "BODY", c.body).Replace(c.frame)
			o := Options{AVM: 13, Vet: true}
			if strings.Contains(c.top, "Template") {
				o.Templates = map[string]string{"KIND": "3"}
			}
			for {
				a, err := BuildWith("s.go", []byte(src), o)
				if err != nil {
					t.Fatal(err, "\n", src)
				}
				var got []string
				for _, f := range a.Style {
					got = append(got, f.ID+": "+f.Repair)
					b, err := BuildWith("s.go", []byte(written(src, 0, f)), o)
					if err != nil {
						t.Errorf("%v does not build: %v\n%s", f, err, written(src, 0, f))
						continue
					}
					for _, wrong := range worse(t, a, b, 0) {
						t.Errorf("%v: %s", f, wrong)
					}
				}
				if c.want != nil && !slices.Equal(got, c.want) || c.want == nil && len(got) > 0 {
					t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
				}
				if len(a.Style) == 0 || t.Failed() {
					return
				}
				// One repair after the other leaves no hint.
				src = written(src, 0, a.Style[0])
				c.want = c.want[1:]
				if c.name == "number" || c.name == "own constant" || c.name == "case" || c.name == "sponsored" || c.name == "closes" || c.name == "asset close" {
					for i := range c.want {
						c.want[i] = strings.TrimSuffix(strings.TrimSuffix(c.want[i], ", and import tealgo/tx"), ", and import tealgo/lsig")
					}
				}
			}
		})
	}
}

// The program that the hints on style were made for: an address for deposits
// with numbers of its own for the kinds and with checks that the library has.
func TestVetStyleDeposit(t *testing.T) {
	const src = `//tealgo:lsig
package deposit

const receiver = Template[TYPE]("RECEIVER")

const (
	pays  = 1
	xfers = 4
)

//tealgo:sign any
func Approve() bool {
	Assert(txn.RekeyTo == Zero(), "rekey")
	Assert(txn.Fee == 0, "fee")
	// The one who pays the fees comes first.
	Assert(txn.GroupIndex > 0, "first")
	Assert(txn.CloseRemainderTo == Zero() || BYTES(txn.CloseRemainderTo) == receiver, "close")
	Assert(txn.AssetCloseTo == Zero() || BYTES(txn.AssetCloseTo) == receiver, "asset close")
	if txn.TypeEnum == pays {
		return txn.Amount == 0
	}
	Assert(txn.TypeEnum == xfers, "type")
	return txn.AssetSender == Zero() && BYTES(txn.AssetReceiver) == receiver
}
`
	const kinds = `named-number: write txn.TypeEnum == tx.KindPayment, and import tealgo/tx
named-number: write txn.TypeEnum == tx.KindAssetTransfer, and import tealgo/tx
`
	for _, c := range []struct{ kind, call, value, want string }{
		{"bytes", "AddressBytes", "0x" + strings.Repeat("07", 32), `constant-type: write const receiver = Template[address]("RECEIVER"), and use it without AddressBytes or AsAddress
lsig-check: write lsig.SponsoredNoRekey() for the same, and import tealgo/lsig
` + kinds},
		{"address", "", known, "lsig-check: write lsig.SponsoredNoRekey(); lsig.CloseOnlyTo(receiver); lsig.AssetCloseOnlyTo(receiver) for the same, and import tealgo/lsig\n" + kinds},
	} {
		found, err := Vet("deposit.go", []byte(strings.NewReplacer("TYPE", c.kind, "BYTES", c.call).Replace(src)), Options{Templates: map[string]string{"RECEIVER": c.value}})
		got := ""
		for _, f := range found {
			got += f.ID + ": " + f.Repair + "\n"
		}
		if err != nil || got != c.want {
			t.Errorf("%v, got\n%s\nwant\n%s", err, got, c.want)
		}
	}
}

// Hints on style come after all others, never fail a build or a test that asks
// for no finding, and an exception accepts them.
func TestVetStyleApart(t *testing.T) {
	const src = "//tealgo:app\npackage s\nvar owner = Global[address](\"o\")\n//tealgo:create\nfunc C() {}\nALLOW//tealgo:method\nfunc M(b bytes, to address) { Assert(Len(b) > 3)\nowner = to }\n//tealgo:clear\nfunc Z() bool { return true }\n"
	found, err := Vet("s.go", []byte(strings.Replace(src, "ALLOW", "", 1)), Options{})
	if err != nil || len(found) != 2 || found[0].ID != "open-write" || found[0].Style || found[1].ID != "shorter-form" || !found[1].Style || !found[1].Hint || found[1].Level() != "hint" {
		t.Fatal(found, err)
	}
	if text := found[1].String(); text != "s.go:7:38: hint: shorter-form: Go has len for this. Repair: write len(b)" {
		t.Error(text)
	}
	a, err := BuildWith("s.go", []byte(strings.Replace(src, "ALLOW", "", 1)), Options{Vet: true})
	if err != nil || fmt.Sprint(a.Vet) != fmt.Sprint(found[:1]) || fmt.Sprint(a.Style) != fmt.Sprint(found[1:]) {
		t.Fatal(a.Vet, a.Style, err)
	}
	found, err = Vet("s.go", []byte(strings.Replace(src, "ALLOW", "//tealgo:allow shorter-form \"as in the paper\"\n", 1)), Options{})
	if err != nil || len(found) != 1 || found[0].Style {
		t.Error(found, err)
	}
	found, err = Vet("s.go", []byte(strings.NewReplacer("ALLOW", "//tealgo:allow shorter-form \"as in the paper\"\n", "Len(b)", "len(b)").Replace(src)), Options{})
	if err != nil || len(found) != 2 || found[1].ID != "unused-allow" {
		t.Error(found, err)
	}
}

// The hints speak about the packages of the module, but not about the library
// and not about a copy of a package from elsewhere.
func TestVetStylePackages(t *testing.T) {
	const own = "//tealgo:package\npackage own\n\nfunc Size(b bytes) uint64 { return Len(b) }\n"
	src := []byte("//tealgo:app\npackage s\nimport (\"example.com/m/own\"; \"tealgo/guard\")\n//tealgo:create\nfunc C() {}\n//tealgo:method\nfunc M(b bytes) uint64 { guard.NoRekey(txn)\nreturn own.Size(b) }\n//tealgo:clear\nfunc Z() bool { return true }\n")
	a, err := BuildWith("s.go", src, Options{Module: module("own/own.go", own), Vet: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Style) != 1 || a.Style[0].File != "own/own.go" || a.Style[0].Line != 4 || a.App.Source(a.Style[0].Edits[0].Start).Package != "example.com/m/own" {
		t.Fatal(a.Style)
	}
}

// The advice on checks of tealgo/lsig keeps every other condition, its message
// and the order.
func TestVetStyleKeeps(t *testing.T) {
	const src = "//tealgo:lsig\npackage s\nimport \"tealgo/lsig\"\n//tealgo:sign pay\nfunc Approve(n uint64) bool {\nBODY\nlsig.NoClose()\nreturn txn.Fee < 1000\n}\n"
	for body, want := range map[string]string{
		"Assert(n > 1 && txn.RekeyTo == Zero() && n < 9 && n != 5, \"a\")":                                               "Assert(n > 1, \"a\")\nlsig.NoRekey()\nAssert(n < 9 && n != 5, \"a\")",
		"Assert(txn.RekeyTo == Zero())\nAssert(txn.Fee == 0)":                                                            "lsig.NoRekey()\nAssert(txn.Fee == 0)",
		"Assert(txn.GroupIndex > 0 && n > 3)\nAssert(txn.Fee == 0 && txn.RekeyTo == Zero())":                             "Assert(txn.GroupIndex > 0 && n > 3)\nAssert(txn.Fee == 0)\nlsig.NoRekey()",
		"Assert(n > 3 && txn.GroupIndex > 0)\nAssert(txn.Fee == 0 && txn.RekeyTo == Zero() && n < 9)":                    "Assert(n > 3)\nlsig.SponsoredNoRekey()\nAssert(n < 9)",
		"Assert(txn.Fee == 0)\nAssert(txn.RekeyTo == Zero())\nAssert(txn.GroupIndex > 0)\nAssert(txn.RekeyTo == Zero())": "lsig.SponsoredNoRekey()\n\n\nlsig.NoRekey()",
	} {
		text := strings.Replace(src, "BODY", body, 1)
		a, err := BuildWith("s.go", []byte(text), Options{Vet: true})
		if err != nil || len(a.Style) != 1 {
			t.Error(body, a, err)
			continue
		}
		if got := written(text, 0, a.Style[0]); got != strings.Replace(src, "BODY", want, 1) {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	}
}

// No hint names what another file of the package calls something else.
func TestVetStyleFiles(t *testing.T) {
	const head = "//tealgo:package\npackage own\n\n"
	for other, want := range map[string]int{"const one = 1": 2, "func len(b bytes) uint64 { return 1 }": 1, "func tx(n uint64) uint64 { return n }": 1} {
		m := module("own/a.go", head+"func Size(b bytes) uint64 {\nAssert(Group(0).TypeEnum == 1)\nreturn Len(b) }\n", "own/b.go", head+other+"\n")
		a, err := BuildWith("s.go", []byte("//tealgo:app\npackage s\nimport \"example.com/m/own\"\n//tealgo:create\nfunc C() {}\n//tealgo:method\nfunc M(b bytes) uint64 { return own.Size(b) }\n//tealgo:clear\nfunc Z() bool { return true }\n"), Options{Module: m, Vet: true})
		if err != nil || len(a.Style) != want {
			t.Errorf("%s: %v, %v", other, a, err)
		}
	}
}

// Nobody edits the copy of a package from another repository.
func TestVetStyleCopies(t *testing.T) {
	c := front.Copy{Module: "x.dev/one", Version: "v1.2.3", Package: "."}
	m := module("_tealgo/x.dev/one/one.go", "//tealgo:package\npackage one\n\nfunc Size(b bytes) uint64 { return Len(b) }\n")
	files, err := c.Files(m.Files)
	if err != nil {
		t.Fatal(err)
	}
	c.Digest = front.Digest(files)
	record(m, []front.Copy{{Module: "x.dev/one", Version: "v1.2.3", Digest: "h1:zip"}, c})
	a, err := BuildWith("s.go", []byte("//tealgo:app\npackage s\nimport \"x.dev/one\"\n//tealgo:create\nfunc C() {}\n//tealgo:method\nfunc M(b bytes) uint64 { return one.Size(b) }\n//tealgo:clear\nfunc Z() bool { return true }\n"), Options{Module: m, Vet: true})
	if err != nil || len(a.Style) != 0 {
		t.Error(a, err)
	}
}

// worse compares two builds of one contract. The second can have more bytes, if
// that is known.
func worse(t *testing.T, a, b *Artifact, more int) (list []string) {
	// The salt is only there for some addresses, and no form decides which.
	size := func(a *Artifact, program string) int {
		if code := a.code[program]; code[len(code)-1].Origin == "salt" {
			return a.Size[program] - 3
		}
		return a.Size[program]
	}
	for program := range a.Size {
		if x, y := size(a, program), size(b, program); y > x+more {
			list = append(list, fmt.Sprintf("%s has %d bytes instead of %d", program, y, x))
		}
	}
	x, y := seen(t, a), seen(t, b)
	for name, cost := range x.costs {
		if other, ok := y.costs[name]; !ok || other > cost {
			list = append(list, fmt.Sprintf("%s costs %v instead of %v", name, other, cost))
		}
	}
	if x.outside != y.outside || len(x.costs) != len(y.costs) {
		list = append(list, "another interface")
	}
	return list
}

type outlook struct {
	costs   map[string]int // -1 without a bound
	outside string         // what a client can see
}

func seen(t *testing.T, a *Artifact) outlook {
	t.Helper()
	type analysis struct{ Cost json.RawMessage }
	var m struct {
		Schema, Events, ExtraPages, Signs, Allow, Arguments, Transactions any

		Kind      string
		Resources json.RawMessage
		Routes    []struct {
			Signature    string
			Create, Call []string
			Resources    analysis
		}
	}
	if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	all := map[string]analysis{}
	if m.Kind == "signature" {
		var one analysis
		if err := json.Unmarshal(m.Resources, &one); err != nil {
			t.Fatal(err)
		}
		all["program"] = one
	} else if err := json.Unmarshal(m.Resources, &all); err != nil {
		t.Fatal(err)
	}
	for _, r := range m.Routes {
		all[fmt.Sprint(r.Signature, r.Create, r.Call)] = r.Resources
	}
	v := outlook{costs: map[string]int{}}
	for name, x := range all {
		n, err := strconv.Atoi(string(x.Cost))
		if err != nil {
			n = -1
		}
		v.costs[name] = n
	}
	v.outside = fmt.Sprint(m.Schema, m.Events, m.ExtraPages, m.Signs, m.Allow, m.Arguments, m.Transactions)
	if text := a.Files["contract.arc56.json"]; text != nil {
		var face map[string]any
		if err := json.Unmarshal(text, &face); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"source", "sourceInfo", "byteCode", "compilerInfo"} {
			delete(face, name)
		}
		v.outside += fmt.Sprint(face)
	}
	return v
}
