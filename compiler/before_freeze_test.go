package compiler

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/AlgoNode/tealgo/compiler/opt"
)

// Forms that were settled right before the language was frozen.

const ofZero = "Asset is zero, which would create an asset"

const assets = `
type Shop interface { Config(change acfg) }

//tealgo:method
func Destroy(id uint64) { itxn.Submit(itxn.AssetConfig{Asset: id, Fee: 0}) }
//tealgo:method
func Change(id uint64) {
	itxn.Submit(itxn.Payment{Receiver: txn.Sender, Amount: 1, Fee: 0},
		itxn.AssetConfig{Manager: txn.Sender, Asset: id, Reserve: Zero(), Freeze: Zero(), Clawback: Zero(), Fee: 0})
}
//tealgo:method
func Ask(id uint64) { Shop{ApplicationID: 9, Fee: 0}.Config(itxn.AssetConfig{Asset: id, Fee: 0}) }
//tealgo:method
func Sure(id uint64) { Assert(id != 0, "no asset"); itxn.Submit(itxn.AssetConfig{Asset: id, Fee: 0}) }
//tealgo:method
func Low(id uint64) { InnerBegin(acfg); InnerSet(ConfigAsset, id); InnerFee(0); InnerSubmit() }
`

// A literal that names an asset never creates one. The low-level form does what
// the ledger does.
func TestAssetOfZero(t *testing.T) {
	for _, o := range levels {
		a, err := BuildWith("c.go", []byte(app+assets+tail), o)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(a.Files["approval.map.json"]), ofZero); n == 0 {
			t.Error("the source map does not say what happened")
		}
		m := assembled(t, a)
		m.fields = map[string]any{"Sender": strings.Repeat("\x11", 32)}
		for _, name := range []string{"destroy", "change", "ask", "sure", "low"} {
			for _, id := range []uint64{0, 1, 77} {
				m.sent = nil
				_, ok := m.call(selectorOf(name+"(uint64)void"), bigEndian(id))
				if want := id != 0 || name == "low"; ok != want || len(m.sent) != map[bool]int{true: 1}[want] {
					t.Errorf("%s(%d) with %+v: %v %q", name, id, o, ok, m.sent)
				} else if want && !strings.Contains(m.sent[0], fmt.Sprintf("ConfigAsset=%d", id)) {
					t.Errorf("%s(%d) sent %q", name, id, m.sent)
				}
			}
		}
	}
	// A check of the source is enough.
	for _, o := range levels[:1] {
		body := func(check, how string) int {
			a, err := BuildWith("c.go", []byte(app+"//tealgo:method\nfunc Run(id uint64) { "+check+how+" }\n"+tail), o)
			if err != nil {
				t.Fatal(err)
			}
			return len(a.Files["approval.bin"])
		}
		const literal, raw = "itxn.Submit(itxn.AssetConfig{Asset: id, Fee: 0})", "InnerBegin(acfg); InnerSet(ConfigAsset, id); InnerFee(0); InnerSubmit()"
		if a, b := body("Assert(id != 0); ", literal), body("Assert(id != 0); ", raw); a != b {
			t.Errorf("%d bytes instead of %d", a, b)
		}
		if a, b := body("", literal), body("", raw); a != b+2 {
			t.Errorf("%d bytes instead of %d and 2", a, b)
		}
	}
}

const ofZeroApp = "ApplicationID is zero, which would create an application"

