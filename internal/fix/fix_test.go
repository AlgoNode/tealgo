package fix

import (
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	_ "github.com/AlgoNode/tealgo/internal/nofallback"
)

const before = `// A shop.
//
//tealgo:app version=2 extra=1
package shop

var total = Global[uint64]("total")

// Other is a shop as well.
type Other interface {
	// buy buys.
	buy(n uint64) uint64
	_rate() uint64
	IDOf(a address) uint64
}

type Transfer struct{ Amount uint64 }

//tealgo:create
func create() {}

// deposit takes a payment. Then deposit keeps it, see setLimit and
// txn.Sender(), Global(MinTxnFee).
//
//tealgo:method
func deposit(payment pay) uint64 {
	Assert(payment.Receiver == app.Address()) // not Field(payment, Fee)
	Assert(txn.Sender() == Creator() && avm.Sender() != Zero())
	total += Field(payment, Amount) + Len(Element(payment, ApplicationArgs, 0))
	return Global(MinTxnFee) + global.Round() + Now() + Helper(txn.Arg(txn.ArgCount()-1))
}

func Helper(x bytes) uint64 { return Len(x) }

// The limit.
//
//tealgo:method call NoOp
func setLimit(other uint64) {
	Assert(Other{ApplicationID: other, Fee: 0}.buy(1) > 0 && Other{ApplicationID: other, Fee: 0}.IDOf(txn.Sender()) > 0)
	Log(Selector(Other._rate) + Selector(setLimit))
}

//tealgo:method
func transfer() { Emit(Transfer{Amount: 1}) }

//tealgo:readonly
func TOTAL() uint64 { return total }

//tealgo:clear
func clear() bool { return true }
`

const after = `// A shop.
//
//tealgo:app extra=1
package shop

var total = Global[uint64]("total")

// Other is a shop as well.
type Other interface {
	// Buy buys.
	Buy(n uint64) uint64
	//tealgo:method name=_rate
	Rate() uint64
	//tealgo:method name=IDOf
	IDOf(a address) uint64
}

type Transfer struct{ Amount uint64 }

//tealgo:create
func Create() {}

// Deposit takes a payment. Then deposit keeps it, see SetLimit and
// txn.Sender, global.MinTxnFee.
//
//tealgo:method
func Deposit(payment pay) uint64 {
	Assert(payment.Receiver == app.Address) // not Field(payment, Fee)
	Assert(txn.Sender == app.Creator && txn.Sender != Zero())
	total += payment.Amount + Len(payment.ApplicationArgs[0])
	return global.MinTxnFee + global.Round + global.LatestTimestamp + helper(txn.ApplicationArgs[txn.NumAppArgs-1])
}

func helper(x bytes) uint64 { return Len(x) }

// The limit.
//
//tealgo:method call NoOp
func SetLimit(other uint64) {
	Assert(Other{ApplicationID: other, Fee: 0}.Buy(1) > 0 && Other{ApplicationID: other, Fee: 0}.IDOf(txn.Sender) > 0)
	Log(Selector(Other.Rate) + Selector(SetLimit))
}

//tealgo:method name=transfer
func DoTransfer() { Emit(Transfer{Amount: 1}) }

//tealgo:readonly name=TOTAL
func TOTAL() uint64 { return total }

//tealgo:clear
func Clear() bool { return true }
`

func fixed(t *testing.T, name, text string, options Options) string {
	t.Helper()
	out, err := File(name, []byte(text), options)
	if err != nil {
		t.Fatal(err)
	}
	again, err := File(name, out, options)
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(out) {
		t.Errorf("a second run changes\n%s\nto\n%s", out, again)
	}
	return string(out)
}

func same(t *testing.T, got, want string) {
	t.Helper()
	a, b := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			t.Errorf("line %d is\n%s\nand not\n%s", i+1, a[i], b[i])
		}
	}
	if len(a) != len(b) {
		t.Errorf("%d lines and not %d:\n%s", len(a), len(b), got)
	}
}

