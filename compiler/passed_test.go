package compiler

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// A private function takes a transaction of the group.

const sale = `//tealgo:app
package c

var total = Global[uint64]("t")
var token = Global[uint64]("a")

func check(tokens axfer, amount uint64) {
	Assert(tokens.AssetReceiver == app.Address, "receiver")
	Assert(tokens.XferAsset == token, "asset")
	Assert(tokens.AssetAmount >= amount, "amount")
	clean(tokens)
}

func clean(t txn) { Assert(t.RekeyTo == Zero(), "rekey") }

//tealgo:method
func Buy(fee pay, tokens axfer, amount uint64) {
	Assert(fee.Receiver == app.Address, "fee")
	check(tokens, amount)
	clean(fee)
	total += tokens.AssetAmount + fee.Amount
}

//tealgo:method
func Give(tokens axfer) {
	check(tokens, 5)
	total += tokens.AssetAmount
}
`

// byIndex is the same contract with functions that take a place.
var byIndex = strings.NewReplacer("tokens axfer, amount uint64) {\n\tAssert(tokens.AssetR", "place uint64, amount uint64) {\n\ttokens := Group(place)\n\tAssert(tokens.AssetR",
	"clean(tokens)\n}", "clean(place)\n}", "clean(t txn) { ", "clean(place uint64) { t := Group(place); ", "check(tokens, ", "check(txn.GroupIndex-1, ", "clean(fee)", "clean(txn.GroupIndex-2)").Replace(sale)

// The item: a transaction argument of a method goes to a helper, which costs no
// byte more than its place does.
func TestPassedTransaction(t *testing.T) {
	for _, o := range levels {
		var sizes []int
		for _, src := range []string{sale, byIndex} {
			a, err := BuildWith("c.go", []byte(src+tail), o)
			if err != nil {
				t.Fatal(err)
			}
			sizes = append(sizes, a.Size["approval"])
		}
		if t.Logf("AVM %d, plain %v: %d bytes, by index %d", o.AVM, o.Plain, sizes[0], sizes[1]); sizes[0] > sizes[1] {
			t.Error("the transaction costs more than its place")
		}
	}
}

// Where the caller writes Group(i) both ways are one program.
func TestPassedPairs(t *testing.T) {
	comparePairs(t, []pair{
		{"function", "func f(t txn, n uint64) uint64 { return t.Amount + n }", "h := Group(y)\nx = f(Group(x), f(h, 1)) + f((h), 2)",
			"func f(t uint64, n uint64) uint64 { return Group(t).Amount + n }", "h := y\nx = f(x, f(h, 1)) + f((h), 2)"},
		{"through two functions", "func f(t txn) address { return g(3, t) }\nfunc g(i uint64, t txn) address { return t.Accounts[i] }", "who = f(Group(next(x)))\nLog(AddressBytes(who))",
			"func f(t uint64) address { return g(3, t) }\nfunc g(i uint64, t uint64) address { return Group(t).Accounts[i] }", "who = f(next(x))\nLog(AddressBytes(who))"},
		{"method", "func (s State) paid(t txn) bool { return t.Amount == uint64(s) }", "on = s.paid(Group(1))", "func (s State) paid(t uint64) bool { return Group(t).Amount == uint64(s) }", "on = s.paid(1)"},
		{"method that changes its receiver", "func (s *State) add(t txn, n uint64) uint64 { *s = State(t.Amount + n); return n }", "x = s.add(Group(y), 3)", "func (s *State) add(t uint64, n uint64) uint64 { *s = State(Group(t).Amount + n); return n }", "x = s.add(y, 3)"},
		{"generic function", "func f[T any](t txn, a T) (T, uint64) { return a, t.Fee }", "on, x = f(Group(y), on)\nwho, y = f[address](Group(x), who)\nLog(AddressBytes(who))",
			"func f[T any](t uint64, a T) (T, uint64) { return a, Group(t).Fee }", "on, x = f(y, on)\nwho, y = f[address](x, who)\nLog(AddressBytes(who))"},
		{"loop", "func clean(t txn) { Assert(t.RekeyTo == Zero(), \"rekey\") }", "for i := range global.GroupSize { clean(Group(i)) }", "func clean(t uint64) { Assert(Group(t).RekeyTo == Zero(), \"rekey\") }", "for i := range global.GroupSize { clean(i) }"},
		{"txn itself", "func f(t txn, n uint64) uint64 { return t.Fee + n }", "x = f(txn, 1) + f(txn, y)", "func f(t txn, n uint64) uint64 { return t.Fee + n }", "x = f(Group(txn.GroupIndex), 1) + f(Group(txn.GroupIndex), y)"},
		{"txn and its place", "func f(t txn, n uint64) uint64 { return t.Fee + n }", "x = f(txn, 1)", "func f(t uint64, n uint64) uint64 { return Group(t).Fee + n }", "x = f(txn.GroupIndex, 1)"},
		{"not used", "func f(_ txn, t txn) uint64 { return 1 }", "x = f(Group(x), Group(99))", "func f(_ uint64, t uint64) uint64 { return 1 }", "x = f(x, 99)"},
	})
}