const applications = `
var next = Program("next.go")

type Shop interface {
	Update()
	Any(call appl)
}

//tealgo:method
func Values(id uint64) { itxn.Submit(itxn.ApplicationCall{ApplicationID: id, OnCompletion: 4, ApprovalProgram: "a", ClearStateProgram: "c", Fee: 0}) }
//tealgo:method
func Pages(id uint64) {
	itxn.Submit(itxn.Payment{Receiver: txn.Sender, Amount: 1, Fee: 0},
		itxn.ApplicationCall{ApprovalProgramPages: []bytes{"a", "b"}, OnCompletion: 4, Fee: 0, ApplicationID: id})
}
//tealgo:method
func Exit(id uint64) { itxn.Submit(itxn.ApplicationCall{OnCompletion: 4, ClearStateProgram: "c", ApplicationID: id, Fee: 0}) }
//tealgo:method
func ExitPages(id uint64) { itxn.Submit(itxn.ApplicationCall{OnCompletion: 4, ClearStateProgramPages: []bytes{"c"}, ApplicationID: id, Fee: 0}) }
//tealgo:method
func Embedded(id uint64) { itxn.Submit(itxn.ApplicationCall{ApplicationID: id, OnCompletion: 4, Program: next, Fee: 0}) }
//tealgo:method
func Typed(id uint64) { Shop{ApplicationID: id, OnCompletion: 4, ApprovalProgram: "a", ClearStateProgram: "c", Fee: 0}.Update() }
//tealgo:method
func TypedEmbedded(id uint64) { Shop{Program: next, OnCompletion: 4, Fee: 0, ApplicationID: id}.Update() }
//tealgo:method
func Argument(id uint64) { Shop{ApplicationID: 9, Fee: 0}.Any(itxn.ApplicationCall{ApplicationID: id, OnCompletion: 4, Program: next, Fee: 0}) }
//tealgo:method
func Action(id uint64) { itxn.Submit(itxn.ApplicationCall{ApplicationID: id, OnCompletion: id & 4, ApprovalProgram: "a", ClearStateProgram: "c", Fee: 0}) }
//tealgo:method
func Sure(id uint64) { Assert(id != 0, "none"); itxn.Submit(itxn.ApplicationCall{ApplicationID: id, OnCompletion: 4, Program: next, Fee: 0}) }

//tealgo:method
func Plain(id uint64) { itxn.Submit(itxn.ApplicationCall{ApplicationID: id, Fee: 0}) }
//tealgo:method
func PlainTyped(id uint64) { Shop{ApplicationID: id, Fee: 0}.Update() }
//tealgo:method
func Low(id uint64) { InnerBegin(appl); InnerSet(ApplicationID, id); InnerSet(OnCompletion, 4); InnerSet(ApprovalProgram, "a"); InnerFee(0); InnerSubmit() }
`

