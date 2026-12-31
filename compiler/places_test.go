package compiler

import (
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/front"
)

const keptHead = `//tealgo:app global=8,8 local=4,4
package p
type Leg struct { N uint64; Tag string }
type Row struct { Who address; N uint64; On bool; Legs [2]Leg }
type State uint64
var total = Global[uint64]("t")
var phase = Global[State]("ph")
var name = Global[bytes]("n")
var owner = Global[address]("o")
var credit = Local[uint64]("c")
var alias = Local[bytes]("a")
var funds = BoxMap[address, uint64]("f")
var votes = GlobalMap[uint64, uint64]("v")
var price = GlobalMap[uint64, ufixed64x2]("p")
var marks = LocalMap[uint64, bool]("m")
var spent = LocalMap[address, uint64]("s")
var lists = BoxMap[uint64, []uint64]("l")
var table = BoxMap[uint64, Row]("r")
var texts = BoxMap[string, string]("x")
var fixed = Box[Row]("fixed")
var big = Box[uint256]("big")
var long = Box[[300]Row2]("long")
type Small struct { On bool; Kind uint8; Rate uint16; Marks [3]uint32; Key uint256; Who address; Flags [9]bool; Leg Row2 }
var small = BoxMap[uint64, Small]("small")
var grid = Box[[20]Small]("grid")
var cells = BoxMap[State, [4][5]uint64]("cells")
type Row2 struct { A uint64; B uint64 }
type One struct { N uint64 }
func next(n uint64) uint64 { Log(Itob(n)); return n + 1 }
func found(n uint64) (uint64, bool) { return n, n > 3 }
`

// keptIn places statements in a function that one program calls.
func keptIn(kind, body string) string {
	const args = "(x, y uint64, on bool, who address, data bytes, text string, row Row)"
	work := keptHead + "func work" + args + " {\n" + body + "\n}\n"
	switch kind {
	case "clear":
		return work + route + "//tealgo:clear\nfunc Clear() bool {\nvar text string\nvar row Row\nwork(txn.NumAppArgs, 1, true, txn.Sender, txn.ApplicationArgs[0], text, row)\nreturn true\n}\n"
	case "router":
		return work + "//tealgo:router\n//tealgo:wire call NoOp bare\nfunc Approve() bool {\nvar text string\nvar row Row\nwork(txn.NumAppArgs, 1, true, txn.Sender, txn.ApplicationArgs[0], text, row)\nreturn true\n}\n" + tail
	}
	return work + "//tealgo:" + kind + "\nfunc Run" + args + " {\nwork(x, y, on, who, data, text, row)\n}\n" + tail
}