func TestSource(t *testing.T) {
	same(t, fixed(t, "shop.go", before, Options{}), after)
	if _, err := compiler.BuildWith("shop.go", []byte(after), compiler.Options{}); err != nil {
		t.Error(err)
	}
}

// Sources of today stay as they are, and those of a version that nothing
// rewrites are refused.
func TestUntouched(t *testing.T) {
	same(t, fixed(t, "b.go", after, Options{Strings: true}), after)
	for number, reason := range map[string]string{"1": "a language before TealGo 0.9", "3": "version=3 is not known"} {
		first := strings.Replace(before, "version=2", "version="+number, 1)
		for name, text := range map[string]string{
			"a.go": first,
			"c.md": "Text.\n\n```go\n" + first + "```\n",
			"d.go": "package x\n\nconst source = `" + strings.ReplaceAll(first, "`", "") + "`\n",
		} {
			if _, err := File(name, []byte(text), Options{}); err == nil || !strings.Contains(err.Error(), reason) {
				t.Errorf("%s: %v, want %s", name, err, reason)
			}
		}
	}
}

func TestMarkdown(t *testing.T) {
	text := "`txn.Sender()` and `app.ID()` in prose of `//tealgo:app version=2 extra=1`.\n\n```go\n//tealgo:app version=2\npackage a\n\n//tealgo:method\nfunc get() uint64 { return Now() }\n```\n\n" +
		"```go\n//tealgo:readonly\nfunc sum(a uint64) uint64 { return a + Round() }\n\n//tealgo:method\nfunc sum(a uint64) {}\n```\n\n" +
		"```go\nfunc TestGet(t *testing.T) { app.Address() }\n```\n\n```sh\nfunc clear\n```\n"
	want := "`txn.Sender` and `app.ID()` in prose of `//tealgo:app extra=1`.\n\n```go\n//tealgo:app\npackage a\n\n//tealgo:method\nfunc Get() uint64 { return global.LatestTimestamp }\n```\n\n" +
		"```go\n//tealgo:readonly\nfunc Sum(a uint64) uint64 { return a + global.Round }\n\n//tealgo:method\nfunc Sum(a uint64) {}\n```\n\n" +
		"```go\nfunc TestGet(t *testing.T) { app.Address() }\n```\n\n```sh\nfunc clear\n```\n"
	same(t, fixed(t, "a.md", text, Options{}), want)
}

func TestStrings(t *testing.T) {
	text := "package a\n\nconst head = \"//tealgo:app version=2\\npackage a\\n\"\n\nvar one = head + \"//tealgo:clear\\nfunc clear() {}\\n\" + `\n//tealgo:method\nfunc get(s string) bytes { return txn.Arg(0) + \"a\\n\" }\n`\n\n" +
		"var part = \"Assert(txn.Sender() == \\\"a\\\")\"\n"
	text += "\nvar more = \"//tealgo:router\\n\" + wires + \"func approve() bool {\\n//tealgo:\" + mark + \"\\nfunc run() {}\"\n"
	want := "package a\n\nconst head = \"//tealgo:app\\npackage a\\n\"\n\nvar one = head + \"//tealgo:clear\\nfunc Clear() {}\\n\" + `\n//tealgo:method\nfunc Get(s string) bytes { return txn.ApplicationArgs[0] + \"a\\n\" }\n`\n\n" +
		"var part = \"Assert(txn.Sender == \\\"a\\\")\"\n" +
		"\nvar more = \"//tealgo:router\\n\" + wires + \"func Approve() bool {\\n//tealgo:\" + mark + \"\\nfunc Run() {}\"\n"
	same(t, fixed(t, "a_test.go", text, Options{Strings: true}), want)
	// Without the option only a string with its own directive changes.
	same(t, fixed(t, "a_test.go", text, Options{}), strings.Replace(text, " version=2", "", 1))
}