// The same for an application, in every form that has programs. Without them the
// ledger refuses the zero, see the test in tealtest, and nothing is added.
func TestApplicationOfZero(t *testing.T) {
	files := module("next.go", app+"//tealgo:method call UpdateApplication\nfunc Update() {}\n"+tail)
	for _, o := range levels {
		o.Module = files
		a, err := BuildWith("c.go", []byte(app+applications+tail), o)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(a.Files["approval.map.json"]), ofZeroApp); n == 0 {
			t.Error("the source map does not say what happened")
		}
		m := assembled(t, a)
		m.fields = map[string]any{"Sender": strings.Repeat("\x11", 32)}
		free := map[string]bool{"plain": true, "plainTyped": true, "low": true}
		for _, name := range []string{"values", "pages", "exit", "exitPages", "embedded", "typed", "typedEmbedded", "argument", "action", "sure", "plain", "plainTyped", "low"} {
			for _, id := range []uint64{0, 1, 77} {
				m.sent = nil
				_, ok := m.call(selectorOf(name+"(uint64)void"), bigEndian(id))
				if want := id != 0 || free[name]; ok != want || len(m.sent) != map[bool]int{true: 1}[want] {
					t.Errorf("%s(%d) with %+v: %v %q", name, id, o, ok, m.sent)
				} else if want && !strings.Contains(m.sent[0], fmt.Sprintf("ApplicationID=%d ", id)) {
					t.Errorf("%s(%d) sent %q", name, id, m.sent)
				}
			}
		}
	}
	for _, o := range levels {
		size := func(body string) int {
			a, err := BuildWith("c.go", []byte(app+"type Shop interface { Update() }\nconst known = 7\n//tealgo:method\nfunc Run(id uint64) { _ = id; "+body+" }\n"+tail), o)
			if err != nil {
				t.Fatal(err)
			}
			return len(a.Files["approval.bin"])
		}
		steps := func(id, more string) string {
			return "InnerBegin(appl); InnerSet(ApplicationID, " + id + "); " + more + "InnerFee(0); InnerSubmit()"
		}
		const programs = `InnerSet(OnCompletion, 4); InnerSet(ApprovalProgram, "a"); InnerSet(ClearStateProgram, "c"); `
		literal := func(id string) string {
			return "itxn.Submit(itxn.ApplicationCall{ApplicationID: " + id + `, OnCompletion: 4, ApprovalProgram: "a", ClearStateProgram: "c", Fee: 0})`
		}
		for _, c := range []struct {
			literal, steps string
			more           int
		}{
			{literal("id"), steps("id", programs), 2 + map[bool]int{true: 3}[o.Plain]},
			{literal("9"), steps("9", programs), 0}, {literal("known"), steps("known", programs), 0}, {literal("known + 1"), steps("known + 1", programs), 0},
			{"itxn.Submit(itxn.ApplicationCall{ApplicationID: id, Fee: 0})", steps("id", ""), 0},
			{"itxn.Submit(itxn.ApplicationCall{ApplicationID: 0, Fee: 0})", steps("0", ""), 0},
			{"Shop{ApplicationID: id, Fee: 0}.Update()", "InnerBegin(appl); InnerSet(ApplicationID, id); InnerFee(0); InnerAppend(ApplicationArgs, Selector(\"update()void\")); InnerSubmit()", 0},
		} {
			if a, b := size(c.literal), size(c.steps); a != b+c.more {
				t.Errorf("%s with %+v: %d bytes instead of %d and %d", c.literal, o, a, b, c.more)
			}
		}
		if !o.Plain {
			if a, b := size("Assert(id != 0); "+literal("id")), size("Assert(id != 0); "+steps("id", programs)); a != b {
				t.Errorf("%d bytes instead of %d", a, b)
			}
		}
	}

	// Constants are decided by the build.
	const zero, update = "is zero, which would create an application. Leave the field out to create one", " for an existing application is an update, which needs OnCompletion: 4"
	for fields, reason := range map[string]string{
		`ApplicationID: 0, OnCompletion: 4, ApprovalProgram: "a"`:                      zero,
		`ApplicationID: 3 - 3, OnCompletion: 4, ClearStateProgram: "a"`:                zero,
		`ApplicationID: none, OnCompletion: 4, ApprovalProgramPages: []bytes{"a"}`:     zero,
		`ClearStateProgramPages: []bytes{"a"}, OnCompletion: 4, ApplicationID: (none)`: zero,
		`ApplicationID: 0, OnCompletion: 4, Program: next`:                             zero,
		`ApplicationID: id, Program: next`:                                             "a Program" + update,
		`ApplicationID: id, ApprovalProgram: "a", ClearStateProgram: "a"`:              "ApprovalProgram" + update,
		`ApplicationID: id, OnCompletion: 0, ClearStateProgram: "a"`:                   "ClearStateProgram" + update,
		`OnCompletion: 5, ApprovalProgramPages: []bytes{"a"}, ApplicationID: id`:       "ApprovalProgramPages" + update,
		`ApplicationID: 9, ClearStateProgramPages: []bytes{"a"}, OnCompletion: 2 + 3`:  "ClearStateProgramPages" + update,
		`ApplicationID: 9, ClearStateProgramPages: []bytes{"a"}, OnCompletion: none`:   "ClearStateProgramPages" + update,
		`ApplicationID: 9, ClearStateProgramPages: []bytes{"a"}, OnCompletion: 2 + 2`:  "",
		`ApplicationID: 9, ApprovalProgram: "a", OnCompletion: change`:                 "",
		`ApplicationID: 9, ApprovalProgram: "a", OnCompletion: id`:                     "",
		`ApprovalProgram: "a", ClearStateProgram: "a", OnCompletion: 5`:                "",
		`ApplicationID: 0`:                   "",
		`ApplicationID: id, OnCompletion: 5`: "",
	} {
		for _, call := range []string{"itxn.Submit(itxn.ApplicationCall{%s, Fee: 0})", "Shop{%s, Fee: 0}.Update()"} {
			src := app + "var next = Program(\"next.go\")\ntype Shop interface { Update() }\nconst none = 0\nconst change uint64 = 4\n//tealgo:method\nfunc Run(id uint64) { _ = id; " + fmt.Sprintf(call, fields) + " }\n" + tail
			_, err := BuildWith("c.go", []byte(src), Options{Module: files})
			if (err == nil) != (reason == "") || err != nil && !strings.Contains(err.Error(), "E_INNER: ") || err != nil && !strings.Contains(err.Error(), reason) {
				t.Errorf("%s: %v", fmt.Sprintf(call, fields), err)
			}
		}
	}
}