// Every form gives the programs of its long form, byte for byte.
// Texts and lists in a box are not here: = replaces one of another size, see
// TestAssignmentsOfAnotherLength.
var keptPairs = []struct{ form, long string }{
	// Values.
	{"x = total", "x = total.Must()"},
	{"x = (total) + total*2", "x = total.Must() + total.Must()*2"},
	{"data = name + name[1:3]", "data = name.Must() + name.Must()[1:3]"},
	{"x = Narrow[uint64](name[y])", "x = Narrow[uint64](name.Must()[y])"},
	{"on = owner == who && total > x", "on = owner.Must() == who && total.Must() > x"},
	{"x = uint64(phase) + uint64(State(total) + phase)", "x = uint64(phase.Must()) + uint64(State(total.Must()) + phase.Must())"},
	{"x = credit", "x = credit.Must(txn.Sender)"},
	{"x = credit[who]", "x = credit.Must(who)"},
	{"x = Narrow[uint64](alias[who][y])", "x = Narrow[uint64](alias.Must(who)[y])"},
	{"x = funds[who]", "x = funds.Must(who)"},
	{"x = funds[owner]", "x = funds.Must(owner.Must())"},
	{"x = votes[votes[x]]", "x = votes.Must(votes.Must(x))"},
	{"on = marks[who][x]", "on = marks.Must(who, x)"},
	{"x = lists[x][y] + (lists[x])[0]", "x = lists.Must(x)[y] + lists.Must(x)[0]"},
	{"x = table[x].N", "x = table.Must(x).N"},
	{"text = table[x].Legs[y].Tag", "text = table.Must(x).Legs[y].Tag"},
	{"x = fixed.Legs[1].N", "x = fixed.Must().Legs[1].N"},
	{"row = fixed", "row = fixed.Must()"},
	{"text = texts[text] + texts[AsString(\"a\")]", "text = texts.Must(text) + texts.Must(AsString(\"a\"))"},
	{"x = table.Other(y)[x].N", "x = table.Other(y).Must(x).N"},
	{"x = len(lists[x]) + len(name) + len(lists.Other(1234)[y])", "x = Len(lists.Must(x)) + Len(name.Must()) + Len(lists.Other(1234).Must(y))"},
	{"for i := range total { x += i }", "for i := range total.Must() { x += i }"},
	{"for i := 0; i < total; i++ { total -= 1 }", "for i := 0; i < total.Must(); i++ { total.Set(total.Must() - 1) }"},
	{"for _, v := range lists[x] { y += v }", "for _, v := range lists.Must(x) { y += v }"},
	{"for on && total > 3 { total-- }", "for on && total.Must() > 3 { total.Set(total.Must() - 1) }"},
	{"switch phase {\ncase 1:\nx = 2\ncase 3:\nx = 5\n}", "switch phase.Must() {\ncase 1:\nx = 2\ncase 3:\nx = 5\n}"},
	{"x = min(total, credit, 5)", "x = min(total.Must(), credit.Must(txn.Sender), 5)"},
	{"_ = total", "_ = total.Must()"},
	{"var z = total\nx = z", "var z = total.Must()\nx = z"},
	{"Assert(funds[who] >= x, \"funds\")", "Assert(funds.Must(who) >= x, \"funds\")"},
	{"x = funds.GetOr(who, total) + funds[who]", "x = funds.GetOr(who, total.Must()) + funds.Must(who)"},
	{"row = Row{Who: owner, N: total, On: on, Legs: fixed.Legs}", "row = Row{Who: owner.Must(), N: total.Must(), On: on, Legs: fixed.Must().Legs}"},
	{"itxn.Submit(itxn.Payment{Receiver: owner, Amount: funds[who], Fee: 0})", "itxn.Submit(itxn.Payment{Receiver: owner.Must(), Amount: funds.Must(who), Fee: 0})"},

	// Assignments.
	{"total = x", "total.Set(x)"},
	{"(total) = x", "total.Set(x)"},
	{"total = total", "total.Set(total.Must())"},
	{"phase = 3", "phase.Set(3)"},
	{"name = data + tagged(name)", "name.Set(data + tagged(name.Must()))"},
	{"credit = x", "credit.Set(txn.Sender, x)"},
	{"credit[who] = x", "credit.Set(who, x)"},
	{"funds[who] = x", "funds.Set(who, x)"},
	{"funds[owner] = funds[who]", "funds.Set(owner.Must(), funds.Must(who))"},
	{"votes[next(x)] = next(y)", "votes.Set(next(x), next(y))"},
	{"price[x] = 2.5", "price.Set(x, 2.5)"},
	{"marks[who][x] = on", "marks.Set(who, x, on)"},
	{"spent[txn.Sender][who] = x", "spent.Set(txn.Sender, who, x)"},
	{"big = 7", "big.Set(7)"},
	{"funds.Other(x)[who] = y", "funds.Other(x).Set(who, y)"},
	{"funds[who] = funds.GetOr(who, 0) + x", "funds.Set(who, funds.GetOr(who, 0) + x)"},

	// Operators.
	{"total += x", "total.Set(total.Must() + x)"},
	{"total++", "total.Set(total.Must() + 1)"},
	{"total--", "total.Set(total.Must() - 1)"},
	{"total <<= 3", "total.Set(total.Must() << 3)"},
	{"total &^= x", "total.Set(total.Must() & ^x)"},
	{"total *= next(x)", "total.Set(total.Must() * next(x))"},
	{"phase++", "phase.Set(phase.Must() + 1)"},
	{"name += data", "name.Set(name.Must() + data)"},
	{"credit += x", "credit.Set(txn.Sender, credit.Must(txn.Sender) + x)"},
	{"credit[who] -= x", "credit.Set(who, credit.Must(who) - x)"},
	{"funds[who] += x", "funds.Set(who, funds.Must(who) + x)"},
	{"funds[who]++", "funds.Set(who, funds.Must(who) + 1)"},
	{"funds[who] -= x + funds[owner]", "funds.Set(who, funds.Must(who) - (x + funds.Must(owner.Must())))"},
	{"spent[who][who] %= 7", "spent.Set(who, who, spent.Must(who, who) % 7)"},
	{"funds.Other(1234)[who] += x", "funds.Other(1234).Set(who, funds.Other(1234).Must(who) + x)"},
	{"if total += x; total > 5 { y = 1 }", "total.Set(total.Must() + x)\nif total.Must() > 5 { y = 1 }"},
	// A key other than a name or a number is evaluated once.
	{"funds[txn.Sender] += x", "k := txn.Sender\nfunds.Set(k, funds.Must(k) + x)"},
	{"votes[next(x)] += next(y)", "k := next(x)\nvotes.Set(k, votes.Must(k) + next(y))"},
	{"votes[x+1]--", "k := x + 1\nvotes.Set(k, votes.Must(k) - 1)"},
	{"spent[owner][row.Who] += x", "a := owner.Must()\nk := row.Who\nspent.Set(a, k, spent.Must(a, k) + x)"},
	{"funds.Other(next(x))[row.Who] += x", "a := next(x)\nk := row.Who\nfunds.Other(a).Set(k, funds.Other(a).Must(k) + x)"},

	{"funds[owner] += x", "k := owner.Must()\nfunds.Set(k, funds.Must(k) + x)"},
	{"xs := []uint64{1, 2}\nxs[total] += next(x)\nx = xs[1]", "xs := []uint64{1, 2}\ni := total.Must()\nxs[i] = xs[i] + next(x)\nx = xs[1]"},

	// A value and whether it exists.
	{"v, ok := funds[who]\nif ok { x = v }", "v, ok := funds.Get(who)\nif ok { x = v }"},
	{"x, on = funds[who]", "x, on = funds.Get(who)"},
	{"x, on = (funds[who])", "x, on = funds.Get(who)"},
	{"_, on = funds[who]", "_, on = funds.Get(who)"},
	{"x, _ = funds[who]", "x, _ = funds.Get(who)"},
	{"_, _ = funds[who]", "_, _ = funds.Get(who)"},
	{"var v, ok = votes[x]\nif ok { x = v }", "var v, ok = votes.Get(x)\nif ok { x = v }"},
	{"x, on = credit[who]", "x, on = credit.Get(who)"},
	{"_, on = marks[who][next(x)]", "_, on = marks.Get(who, next(x))"},
	{"row, on = table.Other(x)[y]", "row, on = table.Other(x).Get(y)"},
	{"if v, ok := funds[who]; ok && v > x { y = v }", "if v, ok := funds.Get(who); ok && v > x { y = v }"},
	{"if v, ok := lists[x]; !ok { return } else if len(v) > 3 { y = v[2] }", "if v, ok := lists.Get(x); !ok { return } else if len(v) > 3 { y = v[2] }"},
	{"switch v, ok := votes[x]; {\ncase ok:\ny = v\n}", "switch v, ok := votes.Get(x); {\ncase ok:\ny = v\n}"},

	// Deletion.
	{"delete(funds, who)", "_ = funds.Delete(who)"},
	{"delete(votes, next(x))", "votes.Delete(next(x))"},
	{"delete(credit, who)", "credit.Delete(who)"},
	{"delete(marks[who], x)", "marks.Delete(who, x)"},
	{"avm.delete((marks)[(who)], x)", "marks.Delete(who, x)"},
	{"delete(table.Other(x), y)", "_ = table.Other(x).Delete(y)"},

	// Several targets.
	{"total, x = x, total", "v, w := x, total.Must()\ntotal.Set(v)\nx = w"},
	{"funds[who], funds[owner] = x, y", "k := owner.Must()\nv, w := x, y\nfunds.Set(who, v)\nfunds.Set(k, w)"},
	{"votes[x], votes[y] = votes[y], votes[x]", "v, w := votes.Must(y), votes.Must(x)\nvotes.Set(x, v)\nvotes.Set(y, w)"},
	{"votes[next(1)], marks[who][next(2)] = next(3), on", "k := next(1)\nl := next(2)\nv, w := next(3), on\nvotes.Set(k, v)\nmarks.Set(who, l, w)"},
	{"x, votes[x] = y, 7", "k := x\nv, w := y, 7\nx = v\nvotes.Set(k, w)"},
	{"votes[(x)], x = y, 7", "k := x\nv, w := y, 7\nvotes.Set(k, v)\nx = w"},
	{"total, on = found(x)", "v, w := found(x)\ntotal.Set(v)\non = w"},
	{"total, _ = found(x)", "v, _ := found(x)\ntotal.Set(v)"},
	{"total, on = votes[x]", "v, w := votes.Get(x)\ntotal.Set(v)\non = w"},
	{"price[x], phase = FromScaled[ufixed64x2](125), 3", "v, w := FromScaled[ufixed64x2](125), State(3)\nprice.Set(x, v)\nphase.Set(w)"},
	{"credit, credit[who] = 1, x", "v, w := 1, x\ncredit.Set(txn.Sender, v)\ncredit.Set(who, w)"},
}

