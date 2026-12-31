package compiler_test

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/internal/fix"
)

const named = `// Deposit() fills it.
//
//tealgo:app
package vault

var Total = Global[uint64]("t")
var IDs = Global[uint64]("i")

type Shop interface {
	//tealgo:method name=buy_it
	BuyIt(n uint64) uint64
	Price() uint64
}

//tealgo:create
func Create() {}

// Deposit takes a payment, and SetLimit() a number.
//
//tealgo:method
func Deposit(payment pay, shop uint64) uint64 {
	Assert(payment.Receiver == app.Address && txn.Fee >= global.MinTxnFee && txn.ApplicationArgs[0] != "")
	Assert(txn.Accounts[0] == txn.Sender || app.CallerID == app.ID)
	Total += helper()
	return Shop{ApplicationID: shop, Fee: 0}.BuyIt(1) + Shop{ApplicationID: shop, Fee: 0}.Price()
}

//tealgo:method call NoOp name=limit
func SetLimit(most uint64) { IDs = most }

func helper() uint64 { return global.Round }

//tealgo:clear
func Clear() bool { return true }
`

func TestNames(t *testing.T) {
	built, err := compiler.BuildWith("a.go", []byte(named), compiler.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Desc    string
		Methods []struct{ Name, Desc string }
		State   struct {
			Keys struct{ Global map[string]any }
		}
	}
	if err := json.Unmarshal(built.Files["contract.arc56.json"], &c); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range c.Methods {
		names = append(names, m.Name)
	}
	if got := strings.Join(names, " "); got != "create deposit limit" {
		t.Error("methods", got)
	}
	if c.Desc != "deposit() fills it." || c.Methods[1].Desc != "deposit takes a payment, and limit() a number." {
		t.Errorf("descriptions %q, %q", c.Desc, c.Methods[1].Desc)
	}
	if k := c.State.Keys.Global; len(k) != 2 || k["total"] == nil || k["IDs"] == nil {
		t.Error("state", k)
	}
	var m struct{ Language any }
	if err := json.Unmarshal(built.Files["manifest.json"], &m); err != nil || m.Language != compiler.Language {
		t.Error("language", m.Language, err)
	}
}