// The proof finds an optimizer that loses the check.
func TestAssetOfZeroProof(t *testing.T) {
	defer func() { optimize = opt.Program }()
	for message, literal := range map[string]string{ofZero: "itxn.AssetConfig{Asset: id, Fee: 0}",
		ofZeroApp: "itxn.ApplicationCall{ApplicationID: id, OnCompletion: 4, ApprovalProgram: \"a\", ClearStateProgram: \"c\", Fee: 0}"} {
		lost := 0
		optimize = func(entry *ir.Func, l opt.Lookup) ([]avm.Ins, *ir.Func, ir.Fixed, error) {
			code, of, fixed, err := opt.Program(entry, l)
			for i := range code {
				if code[i].Op == "assert" && code[i].Message == message {
					code[i] = avm.Ins{Op: "pop", Span: code[i].Span}
					lost++
				}
			}
			return code, of, fixed, err
		}
		src := app + "//tealgo:method\nfunc Run(id uint64) { itxn.Submit(" + literal + ") }\n" + tail
		for _, version := range avm.Versions {
			if _, err := BuildWith("c.go", []byte(src), Options{AVM: version}); err == nil || !strings.Contains(err.Error(), "E_VERIFY") {
				t.Error(err)
			}
		}
		if lost != 2 {
			t.Fatal("nothing was planted", message, lost)
		}
	}
}

// A constant in front of what tells its type is the same as behind it.
func TestConstantInFront(t *testing.T) {
	const top = `
type Kind uint8
func pick[T any](first bool, a, b T) T { if first { return a }; return b }
func third[T uint64 | uint8 | Kind | uint128](a, b, c T) T { return a - b + c }
`
	calls := [][2]string{ // each with the constant in front and with a type of its own
		{"min(1+2, small)", "min(uint8(3), small)"}, {"max(1+2, small)", "max(uint8(3), small)"}, {"min((1+2), 9, 2*2, small, 1+1)", "min(uint8(3), 9, 4, small, 2)"},
		{"min(few+1, 9, small)", "min(uint8(5), 9, small)"}, {"max(1<<100, wide)", "max(uint128(1<<100), wide)"}, {"min(1<<100 - 1, few, wide)", "min(uint128(1<<100-1), few, wide)"},
		{"min(1+2, 7, n)", "min(uint64(3), 7, n)"}, {"min(1+2, n)", "min(3, n)"}, {"min(1+2, 4)", "min(3, 4)"}, {"max(2*few, kind)", "max(Kind(8), kind)"},
		{"min(1+2, pick(n > 3 && small > 2, small, 5))", "min(uint8(3), pick(n > 3 && small > 2, small, 5))"},
		{"pick(small > 3, 1+2, small)", "pick(small > 3, uint8(3), small)"}, {"pick(n > 3 && small > 2, 1<<100+1, wide)", "pick(n > 3 && small > 2, uint128(1<<100+1), wide)"},
		{"pick(small > 3, 1+2, 4)", "pick(small > 3, uint64(3), 4)"}, {"pick(true, few-1, kind)", "pick(true, Kind(3), kind)"}, {"third(200, 100+1, small)", "third(uint8(200), 101, small)"},
		{"third(100+100, 1, small)", "third(uint8(200), 1, small)"}, {"third(3*3, 2*2, 1)", "third(uint64(9), 4, 1)"}, {"third(1<<70, 1+1, wide)", "third(uint128(1<<70), 2, wide)"},
	}
	for _, o := range levels {
		for _, c := range calls {
			var results [2][]string
			for i, call := range c {
				src := app + "const few = 4\n" + top + "//tealgo:method\nfunc Run(small uint8, wide uint128, n uint64, kind Kind) { v := " + call + "; Log(Encode(v)) }\n" + tail
				a, err := BuildWith("c.go", []byte(src), o)
				if err != nil {
					t.Fatalf("%s: %v", call, err)
				}
				for _, args := range [][4]string{{"\x01", strings.Repeat("\x00", 15) + "\x02", bigEndian(2), "\x02"}, {"\x09", "\xff" + strings.Repeat("\x00", 15), bigEndian(8), "\xf0"},
					{"\x03", "\x00\x00\x00\x10" + strings.Repeat("\x00", 12), bigEndian(3), "\x08"}} {
					logs, ok := assembled(t, a).call(selectorOf("run(uint8,uint128,uint64,uint8)void"), args[0], args[1], args[2], args[3])
					results[i] = append(results[i], fmt.Sprint(ok, " ", hex.EncodeToString([]byte(strings.Join(logs, " ")))))
				}
			}
			if !slices.Equal(results[0], results[1]) {
				t.Errorf("%s: %v\n%s: %v", c[0], results[0], c[1], results[1])
			}
		}
	}
	for _, c := range [][2]string{
		{"200+100", "min(200+100, small)"}, {"1<<9", "pick(true, 1<<9, small)"}, {"1<<64", "min(1<<64, 2)"}, {"1<<64", "pick(true, 1<<64, 3)"}, {"1+2", "min(1+2, big)"},
		{"1+2", "pick(true, 1+2, big)"}, {"1+2", "min(1+2, cents)"}, {"1+2", "pick(true, 1+2, data)"},
	} {
		src := head + strings.Split(top, "func third")[0] + "//tealgo:method\nfunc Run(small uint8, data bytes, cents ufixed64x2) { big := Big(small); _, _, _ = big, data, cents; _ = " + c[1] + " }\n" + tail
		want(t, "E_TYPE", c[0], src, strings.Index(src, c[1]))
	}
}