// facts are the parts of the manifest that do not depend on the text of the source.
func facts(t *testing.T, a *Artifact) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "input")
	delete(m, "files")
	text, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return regexp.MustCompile(`\[\d+,\d+\]`).ReplaceAllString(string(text), "at")
}

// reasons lists what a build refuses, without the places.
func reasons(err error) string {
	var list front.Errors
	errors.As(err, &list)
	text := ""
	for _, d := range list {
		text += d.ID + " " + d.Reason + "\n"
	}
	return text
}

// A form and its long form have the same programs, interface and manifest, and
// a readonly method and a clear program refuse both for the same reason.
func TestStoragePairs(t *testing.T) {
	refused := map[string]int{}
	list := slices.Concat(keptPairs, partPairs)
	for _, p := range list {
		for _, kind := range []string{"method", "readonly", "clear", "router"} {
			options := levels
			if kind != "method" {
				options = levels[:1]
			}
			for _, o := range options {
				source := func(body string) []byte {
					return []byte(strings.Replace(keptIn(kind, body), "func next(", "func tagged(b bytes) bytes { return b }\nfunc next(", 1))
				}
				form, err := BuildWith("p.go", source(p.form), o)
				long, longErr := BuildWith("p.go", source(p.long), o)
				if longErr != nil || err != nil {
					if reasons(err) != reasons(longErr) || kind == "method" {
						t.Errorf("%s:\n%v\nlong form\n%v\n%s", kind, err, longErr, p.form)
					}
					refused[kind]++
					break
				}
				for _, file := range []string{"approval.bin", "clear.bin", arc56File} {
					if string(form.Files[file]) != string(long.Files[file]) {
						t.Errorf("%s, AVM %d, plain %v: %s differs\n%s\n\n%s\n%s\n%s", kind, o.AVM, o.Plain, file, p.form, p.long, form.Files["approval.teal"], long.Files["approval.teal"])
					}
				}
				if a, b := facts(t, form), facts(t, long); a != b {
					t.Errorf("%s: manifest\n%s\nlong form\n%s\n%s", kind, a, b, p.form)
				}
			}
		}
	}
	if n := refused["method"] + refused["router"]; n > 0 {
		t.Error(n)
	}
	t.Logf("%d pairs, refused %v", len(list), refused)
}