// Each change of the source gives an error that names the repair.
func TestNameErrors(t *testing.T) {
	repairs := 0
	for _, c := range []struct{ old, new, want string }{
		{"//tealgo:app\n", "//tealgo:app version=2\n", "3:1: E_DIRECTIVE: this file has the form of the preview, and tealgo fix FILE rewrites it to that of today"},
		{"//tealgo:app\n", "//tealgo:app version=1\n", "3:1: E_DIRECTIVE: this file is of a language before TealGo 0.9 that is no longer built, write it in the forms of today"},
		{"//tealgo:app\n", "//tealgo:app version=0.9\n", "3:1: E_DIRECTIVE: leave version=0.9 out, a file of TealGo 0.9 names no version"},
		{"//tealgo:app\n", "//tealgo:app version=3 global=1,1\n", "3:1: E_DIRECTIVE: this compiler builds TealGo 0.9, which names no version, and not version 3"},
		{"//tealgo:app\n", "//tealgo:app version=12\n", "3:1: E_DIRECTIVE: this compiler builds TealGo 0.9, which names no version, and not version 12"},
		{"func Create", "func create", "16:6: E_NAME: a function with a directive has a capital letter: name it Create, which clients still call create"},
		{"func Create", "func _create", "E_NAME: a function with a directive has a capital letter: name it Create and write //tealgo:create name=_create, so that clients still call it _create"},
		{"func Clear", "func clear", "E_NAME: a function with a directive has a capital letter: name it Clear"},
		{"func SetLimit", "func setLimit", "E_NAME: a function with a directive has a capital letter: name it SetLimit"},
		{"//tealgo:method\nfunc Deposit", "//tealgo:readonly\nfunc _deposit", "E_NAME: a function with a directive has a capital letter: name it Deposit and write //tealgo:readonly name=_deposit, so that clients still call it _deposit"},
		{"helper", "Helper", "E_NAME: Helper has a capital letter, but clients cannot call it: name it helper, or put //tealgo:method in front of it"},
		{"helper", "IDOf", "E_NAME: IDOf has a capital letter, but clients cannot call it: name it idOf, or put //tealgo:method in front of it"},
		{"func Deposit", "func IDOf", "E_ABI: two capitals at the start of IDOf do not tell what clients call it: write //tealgo:method name=IDOf, or another name behind name="},
		{"\tPrice()", "\tprice()", "E_NAME: a method of an interface has a capital letter: name it Price"},
		{"\tPrice()", "\t_price()", "E_NAME: a method of an interface has a capital letter: name it Price with //tealgo:method name=_price on the line before"},
		{"Price()", "NFTPrice()", "E_ABI: two capitals at the start of NFTPrice do not tell what clients call it: write //tealgo:method name=NFTPrice, or another name behind name="},
		{"\tPrice()", "\t//tealgo:readonly\n\tPrice()", "E_DIRECTIVE: a method of an interface has at most one directive, //tealgo:method name=NAME"},
		{"app.Address", "app.Address()", "E_NAME: app has fields and no functions: write app.Address"},
		{"app.Address", "AppAddress()", "E_NAME: AppAddress is no function: write app.Address"},
		{"app.Address", "global.CurrentApplicationAddress", "E_NAME: global has no field CurrentApplicationAddress: write app.Address"},
		{"app.CallerID", "global.CallerApplicationID", "E_NAME: global has no field CallerApplicationID: write app.CallerID"},
		{"txn.Fee", "txn.Fee()", "E_NAME: txn has fields and no functions: write txn.Fee"},
		{"txn.Fee", "txn.LastLog", "E_TYPE: LastLog is an effect, and those of a transaction can be read only after it, as in Group(i).LastLog"},
		{"txn.ApplicationArgs[0]", "txn.Arg(0)", "E_NAME: txn has fields and no functions: write txn.ApplicationArgs[0]"},
		{"txn.ApplicationArgs[0]", "Arg(0)", "E_NAME: Arg is no function: write txn.ApplicationArgs[0]"},
		{"txn.Sender ||", "avm.Sender() ||", "E_NAME: Sender is no function: write txn.Sender"},
		{"txn.Sender", "global.ZeroAddress", "E_NAME: global has no field ZeroAddress: write Zero()"},
		{"global.MinTxnFee", "Global(MinTxnFee)", "E_NAME: Global is no function: write global.MinTxnFee"},
		{"global.MinTxnFee", "MinTxnFee", "E_NAME: MinTxnFee is not declared: write global.MinTxnFee"},
		{"global.Round", "Now()", "E_NAME: Now is no function: write global.LatestTimestamp"},
		{"global.Round", "Budget()", "E_NAME: Budget is no function: write global.OpcodeBudget"},
		{"global.Round", "txn.ArgCount()", "E_NAME: txn has fields and no functions: write txn.NumAppArgs"},
		{"payment.Receiver", "Field(payment, Receiver)", "E_NAME: Field is no function: write payment.Receiver"},
		{"txn.ApplicationArgs[0]", "Element(payment, ApplicationArgs, 0)", "E_NAME: Element is no function: write payment.ApplicationArgs[0]"},
		{"txn.Sender", "txn.Sender()", "E_NAME: txn has fields and no functions: write txn.Sender"},
		{"app.ID", "AppID()", "E_NAME: AppID is no function: write app.ID"},
		{"app.CallerID", "Global(CallerApplicationID)", "E_NAME: Global is no function: write app.CallerID"},
		{"global.Round", "global.Round()", "E_NAME: global has fields and no functions: write global.Round"},
		{"global.Round", "Global(LatestTimestamp)", "E_NAME: Global is no function: write global.LatestTimestamp"},
		{"global.Round", "GroupSize()", "E_NAME: GroupSize is no function: write global.GroupSize"},
		{"Total += helper()", "Total += Deposit(payment, 1) + helper()", "E_ROUTE: entry Deposit cannot be called"},
		{"type Shop interface", "type Deposit struct{ Amount uint64 }\n\ntype Shop interface", "E_NAME: Deposit is already declared: it is a type, declared on line 9. Name the method DoDeposit, or any other name with a capital letter, and write //tealgo:method name=deposit, so that clients call it deposit"},
	} {
		if strings.Count(named, c.old) < 1 {
			t.Fatalf("%q is not in the source", c.old)
		}
		_, err := compiler.BuildWith("a.go", []byte(strings.ReplaceAll(named, c.old, c.new)), compiler.Options{})
		if err == nil || !strings.HasSuffix(strings.SplitN(err.Error(), "\n", 2)[0], c.want) {
			t.Errorf("%s: got %v\nwant %s", c.new, err, c.want)
		}
		if src := repaired(t, strings.ReplaceAll(named, c.old, c.new), c.new); src != "" {
			repairs++
		} else {
			t.Log("no repair:", c.want)
		}
	}
	t.Log("repairs that build:", repairs)
	if repairs < 30 {
		t.Errorf("only %d repairs", repairs)
	}
}