// The arguments are evaluated once and in order, also next to a call that
// changes a variable.
func TestPassedOrder(t *testing.T) {
	const top = "type Sum uint64\nfunc (s *Sum) add(n uint64) uint64 { *s += Sum(n); return uint64(*s) }\n"
	// A name keeps its transaction, whatever changes the variable that chose it.
	mustBuild(t, methodic(top+"func (s *Sum) mix(t txn, n uint64) { *s += Sum(t.Fee + n) }", "q := Sum(1)\nh := Group(y)\nq.mix(h, q.add(2))\ny = 3"))
	same(t, "changing arguments", methodic(top+"func (s *Sum) mix(t txn, n uint64, u txn) uint64 { *s += 1; return t.Fee + n*u.Amount }", "q := Sum(1)\nx = q.mix(Group(q.add(1)), q.add(2), Group(y))"),
		methodic(top+"func (s *Sum) mix(t uint64, n uint64, u uint64) uint64 { *s += 1; return Group(t).Fee + n*Group(u).Amount }", "q := Sum(1)\nx = q.mix(q.add(1), q.add(2), y)"))
}

func TestPassedInPackage(t *testing.T) {
	const library = "//tealgo:package\npackage pays\n\nfunc To(t pay, who address) uint64 {\n\tAssert(t.Receiver == who)\n\tkept(t)\n\treturn t.Amount\n}\n\nfunc kept(t txn) { Assert(t.RekeyTo == Zero()) }\n"
	const inside = "func To(t pay, who address) uint64 {\n\tAssert(t.Receiver == who)\n\tkept(t)\n\treturn t.Amount\n}\nfunc kept(t txn) { Assert(t.RekeyTo == Zero()) }\n"
	method := func(call string) string {
		return "//tealgo:method\nfunc Run(p pay, q axfer) uint64 { _ = q.Fee; return " + call + " }\n" + tail
	}
	a, err := BuildWith("c.go", []byte(app+"import \"example.com/m/pays\"\n"+method("pays.To(p, app.Address)")), Options{Module: module("pays/pays.go", library)})
	if err != nil {
		t.Fatal(err)
	}
	b := mustBuild(t, app+strings.ReplaceAll(inside, "To(", "to(")+method("to(p, app.Address)"))
	if string(a.Files["approval.bin"]) != string(b.Files["approval.bin"]) {
		t.Errorf("%s\n%s", a.Files["approval.teal"], b.Files["approval.teal"])
	}
	_, err = BuildWith("c.go", []byte(app+"import \"example.com/m/pays\"\n"+method("pays.To(q, app.Address)")), Options{Module: module("pays/pays.go", library)})
	if err == nil || !strings.Contains(err.Error(), "want a transaction of type pay, got one of type axfer") {
		t.Error(err)
	}
}