// A write in an assignment is a write, at the place of the assignment.
func TestStorageEffects(t *testing.T) {
	run := func(kind, body string) string {
		return keptHead + "func deep(n uint64) { total += n }\n//tealgo:" + kind + "\nfunc Run(x, y uint64, who address) {\n" + body + "\n}\n" + tail
	}
	for _, body := range []string{
		"total = x", "total += x", "total++", "credit = x", "credit[who] = x", "credit--", "funds[who] = x", "funds[who] += x", "votes[x] = y", "votes[x]--",
		"marks[who][x] = true", "fixed = row()", "delete(funds, who)", "delete(credit, who)", "delete(marks[who], x)", "funds.Other(x)[who] = y", "delete(funds.Other(x), who)",
		"total, x = x, y", "x, votes[y] = y, x", "total, _ = votes[x]",
	} {
		src := strings.Replace(run("readonly", body), "func next(", "func row() Row {\nvar r Row\nreturn r\n}\nfunc next(", 1)
		want(t, "E_READONLY", body, src, 0)
		mustBuild(t, strings.Replace(src, "//tealgo:readonly", "//tealgo:method", 1))
	}
	// The first statement of an if or a switch and the arms of a loop count too.
	for at, body := range map[string]string{"total = x": "if total = x; x > 1 {}", "votes[1]++": "switch votes[1]++; {}", "credit = 1": "for i := range x { if i > 3 { credit = 1 } }", "deep(y)": "deep(y)"} {
		want(t, "E_READONLY", at, run("readonly", body), 0)
	}
	mustBuild(t, run("readonly", "x = total + credit + credit[who] + funds[who] + funds.Other(x)[who]\n_, ok := marks[who][x]\nAssert(ok)\nx = fixed.N"))
	clear := func(body string) string {
		return keptHead + route + "//tealgo:clear\nfunc Clear() bool {\n" + body + "\nreturn true\n}\n"
	}
	for _, body := range []string{"_ = funds[Zero()]", "funds[Zero()] = 1", "delete(funds, Zero())", "_, _ = lists[1]", "_ = fixed.N", "big = 1"} {
		src := clear(body)
		_, err := Build("p.go", []byte(src))
		if !strings.Contains(reasons(err), "E_CLEAR") {
			t.Errorf("%s: %v", body, err)
		}
	}
	mustBuild(t, clear("total++\ncredit = 1\ndelete(credit, Zero())\nmarks[Zero()][1] = true"))
	// A signature program has no storage to name, whatever the form.
	want(t, "E_TARGET", "Global", "//tealgo:lsig\npackage p\nvar total = Global[uint64](\"t\")\n//tealgo:sign appl allow=rekey,fee\nfunc Sign() bool {\ntotal = 1\nreturn true\n}\n", 0)
	want(t, "E_TYPE", "x, 1", "//tealgo:lsig\npackage p\n//tealgo:sign appl allow=rekey,fee\nfunc Sign(x uint64) bool {\ndelete(x, 1)\nreturn true\n}\n", 0)
}