var (
	rename  = regexp.MustCompile(`: name it (\w+)(?: (?:and write|with) (//tealgo:\S+(?: \S+)*?)(?:,| on the line)|)`)
	split   = regexp.MustCompile(`\. Name the method (\w+), or .*? and write (//tealgo:.*?), so that`)
	route   = regexp.MustCompile(`: write (//tealgo:method .*?), or another name`)
	instead = regexp.MustCompile(`: write (.*)$`)
)

// repaired does what the messages say, one after the other, until the source
// builds. It is empty for a mistake without a repair.
func repaired(t *testing.T, src, expression string) string {
	t.Helper()
	for range 12 {
		_, err := compiler.BuildWith("a.go", []byte(src), compiler.Options{})
		if err == nil {
			return src
		}
		var list front.Errors
		if !errors.As(err, &list) {
			t.Fatal(err)
		}
		e := list[0]
		lines := strings.Split(src, "\n")
		line := lines[e.Line-1]
		// at puts a directive before a line, or in place of the one there.
		at := func(n int, directive string) {
			indent := lines[n][:len(lines[n])-len(strings.TrimLeft(lines[n], "\t"))]
			if strings.HasPrefix(strings.TrimSpace(lines[n-1]), "//tealgo:") {
				lines[n-1] = indent + directive
			} else {
				lines = slices.Insert(lines, n, indent+directive)
			}
		}
		word := regexp.MustCompile(`^\w+`).FindString(line[e.Col-1:])
		if m := split.FindStringSubmatch(e.Reason); m != nil {
			n := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "func "+word+"(") })
			lines[n] = strings.Replace(lines[n], word, m[1], 1)
			at(n, m[2])
		} else if m := route.FindStringSubmatch(e.Reason); m != nil {
			n := e.Line - 1
			if strings.HasPrefix(line, "//") {
				n++
			}
			at(n, m[1])
		} else if m := rename.FindStringSubmatch(e.Reason); m != nil {
			if m[2] != "" {
				at(e.Line-1, m[2])
			}
			lines = strings.Split(regexp.MustCompile(`\b`+word+`\(`).ReplaceAllString(strings.Join(lines, "\n"), m[1]+"("), "\n")
		} else if strings.Contains(e.Reason, "tealgo fix FILE") {
			out, err := fix.File("a.go", []byte(src), fix.Options{})
			if err != nil {
				t.Fatal(err)
			}
			lines = strings.Split(string(out), "\n")
		} else if m := instead.FindStringSubmatch(e.Reason); m != nil {
			expression = strings.TrimSuffix(expression, " ||")
			lines = strings.Split(strings.ReplaceAll(src, expression, m[1]), "\n")
		} else {
			return ""
		}
		if next := strings.Join(lines, "\n"); next != src {
			src = next
			continue
		}
		t.Errorf("the repair changes nothing: %v", err)
		return ""
	}
	t.Errorf("no end of the repairs of %s:\n%s", expression, src)
	return ""
}