func TestRejectPassed(t *testing.T) {
	const top = `type Sale struct { Price uint64 }
func one(t pay) {}
func some(t txn, n uint64) uint64 { return n }
func open[T any](t axfer, x T) T { return x }
func give[T any](x T) T { return x }
func two() (uint64, uint64) { return 1, 2 }
func (s Sale) at(t pay) {}
`
	const checked = ": only a parameter of type "
	const place = checked + "pay has been checked to be one, or take a parameter of type txn there and check TypeEnum"
	const value = "E_TYPE: p is a transaction and no value: read its fields, or pass it to a function with a parameter of type pay"
	refusals(t, []struct{ at, body, reason string }{
		{"q)", "one(q)", "E_TYPE: want a transaction of type pay, got one of type axfer" + checked + "pay has been checked to be one"},
		{"Group", "one(Group(n))", "E_TYPE: want a transaction of type pay, got one of type txn" + place},
		{"h)", "h := Group(n)\none(h)", "E_TYPE: want a transaction of type pay, got one of type txn" + place},
		{"any)", "one(any)", "E_TYPE: want a transaction of type pay, got one of type txn" + place},
		{"q)", "Sale{1}.at(q)", "E_TYPE: want a transaction of type pay, got one of type axfer" + checked + "pay has been checked to be one"},
		{"p,", "_ = open(p, n)", "E_TYPE: want a transaction of type axfer, got one of type pay" + checked + "axfer has been checked to be one"},
		{"n)", "one(n)", "E_TYPE: want a transaction of the group, got uint64: pass a parameter of type pay"},
		{"0,", "_ = some(0, n)", "E_TYPE: want a transaction of the group, got uint64: pass Group(0), or a parameter that is a transaction"},
		{"n,", "_ = some(n, n)", "E_TYPE: want a transaction of the group, got uint64: pass Group(n), or a parameter that is a transaction"},
		{"p.", "_ = some(p.GroupIndex, n)", "E_TYPE: want a transaction of the group, got uint64: pass p itself"},
		{"txn.", "_ = some(txn.GroupIndex, n)", "E_TYPE: want a transaction of the group, got uint64: pass txn itself"},
		{"p.", "one(p.GroupIndex)", "E_TYPE: want a transaction of the group, got uint64: pass p itself"},
		{"q.", "one(q.GroupIndex)", "E_TYPE: want a transaction of the group, got uint64: pass a parameter of type pay"},
		{"p.Sender", "_ = some(p.Sender, n)", "E_TYPE: want a transaction of the group, got address: pass a parameter that is a transaction, txn or Group(i)"},
		{"txn)", "one(txn)", "E_TYPE: want a transaction of type pay, got one of type txn" + place},
		{"nope", "one(nope)", "E_NAME: nope is not declared"},
		{"two", "_ = some(two())", "E_TYPE: want group transaction, got uint64"},
		{"p)", "_ = give(p)", value},
		{"p\n", "x := p\n_ = x", value},
		{"p\n", "var x = p\n_ = x", value},
		{"p}", "_ = Sale{Price: p}", value},
		{"p ==", "Assert(p == p)", value},
		{"p)", "Log(Encode(p))", value},
		{"p =", "p = q", "E_TYPE: p cannot be changed"},
		{"some(", "_ = some(p)", "E_TYPE: some takes 2 arguments, got 1"},
		{"pay]", "_ = give[pay](p)", noTransaction},
		{"pay\n", "var x pay\n_ = x", noTransaction},
	}, func(body string) string {
		return head + top + "//tealgo:method\nfunc Run(p pay, q axfer, any txn, n uint64) {\n" + body + "\n}\n" + tail
	})
	// Where the type cannot stand at all.
	for _, c := range []struct{ at, src, reason string }{
		{"pay {", "func f(p pay) pay { return p }\n", noTransaction},
		{"axfer }", "type T struct { A axfer }\n", strings.Replace(noTransaction, "pay", "axfer", 1)},
		{"pay)", "func f(p []pay) {}\n", noTransaction},
		{"pay\n", "type T pay\n", noTransaction},
		{"account)", "func f(a account) {}\n", "E_ABI: account is only a method input"},
		{"asset)", "func f(a asset) {}\n", "E_ABI: asset is only a method input"},
		{"Raw", "func f(a Raw[uint64]) {}\n", "E_ABI: a raw value is only a method input or its sole result"},
		{"p = p", "func f(p pay) { p = p }\n", "E_TYPE: p cannot be changed"},
		{"p.Fee", "func f(p pay) { p.Fee = 1 }\n", "E_TYPE: p cannot be changed"},
	} {
		src := head + c.src + route + tail
		if _, err := Build("p.go", []byte(src)); err == nil || err.Error() != "p.go:"+lineOf(src, strings.Index(src, c.at))+": "+c.reason {
			t.Errorf("%s\n got %v\nwant %s", c.src, err, c.reason)
		}
	}
	// An entry point other than a method has no transaction either.
	want(t, "E_ABI", "pay)", head+"//tealgo:bare call NoOp\nfunc Run(p pay) {}\n"+tail, 0)
}

const noTransaction = "E_ABI: pay is only the type of a parameter: a transaction is no value that can be stored, returned or be a part of one"