func TestStorageAccepted(t *testing.T) {
	body := func(s string) string { return keptIn("method", s) }
	for _, src := range []string{
		body("price[x], big, phase, total = 1.25, 2, 3, 4"),
		// The names of the source win.
		head + "var m = BoxMap[uint64, uint64](\"m\")\nfunc delete(a, b uint64) uint64 { return a + b }\n//tealgo:method\nfunc Run() uint64 {\navm.delete(m, 1)\nreturn delete(1, 2)\n}\n" + tail,
		head + "const delete = 5\n//tealgo:method\nfunc Run() uint64 { return delete }\n" + tail,
		head + "func delete(a uint64) uint64 { return a }\n//tealgo:method\nfunc Run(x uint64) uint64 { return delete(x) }\n" + tail,
		head + "//tealgo:method\nfunc Run(delete uint64) uint64 { return delete }\n" + tail,
	} {
		mustBuild(t, src)
	}
}

func TestStorageRejected(t *testing.T) {
	for _, tc := range []struct{ id, at, body, hint string }{
		{"E_TYPE", "funds[who].N", "funds[who].N = 1", "read it into a variable, change that and write it back"},
		{"E_TYPE", "table[x].N", "table[x].N = 1", "table[k] gives a copy of what is stored: read it into a variable, change that and write it back, or name the part with Part"},
		{"E_TYPE", "table[x].N", "table[x].N += 1", "write it back"},
		{"E_TYPE", "table[x].Legs[1].N", "table[x].Legs[1].N++", "write it back"},
		{"E_TYPE", "lists[x][y]", "lists[x][y] = 1", "write it back"},
		{"E_TYPE", "fixed.N", "fixed.N = 1", "fixed gives a copy"},
		{"E_TYPE", "name[0]", "name[0] = 1", "write it back"},
		{"E_TYPE", "table.Other(x)[y].N", "table.Other(x)[y].N = 1", "write it back"},
		{"E_TYPE", "funds", "x = funds", "funds is a map in storage and not a value of its own, name one entry as in funds[k]"},
		{"E_TYPE", "marks", "on = marks", "marks[who][k]"},
		{"E_TYPE", "marks[who]", "on = marks[who]", "marks[who][k]"},
		{"E_TYPE", "marks[who]", "marks[who] = on", "marks[who][k]"},
		{"E_TYPE", "funds = funds", "funds = funds", "not a value of its own"},
		{"E_TYPE", "funds", "_ = Encode(funds)", "not a value of its own"},
		{"E_TYPE", "funds)", "x = next(funds)", "not a value of its own"},
		{"E_TYPE", "funds == funds", "on = funds == funds", "not a value of its own"},
		{"E_TYPE", "funds += 1", "funds += 1", "not a value of its own"},
		{"E_TYPE", "funds {", "for k, v := range funds { x += v }", "keep the keys in an array"},
		{"E_TYPE", "marks[who] {", "for k := range marks[who] { x += k }", "keep the keys in an array"},
		{"E_TYPE", "funds)", "x = len(funds)", "keep their number in a value of its own"},
		{"E_TYPE", "funds.Other(x))", "x = len(funds.Other(x))", "keep their number"},
		{"E_TYPE", "total)", "x = len(total)", "len is not defined on uint64"},
		{"E_TYPE", "total\n", "x, on = total\n", "write total.Get()"},
		{"E_TYPE", "credit\n", "v, ok := credit\n", "write credit.Get()"},
		{"E_TYPE", "x, on = table", "x, on = table[x].N", "2 names for 1 values"},
		{"E_TYPE", "x, y, on", "x, y, on = funds[who]", "3 names for 1 values"},
		{"E_TYPE", "total[x]", "y = total[x]", "uint64 has no elements"},
		{"E_TYPE", "x]", "y = funds[x]", "want address, got uint64"},
		{"E_TYPE", "x]", "y = credit[x]", "want address, got uint64"},
		{"E_TYPE", "x][", "on = marks[x][who]", "want address, got uint64"},
		{"E_TYPE", "on\n", "total = on\n", "want uint64, got bool"},
		{"E_TYPE", "x\n", "phase = x\n", "want State, got uint64"},
		{"E_TYPE", "found(x)", "total = found(x)", "want one value, got 2"},
		{"E_TYPE", "total, y = 1", "total, y = 1", "2 names for 1 values"},
		{"E_TYPE", "total = 1, 2", "total = 1, 2", "1 names for 2 values"},
		{"E_TYPE", "next(1), total", "next(1), total = 1, 2", "expected a name, a field, an element or a value in storage"},
		{"E_TYPE", "on, on", "total, x = on, on\n", "want uint64, got bool"},
		{"E_NAME", "x, total", "x, x, total = 1, 2, 3", ""},
		{"E_NAME", "nope,", "nope, total = 1, 2", "nope is not declared"},
		{"E_NAME", "total := 1", "total := 1", "assign to it with ="},
		{"E_TYPE", "funds[who], ok", "funds[who], ok := found(x)", "assign to storage with ="},
		{"E_TYPE", "+= on", "total += on", ""},
		{"E_TYPE", "+= 1", "marks[who][x] += 1", ""},
		{"E_TYPE", "delete()", "delete()", "takes 2 arguments"},
		{"E_TYPE", "total, 1", "delete(total, 1)", "write total.Delete()"},
		{"E_TYPE", "marks, who", "delete(marks, who)", "write delete(marks[who], k)"},
		{"E_TYPE", "xs, 1", "xs := []uint64{1}\ndelete(xs, 1)", "delete takes a map in storage"},
		{"E_TYPE", "lists[x], 1", "delete(lists[x], 1)", "lists[k] is one value and no map"},
		{"E_TYPE", "x)", "delete(funds, x)", "want address, got uint64"},
		{"E_TYPE", "_ = delete", "_ = delete(funds, who)", "1 names for 0 values"},
		{"E_TYPE", "long", "x = long[1].A", "use Create and Part"},
		{"E_TYPE", "Other(1)", "x = total.Other(1)", ""},
		{"E_TYPE", "fixed.Other(1)", "fixed.Other(1) = row", "expected a name"},
	} {
		src := keptIn("method", tc.body)
		from := strings.Index(src, tc.body)
		at := tc.at
		if tc.hint == "" && at == "x, total" {
			from += 3
		}
		switch at {
		case "x\n", "on\n":
			from = strings.Index(src, tc.body) + strings.LastIndex(tc.body, at)
		}
		want(t, tc.id, at, src, from)
		if _, err := Build("p.go", []byte(src)); !strings.Contains(reasons(err), tc.hint) || strings.Count(reasons(err), "\n") > 1 {
			t.Errorf("want one error with %q, got %v", tc.hint, err)
		}
	}
}