// A text that mixes the two forms gets one hint and not a list.
func TestNamesOfPreview(t *testing.T) {
	text := strings.NewReplacer("func Deposit", "func deposit", "txn.Sender", "txn.Sender()").Replace(named)
	_, err := compiler.BuildWith("a.go", []byte(text), compiler.Options{})
	want := "a.go:3:1: E_DIRECTIVE: this file has the form of the preview, and tealgo fix FILE rewrites it to that of today"
	if err == nil || err.Error() != want {
		t.Errorf("got %v", err)
	}
	out, err := fix.File("a.go", []byte(text), fix.Options{})
	if err != nil || string(out) != named {
		t.Errorf("rewritten to\n%s %v", out, err)
	}
}

// The short directives take the options of the long one.
func TestShortDirectives(t *testing.T) {
	const top = "//tealgo:app\npackage p\n\n"
	const rest = "func Run() uint64 { return 5 }\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	for _, c := range [][2]string{
		{"method name=x", "method call NoOp name=x"},
		{"method readonly", "method call NoOp readonly"},
		{"method trailing=ignore", "method call NoOp trailing=ignore"},
		{"method name=x trailing=ignore readonly", "method call NoOp name=x trailing=ignore readonly"},
		{"readonly name=x", "method call NoOp name=x readonly"},
		{"readonly name=x trailing=ignore", "method call NoOp name=x trailing=ignore readonly"},
		{"create name=set_up", "method create NoOp name=set_up"},
		{"create name=run", "create"},
	} {
		a, err := compiler.Build("a.go", []byte(top+"//tealgo:"+c[0]+"\n"+rest))
		b, other := compiler.Build("a.go", []byte(top+"//tealgo:"+c[1]+"\n"+rest))
		if err != nil || other != nil {
			t.Fatal(c, err, other)
		}
		for _, file := range []string{"approval.bin", "contract.arc56.json"} {
			x, y := a.Files[file], b.Files[file]
			if file != "approval.bin" {
				x, y = hash.ReplaceAll(x, nil), hash.ReplaceAll(y, nil)
			}
			if string(x) != string(y) {
				t.Errorf("%s: another %s\n%s\n%s", c[0], file, x, y)
			}
		}
	}
	for _, c := range [][2]string{
		{"method ", "unknown or malformed directive"},
		{"method name=", "invalid wire name"},
		{"method  name=x", "unknown or misordered method option"},
		{"method name=x ", "unknown or misordered method option"},
		{"method readonly name=x", "unknown or misordered method option"},
		{"method OptIn", "unknown or misordered method option"},
		{"readonly readonly", "unknown or misordered method option"},
		{"readonly name=x readonly", "unknown or misordered method option"},
		{"readonly call NoOp", "unknown or malformed directive"},
		{"create name=", "invalid wire name"},
		{"create name=9", "invalid wire name"},
		{"create ", "unknown or malformed directive"},
		{"create  name=x", "unknown or malformed directive"},
		{"create name=x ", "unknown or misordered method option"},
		{"create readonly", "unknown or malformed directive"},
		{"create trailing=ignore", "unknown or malformed directive"},
		{"create NoOp name=x", "unknown or malformed directive"},
		{"create name=x trailing=ignore", "//tealgo:create takes no option besides name=NAME, any other needs //tealgo:method create NoOp name=x trailing=ignore"},
		{"create name=x readonly", "//tealgo:create takes no option besides name=NAME, any other needs //tealgo:method create NoOp name=x readonly"},
	} {
		want := "a.go:4:1: E_DIRECTIVE: " + c[1]
		if _, err := compiler.Build("a.go", []byte(top+"//tealgo:"+c[0]+"\n"+rest)); err == nil || err.Error() != want {
			t.Errorf("%q\n got %v\nwant %s", c[0], err, want)
		}
	}
}

var hash = regexp.MustCompile(`"sourceSHA256": *"[0-9a-f]+"`)