// The checks of tealgo vet and of a signature program look through the call.
func TestPassedAnalyses(t *testing.T) {
	line := func(src, text string) int { return strings.Count(src[:strings.Index(src, text)], "\n") + 1 }
	for _, c := range []struct{ name, src, at, finding string }{
		{"complete", sale, "", ""},
		{"receiver", strings.Replace(sale, `	Assert(tokens.AssetReceiver == app.Address, "receiver")`+"\n", "", 1), "tokens.AssetAmount >=", "group-receiver"},
		{"asset", strings.Replace(sale, `	Assert(tokens.XferAsset == token, "asset")`+"\n", "", 1), "tokens.AssetAmount >=", "group-asset"},
	} {
		found, err := Vet("c.go", []byte(c.src+tail), Options{})
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, f := range found {
			if !f.Hint {
				got += fmt.Sprintf("%d %s %v\n", f.Line, f.ID, strings.Contains(f.String(), "tokens"))
			}
		}
		if want := fmt.Sprintf("%d %s true\n", line(c.src, c.at), c.finding); c.finding == "" && got != "" || c.finding != "" && got != want {
			t.Errorf("%s: got %q, want %q", c.name, got, want)
		}
	}
	const signed = "//tealgo:lsig\npackage p\nfunc kept(t txn) bool { return t.RekeyTo == Zero() && t.CloseRemainderTo == Zero() }\n//tealgo:sign pay\nfunc Approve() bool {\nAssert(txn.GroupIndex == 1 && txn.Fee == 0 && txn.Amount < 5 && txn.Receiver == Group(0).Sender)\nreturn %s\n}\n"
	if _, err := Build("p.go", fmt.Appendf(nil, signed, "kept(Group(txn.GroupIndex))")); err != nil {
		t.Error("the checks of a helper do not count:", err)
	}
	if _, err := Build("p.go", fmt.Appendf(nil, signed, "kept(txn)")); err != nil {
		t.Error("the checks of a helper for txn do not count:", err)
	}
	// The library counts as well, and each check that it lacks is named.
	const library = "//tealgo:lsig\npackage p\nimport \"tealgo/guard\"\n//tealgo:sign %s\nfunc Approve() bool {\nAssert(txn.Fee == 0)\n%s\nreturn true\n}\n"
	for _, c := range [][3]string{
		{"pay", "guard.Payment(txn, txn.Sender, Zero(), 5)", ""}, {"axfer", "guard.AssetTransfer(txn, txn.Sender, Zero(), 7, 5)", ""}, {"any", "guard.NoRekey(txn)", "txn.CloseRemainderTo, txn.AssetCloseTo"},
		{"pay", "guard.Payment(Group(0), txn.Sender, Zero(), 5)", "txn.RekeyTo"},
	} {
		if _, err := Build("p.go", fmt.Appendf(nil, library, c[0], c[1])); (err == nil) != (c[2] == "") || err != nil && !(strings.Contains(err.Error(), "E_FLOW") && strings.Contains(err.Error(), c[2])) {
			t.Errorf("%s: %v", c[1], err)
		}
	}
	if _, err := Build("p.go", fmt.Appendf(nil, signed, "kept(Group(0))")); err == nil || !strings.Contains(err.Error(), "RekeyTo") {
		t.Error("the check of another transaction counts:", err)
	}
}