// An operand of more than 64 bytes ends the call earlier on AVM 13. The logs
// that AVM 14 writes until it fails are missing there.
func TestWideOperandFailsEarlier(t *testing.T) {
	const src = `//tealgo:app
package c

var ErrWide = errors.Logged("Wide", "more than 32 bytes")

//tealgo:method
func Run(raw bytes) uint64 {
	next := BigBytes(raw) + Big(uint64(1))
	Log("x")
	Assert(len(raw) <= 32, ErrWide)
	return Narrow[uint64](next)
}

//tealgo:clear
func Clear() bool { return true }
`
	for _, o := range levels {
		a, err := BuildWith("c.go", []byte(src), o)
		if err != nil {
			t.Fatal(err)
		}
		for n, want := range map[int][]string{1: {"x", "\x15\x1f\x7c\x75" + bigEndian(1)}, 33: {"x", "ERR:Wide"}, 64: {"x", "ERR:Wide"}, 65: {"x", "ERR:Wide"}, 90: {"x", "ERR:Wide"}} {
			if o.AVM == 13 && n > 64 {
				want = nil
			}
			m := assembled(t, a)
			_, ok := m.call(selectorOf("run(byte[])uint64"), string([]byte{0, byte(n)})+strings.Repeat("\x00", n))
			if ok != (n == 1) || !slices.Equal(m.logs, want) {
				t.Errorf("%d bytes with %+v: %v %q", n, o, ok, m.logs)
			}
		}
	}
}

// Methods and events have one rule for their names.
func TestNamesForClients(t *testing.T) {
	for name, ok := range map[string]bool{"_Swapped": true, "__a1_": true, "Swapped": true, "s": true, "_": false, "__": false, "_1": false, "__9": false} {
		sources := []string{app + "//tealgo:method name=" + name + "\nfunc Run() {}\n" + tail, app + "//tealgo:method\nfunc Run() { Log(Selector(\"" + name + "()void\")) }\n" + tail}
		if name != "_" {
			sources = append(sources, app+"type "+name+" struct { A uint64 }\n//tealgo:method\nfunc Run() { Emit("+name+"{1}) }\n"+tail)
		}
		for i, src := range sources {
			a, err := Build("c.go", []byte(src))
			if ok != (err == nil) || err != nil && !strings.Contains(err.Error(), []string{"E_DIRECTIVE", "E_ABI", "E_ABI"}[i]) {
				t.Errorf("%s in %s: %v", name, src, err)
			}
			if err == nil && i == 2 && !strings.Contains(string(a.Files["contract.arc56.json"]), `"name":"`+name+`"`) {
				t.Errorf("no event %s in the interface", name)
			}
		}
	}
}