func TestTable(t *testing.T) {
	const old = "family,pc,site,why\n# txn.Arg(0) of the original\nshop,12,txn.Arg(0),\nshop,14,\"Btoi(txn.Arg(1)), \"\"txn.Sender()\"\"\",never\nshop,\"15\",x,\nshop,17,txn.Arg(i + 1),\nshop,16,\"f(\n\tNow())\",\n"
	const want = "family,pc,site,why\n# txn.Arg(0) of the original\nshop,12,txn.ApplicationArgs[0],\nshop,14,\"Btoi(txn.ApplicationArgs[1]), \"\"txn.Sender()\"\"\",never\nshop,\"15\",x,\nshop,17,txn.ApplicationArgs[i+1],\nshop,16,\"f(\n\tglobal.LatestTimestamp)\",\n"
	for _, text := range []string{old, want} {
		if got, err := File("m1/pilots.csv", []byte(text), Options{}); err != nil || string(got) != want {
			t.Fatalf("%v\n%s", err, got)
		}
	}
}

// The complement of a number was one of a uint64 in a function of the preview.
func TestComplement(t *testing.T) {
	const old = "//tealgo:app version=2\npackage a\n\nconst low = ^1 & 7\n\nconst (\n\ta = ^2 % 9 + 8\n)\n\nfunc f(x uint64) uint64 {\n\tconst b = ^3 & 7\n\treturn x&^1 ^ 2 ^ ^4 | (^'a') | ^x&^uint64(5)\n}\n"
	want := strings.NewReplacer(" version=2", "", "^4", "^uint64(4)", "(^'a')", "(^uint64('a'))").Replace(old)
	same(t, fixed(t, "a.go", old, Options{}), want)
}

// A loop that declared nothing gets its form in Go.
func TestLoopWithoutName(t *testing.T) {
	const top, end = "package p\n\n//tealgo:method\nfunc Run() {\n\tfor ", " range 3 {\n\t\tLog(\"_ := range\")\n\t}\n}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	for _, head := range []string{"//tealgo:app version=2\n", "//tealgo:app\n"} {
		top := strings.Replace(top, "Run", map[bool]string{true: "run", false: "Run"}[strings.Contains(head, "=")], 1)
		got, err := File("p.go", []byte(head+top+"_ :="+end), Options{})
		if want := "//tealgo:app\n" + strings.TrimSuffix(strings.Replace(top, "run", "Run", 1), " ") + end; err != nil || string(got) != want {
			t.Fatalf("%v\n%s", err, got)
		}
	}
}