// A package shares its storage by name.
func TestStorageOfPackage(t *testing.T) {
	const lib = "//tealgo:package\npackage bank\nvar Total = Global[uint64](\"t\")\nvar Funds = BoxMap[address, uint64](\"f\")\nvar marks = LocalMap[address, uint64](\"m\")\n"
	build := func(inside, outside string) (*Artifact, error) {
		return BuildWith("p.go", []byte("//tealgo:app global=1,0 local=1,0\npackage p\nimport \"example.com/m/bank\"\n//tealgo:method\nfunc Run(who address, x uint64) {\n"+outside+"\n}\n"+tail),
			Options{Module: module("bank/bank.go", lib+"func Pay(who address, x uint64) {\n"+inside+"\n}\n")})
	}
	short, err := build("Funds[who] -= x\nmarks[who][txn.Sender] = x\ndelete(marks[who], who)\nTotal++",
		"bank.Pay(who, x)\nbank.Total += x\nif n, ok := bank.Funds[who]; ok { x = n }\ndelete(bank.Funds, who)\nbank.Funds[who], x = x, bank.Total")
	if err != nil {
		t.Fatal(err)
	}
	long, err := build("Funds.Set(who, Funds.Must(who) - x)\nmarks.Set(who, txn.Sender, x)\nmarks.Delete(who, who)\nTotal.Set(Total.Must() + 1)",
		"bank.Pay(who, x)\nbank.Total.Set(bank.Total.Must() + x)\nif n, ok := bank.Funds.Get(who); ok { x = n }\n_ = bank.Funds.Delete(who)\nv, w := x, bank.Total.Must()\nbank.Funds.Set(who, v)\nx = w")
	if err != nil {
		t.Fatal(err)
	}
	if string(short.Files["approval.bin"]) != string(long.Files["approval.bin"]) {
		t.Errorf("%s\n%s", short.Files["approval.teal"], long.Files["approval.teal"])
	}
	for body, hint := range map[string]string{"x = bank.Funds": "Funds is a map in storage", "bank.marks[who][who] = 1": "marks is not exported"} {
		if _, err := build("", body); err == nil || !strings.Contains(err.Error(), hint) {
			t.Errorf("%s: %v", body, err)
		}
	}
}