// A type parameter keeps the spelling that it was given. That decides which form a
// slice has, and nothing that a function calculates from it.
func TestSpellingInGenerics(t *testing.T) {
	const top = `
type Row struct { A [4]uint8 }
func size[U any](y U) uint64 { return len(Encode(y)) }
func all[T uint8 | uint16](x [4]T, first T) bytes {
	y, n, last := x[1:], uint64(0), x[3]
	for i, c := range x[:] {
		if c == first || c > last { n += i + 1 }
	}
	same := Encode(x[:2]) == Encode(x[2:])
	return Encode(y) + Itob(len(x[:])) + Itob(n) + Itob(size(y)) + Itob(uint64(y[1])) + Encode(x) + Encode(same) + Encode(min(first, y[0]))
}
func id[T any](x T) T { return x }
func pick[T any](on bool, a, b T) T { if on { return a }; return b }
`
	build := func(o Options, body string) (*Artifact, error) {
		return BuildWith("c.go", []byte(app+top+"//tealgo:method\nfunc Run(a [4]byte, b [4]uint8, c byte, d uint8) { "+body+" }\n"+tail), o)
	}
	for _, o := range levels {
		var got []string
		for _, body := range []string{"_, _ = b, d; Log(all(a, c))", "_, _ = a, c; Log(all(b, d))", "_, _ = b, d; Log(id(a)[:])", "_, _ = a, c; Log(Encode(id(b)[:]))"} {
			a, err := build(o, body)
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range []string{"\x01\x02\x01\x02", "\xff\x00\x07\x05"} {
				logs, ok := assembled(t, a).call(selectorOf("run(byte[4],uint8[4],byte,uint8)void"), x, x, "\x01", "\x01")
				if !ok || len(logs) != 1 {
					t.Fatal(logs, ok)
				}
				got = append(got, logs[0])
			}
		}
		if got[0] != got[2] || got[1] != got[3] || got[4] != "\x01\x02\x01\x02" || got[6] != "\x00\x04"+got[4] {
			t.Errorf("%q", got)
		}
	}
	// The first argument that tells the type also tells its spelling.
	for body, reason := range map[string]string{
		"_, _ = c, d; Log(pick(true, a, b)[:])": "", "_, _ = c, d; Log(pick(true, b, a)[:])": "E_TYPE: want bytes, got []uint8",
		"_, _ = c, d; Log(pick[[4]byte](true, b, a)[:])": "",
	} {
		if _, err := build(levels[0], body); reason == "" && err != nil || reason != "" && (err == nil || !strings.Contains(err.Error(), reason)) {
			t.Errorf("%s: %v", body, err)
		}
	}
}

// Each planted error is noticed.
func TestSeededBeforeFreeze(t *testing.T) {
	for _, c := range []struct{ name, file, old, new, tests string }{
		{"asset of zero that is not checked", "inner.go", `b.assert(b.one("!=", ir.Bool, v, b.num(0)), zero)`, "_ = v", "AssetOfZero"},
		{"application of zero that is not checked", "inner.go", `b.existing(field, field, "application", kv.Value)`, "b.assignInner(field, kv.Value)", "ApplicationOfZero"},
		{"check for a call without programs", "inner.go", `"ApplicationID" && len(programsOf(lit)) > 0 {`, `"ApplicationID" {`, "ApplicationOfZero"},
		{"program that a literal forgets", "embed.go", `"ApprovalProgramPages", "ClearStateProgramPages"} {`, `"ApprovalProgramPages"} {`, "ApplicationOfZero"},
		{"programs next to another action", "inner.go", "known && action.Word != 4 {", "known && action.Word > 99 {", "ApplicationOfZero"},
		{"zero of the source that builds", "inner.go", "|| b.zeroOf(e) {", "{", "InnerLiterals2"},
		{"constant in front that is a uint64", "decls.go", "b.numeral(a) != nil || b.unsettled(a)", "b.numeral(a) != nil", "ConstantInFront"},
		{"argument in front that is a uint64", "generics.go", "b.numeral(a) != nil || b.unsettled(a)", "b.numeral(a) != nil", "ConstantInFront"},
		{"template that a package declares", "unit.go", `"Template": true,`, "", "NamesThatGiveWay"},
		{"event with a stricter name", "event.go", "!methodName(name)", "!wireName.MatchString(name)", "NamesForClients"},
	} {
		t.Run(c.name, func(t *testing.T) { planted(t, c.file, c.old, c.new, c.tests) })
	}
}