// The type of a template moves to its call, in each kind of file. A template
// without a type and the values for another program stay.
// The functions of tealgo/guard take a transaction and no place.
func TestMembers(t *testing.T) {
	const top = "//tealgo:app\npackage p\n\nimport \"tealgo/guard\"\n\n"
	for _, c := range [][3]string{
		{"payment pay, i uint64", "guard.Payment(payment.GroupIndex, a, b, 1)", "guard.Payment(payment, a, b, 1)"},
		{"payment, second pay", "guard.NoRekey(second.GroupIndex /* two */)", "guard.NoRekey(second /* two */)"},
		{"payment, second pay", "guard.NoRekey(payment.GroupIndex)", "guard.NoRekey(payment)"},
		{"", "guard.NoRekey(txn.GroupIndex)", "guard.NoRekey(txn)"},
		{"", "guard.NoRekey(0)", "guard.NoRekey(Group(0))"},
		{"i uint64", "guard.NoRekey(i)", "guard.NoRekey(Group(i))"},
		{"i uint64", "guard.AssetTransfer(txn.GroupIndex-1, a, b, 1, f(i, 2))", "guard.AssetTransfer(Group(txn.GroupIndex-1), a, b, 1, f(i, 2))"},
		{"", "guard.NoRekey(place(1, 2)[3])", "guard.NoRekey(Group(place(1, 2)[3]))"},
		{"r Row", "guard.NoRekey(r.GroupIndex)", "guard.NoRekey(Group(r.GroupIndex))"},
		{"", "guard.NoRekey(Group(1).GroupIndex)", "guard.NoRekey(Group(Group(1).GroupIndex))"},
		// Those of today.
		{"payment pay", "guard.NoRekey(payment)", ""},
		{"", "guard.NoRekey(txn)", ""},
		{"i uint64", "guard.NoRekey(Group(i))", ""},
		{"i uint64", "guard.NoRekey(avm.Group(i + 1))", ""},
		{"i uint64", "h := Group(i)\n\tguard.NoRekey(h)", ""},
		{"i uint64", "x.guard.NoRekey(i)", ""},
		{"i uint64", "guard.Other(i)", ""},
	} {
		text := func(body string) string {
			return top + "func f(" + c[0] + ") {\n\t" + body + "\n}\n"
		}
		now := c[2]
		if now == "" {
			now = c[1]
		}
		same(t, fixed(t, "p.go", text(c[1]), Options{}), text(now))
		same(t, fixed(t, "p.go", text(now), Options{}), text(now))
	}
	other := strings.Replace(top, "tealgo/guard", "example.org/guard", 1) + "func f(i uint64) { guard.NoRekey(i) }\n"
	same(t, fixed(t, "p.go", other, Options{}), other)
	same(t, fixed(t, "p.go", strings.Replace(top, "\"tealgo", "g \"tealgo", 1)+"func f(i uint64) { g.NoRekey(i) }\n", Options{}), strings.Replace(top, "\"tealgo", "g \"tealgo", 1)+"func f(i uint64) { g.NoRekey(Group(i)) }\n")
	same(t, fixed(t, "a.md", "```go\nguard.Payment(txn.GroupIndex-1, a, b, 2)\n```\n", Options{}), "```go\nguard.Payment(Group(txn.GroupIndex-1), a, b, 2)\n```\n")
}

func TestTemplates(t *testing.T) {
	const old = "//tealgo:app\npackage p\n\ntype Role uint8\n\nconst fee uint64 = Template(\"FEE\") // the fee\n\nconst (\n\topen    bool  = avm.Template(\"OPEN\")\n\tkey     bytes = Template(\"KEY\") // key\n" +
		"\trolling Role  = Template(\n\t\t\"ROLE\")\n\ta, b uint64 = Template(\"A\"), Template(\"B\")\n\tx    uint64 = 5\n\tc, d uint64 = Template(\"C\"), 7\n\tmine        = Template(\"E\")\n\tto = Template[address](\"TO\")\n)\n\n" +
		"var child = Program(\"x.go\", Template(\"FEE\", fee), avm.Template(\"TO\", to))\n"
	const want = "//tealgo:app\npackage p\n\ntype Role uint8\n\nconst fee = Template[uint64](\"FEE\") // the fee\n\nconst (\n\topen    = avm.Template[bool](\"OPEN\")\n\tkey     = Template[bytes](\"KEY\") // key\n" +
		"\trolling = Template[Role](\n\t\t\"ROLE\")\n\ta, b = Template[uint64](\"A\"), Template[uint64](\"B\")\n\tx    uint64 = 5\n\tc, d uint64 = Template(\"C\"), 7\n\tmine        = Template(\"E\")\n\tto = Template[address](\"TO\")\n)\n\n" +
		"var child = Program(\"x.go\", Template(\"FEE\", fee), avm.Template(\"TO\", to))\n"
	same(t, fixed(t, "a.go", old, Options{}), want)
	same(t, fixed(t, "a.md", "Text.\n\n```go\n"+old+"```\n\n`const fee uint64 = Template(\"FEE\")`\n", Options{}), "Text.\n\n```go\n"+want+"```\n\n`const fee uint64 = Template(\"FEE\")`\n")
	same(t, fixed(t, "a_test.go", "package a\n\nconst one = \"const a uint64 = Template(\\\"A\\\")\\n\"\n", Options{Strings: true}), "package a\n\nconst one = \"const a = Template[uint64](\\\"A\\\")\\n\"\n")
}