// The old value is read before the right side runs, and the listing keeps the
// place of each read and write.
func TestStorageMap(t *testing.T) {
	src := head + "var funds = BoxMap[address, uint64](\"f\")\n//tealgo:method\nfunc Run(who address, x uint64) {\nfunds[who] += x\nLog(Itob(funds[who]))\n}\n" + tail
	a := mustBuild(t, src)
	var m struct {
		Instructions []struct{ Line, Start, End int }
	}
	if err := json.Unmarshal(a.Files["approval.map.json"], &m); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(a.Files["approval.teal"]), "\n")
	got := map[string][]string{}
	for _, in := range m.Instructions {
		if op := lines[in.Line-1]; strings.HasPrefix(op, "box_") {
			got[op] = append(got[op], src[in.Start:in.End])
		}
	}
	if want := map[string][]string{"box_get": {"funds[who]", "funds[who]"}, "box_put": {"funds[who] += x"}}; !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("%q", got)
	}
}

// A branch that fails after a lookup is a program for every kind of storage,
// with every way to fail. The optimizer knows the way of an absent box twice.
func TestFailAfterLookup(t *testing.T) {
	const top = "//tealgo:app global=8,8 local=4,4\npackage p\ntype Row struct { N uint64; On bool; List [2]uint64 }\nvar ErrNone = errors.New(\"none\")\n" +
		"var one = Global[uint64](\"o\")\nvar mine = Local[bytes](\"m\")\nvar keyed = GlobalMap[uint64, address](\"k\")\nvar marks = LocalMap[uint64, bool](\"l\")\n" +
		"var words = BoxMap[uint64, uint64](\"w\")\nvar texts = BoxMap[uint64, bytes](\"t\")\nvar rows = BoxMap[address, Row](\"r\")\nvar single = Box[Row](\"s\")\nvar lists = BoxMap[uint64, []uint64](\"x\")\n"
	for _, read := range []string{"one.Get()", "mine.Get(who)", "keyed[k]", "marks[who][k]", "words[k]", "texts[k]", "rows[who]", "single.Get()", "lists[k]"} {
		for _, fail := range []string{"Trap()", "panic(\"none\")", "panic(ErrNone)", "Assert(false, ErrNone)", "Reject()"} {
			for _, body := range []string{
				"v, ok := " + read + "\nif !ok { " + fail + " }\nLog(Encode(v))",
				"if v, ok := " + read + "; ok { Log(Encode(v)) } else { " + fail + " }",
				"v, ok := " + read + "\nif !ok || k > 5 { " + fail + " }\nif ok { Log(Encode(v)) }",
				"v, ok := " + read + "\nLog(Encode(v))\nif !ok { " + fail + " }",
			} {
				src := top + "//tealgo:method\nfunc Run(who address, k uint64) {\n" + body + "\n}\n" + tail
				for _, o := range levels {
					if _, err := BuildWith("p.go", []byte(src), o); err != nil {
						t.Errorf("AVM %d, plain %v: %v\n%s", o.AVM, o.Plain, err, body)
						break
					}
				}
			}
		}
	}
}