// Random helpers that hand on transactions make the program of the same helpers
// with places in the group. The optimizer can choose other calls to put in place
// for the two, so there only the sum of all sizes has to be as small.
func TestRandomPassed(t *testing.T) {
	r := rand.New(rand.NewPCG(297, 3))
	pick := func(list ...string) string { return list[r.IntN(len(list))] }
	sizes := make([][2]int, len(levels))
	for range 60 {
		count := 1 + r.IntN(4)
		var short, long strings.Builder
		write := func(format string, args ...any) { // §name is a transaction, «name» its place
			text := fmt.Sprintf(format, args...)
			short.WriteString(strings.NewReplacer("§T", "txn", "§(", "Group(", "«", "", "»", "").Replace(text))
			long.WriteString(strings.NewReplacer("§T", "uint64", "§(", "(", "«", "Group(", "»", ")").Replace(text))
		}
		for f := range count {
			write("func f%d(a §T, n uint64, b §T) uint64 {\n", f)
			for range 1 + r.IntN(3) {
				t := pick("a", "b")
				switch r.IntN(4) {
				case 0:
					write("Assert(«%s».%s < n)\n", t, pick("Amount", "Fee", "AssetAmount"))
				case 1:
					write("n += «%s».%s\n", t, pick("FirstValid", "GroupIndex", "XferAsset"))
				case 2:
					write("if «%s».Receiver == Zero() { n++ }\n", t)
				case 3:
					if f > 0 {
						write("n = f%d(%s, n, %s)\n", r.IntN(f), t, pick("a", "b", "§(n)"))
					}
				}
			}
			write("return n\n}\n")
		}
		write("//tealgo:method\nfunc Run(x, y uint64) uint64 {\nh := §(x)\nsum := x\n")
		for range 1 + r.IntN(3) {
			write("sum += f%d(%s, %s, %s)\n", r.IntN(count), pick("h", "§(0)", "§(x)", "§(y-1)"), pick("x", "3", "sum"), pick("h", "§(1)", "§(sum)"))
		}
		write("return sum + «h».Fee\n}\n")
		for l, o := range levels {
			var programs [2][]byte
			for i, src := range []string{head + short.String() + tail, head + long.String() + tail} {
				a, err := BuildWith("p.go", []byte(src), o)
				if err != nil {
					t.Fatalf("%v\n%s", err, src)
				}
				programs[i] = a.Files["approval.bin"]
			}
			if o.Plain && !bytes.Equal(programs[0], programs[1]) {
				t.Errorf("AVM %d: other bytes than with places\n%s", o.AVM, short.String())
			}
			sizes[l][0] += len(programs[0])
			sizes[l][1] += len(programs[1])
		}
	}
	for l, total := range sizes {
		if total[0] > total[1] {
			t.Errorf("AVM %d, plain %v: %d bytes, and %d with places", levels[l].AVM, levels[l].Plain, total[0], total[1])
		}
	}
}

// TestSeededPassed breaks lengths, keys and passed transactions one by one.
func TestSeededPassed(t *testing.T) {
	for _, c := range []struct{ name, file, old, new, tests string }{
		{"length in characters", "lengths.go", "uint64(len(c.Data))", "uint64(len([]rune(c.Data)))", "LengthPairs|LengthsAsInGo|LengthOfTemplate"},
		{"length of a number", "lengths.go", "if !text(c.Type) {", "if false {", "RejectLengths|LengthsAsInGo"},
		{"length that is a constant everywhere", "lengths.go", "if !u.still || ", "if ", "LengthPairs|RejectLengths|LengthsAsInGo"},
		{"length that stays a constant after a case", "lengths.go", "return func() { u.still = before }", "_ = before\n\treturn func() {}", "LengthPairs|RejectLengths|LengthsAsInGo"},
		{"key without its end", "lengths.go", "\t\tc, _ = u.evaluate(x, \"\", -1)\n\t\tok = true\n\tcase *ast.CallExpr", "\t\tc, _ = u.evaluate(x.X, \"\", -1)\n\t\tok = true\n\tcase *ast.CallExpr", "KeyPairs|SplitKeys|RejectKeys"},
		{"key of type string", "lengths.go", "c.Type != ir.Bytes", "!text(c.Type)", "RejectKeys"},
		{"transaction of another type", "passed.go", `if got := b.kindOfGroup(e); kind != "txn" && got != kind {`, `if got := b.kindOfGroup(e); false {`, "RejectPassed"},
		{"unchecked transaction for a pay", "passed.go", `kind != "txn" && got != kind {`, `kind != "txn" && got != "txn" && got != kind {`, "RejectPassed"},
		{"index that is read again", "passed.go", "return &held{Expr: e, local: l}", "return e", "PassedOrder"},
		{"index in a local of its own", "passed.go", "\t\tb.straight(call.Args[0])\n", "", "PassedOrder|PassedPairs|PassedTransaction"},
		{"txn that is the first of the group", "passed.go", `return b.op("txn", []ir.Type{ir.Group}, []string{"GroupIndex"})[0]`, `return b.op("global", []ir.Type{ir.Group}, []string{"GroupSize"})[0]`, "PassedPairs|PassedTransaction|SignedPassed"},
		{"repair that names another type", "passed.go", `&& (kind == "txn" || b.kindOfGroup(x.X) == kind) {`, `{`, "RejectPassed"},
		{"repair without Group", "passed.go", "case got == ir.Uint:", "case false:", "RejectPassed"},
	} {
		t.Run(c.name, func(t *testing.T) { planted(t, c.file, c.old, c.new, c.tests) })
	}
}
