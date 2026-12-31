package compiler

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// builtTwice compiles a contract as it is and with every library function taken
// for one of its own, which keeps its parameters.
func builtTwice(t *testing.T, src string, version int) (with, without *Artifact) {
	t.Helper()
	for _, a := range []**Artifact{&with, &without} {
		app, err := front.Compile("c.go", []byte(src), nil, avm.For(version), nil, nil)
		if err != nil {
			t.Fatal(err, src)
		}
		if a == &without {
			seen := map[*ir.Func]bool{}
			var visit func(f *ir.Func)
			visit = func(f *ir.Func) {
				if f == nil || seen[f] {
					return
				}
				seen[f], f.Library = true, false
				for _, b := range f.Blocks {
					for _, in := range b.Code {
						visit(in.Callee)
					}
				}
			}
			visit(app.Approval)
			visit(app.Clear)
		}
		if *a, err = BuildApp("c.go", []byte(src), app, Options{AVM: version}); err != nil {
			t.Fatal(err, src)
		}
	}
	return with, without
}

// bounds returns the cost bounds of the whole programs and of the routes.
func bounds(t *testing.T, a *Artifact) (all []int) {
	t.Helper()
	type analysis struct{ Cost any }
	var m struct {
		Resources map[string]analysis
		Routes    []struct{ Resources analysis }
	}
	if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	add := func(x analysis) {
		n, ok := x.Cost.(float64)
		if !ok {
			n = -1
		}
		all = append(all, int(n))
	}
	add(m.Resources["approval"])
	add(m.Resources["clear"])
	for _, r := range m.Routes {
		add(r.Resources)
	}
	return all
}

// A library function does without a parameter that every call gives the same
// constant.
func TestConstantParameters(t *testing.T) {
	const pays = "import \"tealgo/send\"\nvar a = Global[uint64](\"a\")\n//tealgo:method\nfunc One(x uint64) { send.Payment(txn.Sender, x, %s) }\n" +
		"//tealgo:method\nfunc Two(x uint64) { send.Payment(app.Creator, x+1, %s) }\n"
	const own = "func give(to address, amount, fee uint64) {\n\titxn.Submit(itxn.Payment{Receiver: to, Amount: amount, Fee: fee})\n}\n"
	for i, c := range []struct {
		src  string
		less bool
	}{
		{fmt.Sprintf(pays, "0", "0"), true},
		{fmt.Sprintf(pays, "none", "0") + "const none uint64 = 0\n", true},
		{fmt.Sprintf(pays, "0", "1000"), false},
		{fmt.Sprintf(pays, "0", "x"), false},
		{fmt.Sprintf(pays, "global.LatestTimestamp", "global.LatestTimestamp"), false},
		{fmt.Sprintf(pays, "0", "0") + "//tealgo:method\nfunc Three(x uint64) { send.Payment(app.Creator, x+2, x) }\n", false}, // one of three
		{strings.NewReplacer("send.Payment", "give", "import \"tealgo/send\"\n", "").Replace(fmt.Sprintf(pays, "0", "0")) + own, false},
		{fmt.Sprintf(strings.Replace(pays, "func two(x uint64) { ", "func two(x uint64) {\n\tfor range 3 {\n\t\tsend.Payment(app.Creator, 1, 0)\n\t}\n\t", 1), "0", "0"), true},
		// The body assigns both parameters, and a loop follows.
		{"import \"tealgo/math\"\n//tealgo:method\nfunc One(x uint64) uint64 { return math.GCD(x, 360) }\n//tealgo:method\nfunc Two(x uint64) uint64 { return math.GCD(x+1, 360) }\n", true},
	} {
		src := app + c.src + tail
		for _, v := range avm.Versions {
			with, without := builtTwice(t, src, v)
			if n, m := with.Size["approval"], without.Size["approval"]; n > m || (n < m) != c.less {
				t.Errorf("%d, AVM %d: %d bytes, %d with all parameters", i, v, n, m)
			}
			if !c.less && string(with.Files["approval.bin"]) != string(without.Files["approval.bin"]) {
				t.Errorf("%d, AVM %d: other bytes", i, v)
			}
			if string(with.Files["contract.arc56.json"]) != string(without.Files["contract.arc56.json"]) {
				t.Errorf("%d, AVM %d: another interface", i, v)
			}
		}
	}
	// The ledger tests run a program that changes.
	fixture, err := os.ReadFile("../stdlib/testdata/constants.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range avm.Versions {
		if with, without := builtTwice(t, string(fixture), v); with.Size["approval"]+6 > without.Size["approval"] {
			t.Errorf("the fixture has %d bytes, %d with all parameters", with.Size["approval"], without.Size["approval"])
		}
	}
	// A package of the user is no library, whatever its name.
	const path = "tealgo/shop"
	m := module("send/send.go", lib+"send\nfunc Payment(to address, amount, fee uint64) {\n\titxn.Submit(itxn.Payment{Receiver: to, Amount: amount, Fee: fee})\n}\n")
	m.Path = path
	other, err := BuildWith("c.go", []byte(app+strings.Replace(fmt.Sprintf(pays, "0", "0"), "tealgo/send", path+"/send", 1)+tail), Options{Module: m})
	if err != nil {
		t.Fatal(err)
	}
	if _, without := builtTwice(t, app+fmt.Sprintf(pays, "0", "0")+tail, avm.V14.Version); string(other.Files["approval.bin"]) != string(without.Files["approval.bin"]) {
		t.Error("a package of the user lost a parameter")
	}
	// The source map shows the constant where the function reads the parameter.
	a := mustBuild(t, app+fmt.Sprintf(pays, "0", "0")+tail)
	var rows struct {
		Instructions []struct{ Line, Start, End int }
	}
	if err := json.Unmarshal(a.Files["approval.map.json"], &rows); err != nil {
		t.Fatal(err)
	}
	lines, all := strings.Split(string(a.Files["approval.teal"]), "\n"), ""
	for _, s := range a.App.Sources {
		all += string(s.Text) + "\n"
	}
	found := false
	for _, row := range rows.Instructions {
		if row.Line > 1 && lines[row.Line-1] == "itxn_field Fee" {
			for _, r := range rows.Instructions {
				if r.Line == row.Line-1 {
					found = all[r.Start:r.End] == "Fee: fee"
				}
			}
		}
	}
	if !found {
		t.Error("the constant has another place in the source map")
	}
}

var holder = regexp.MustCompile(`\$[uab]`)

// Without its parameter a function can lose every use of a scratch slot that the
// source names. The slot stays out of reach for the values of other functions.
func TestConstantParameterKeepsSlots(t *testing.T) {
	sum, vars, next := "x", "", ""
	for i := range 20 {
		vars += fmt.Sprintf("\tv%d := x + %d\n", i, i)
		next += fmt.Sprintf("\t\tv%d = v%d*x + 1\n", i, i)
		sum += fmt.Sprintf(" ^ v%d", i)
	}
	src := app + "import \"tealgo/scratch\"\nvar total = Global[uint64](\"total\")\n"
	for i := range 3 {
		src += fmt.Sprintf("//tealgo:method\nfunc M%d() { total = scratch.LoadSelf(200) }\n", i)
	}
	a := mustBuild(t, src+"//tealgo:method\nfunc Run(x uint64) {\n"+vars+"\tfor range 3 {\n"+next+"\t}\n\ttotal = "+sum+"\n}\n"+tail)
	teal := string(a.Files["approval.teal"])
	if !strings.Contains(teal, "store 21\n") || strings.Contains(teal, "store 12\n") || strings.Contains(teal, "load 12\n") {
		t.Error(teal)
	}
}

// generated writes a contract whose methods call library functions, often with
// the same constants.
func generated(r *rand.Rand) string {
	pick := func(list ...string) string { return list[r.IntN(len(list))] }
	number := func() string {
		return pick("0", "0", "1", "7", "255", "300", "1000000", "18446744073709551615")
	}
	calls := []struct {
		call string // with places for a number, an account and bytes
		void bool
	}{
		{"math.MulDivCeil($u, $u, $u)", false}, {"math.MulDivRound($u, $u, $u)", false}, {"math.Clamp[uint64]($u, $u, $u)", false}, {"math.GCD($u, $u)", false},
		{"math.DivCeil($u, $u)", false}, {"math.AbsDiff[uint64]($u, $u)", false}, {"math.Max[uint64]($u, $u)", false}, {"math.Average($u, $u)", false}, {"math.Pow10($u)", false},
		{"fixed.DivFloor($u, $u, $u)", false}, {"fixed.DivCeil($u, $u, $u)", false}, {"fixed.MulCeil($u, $u, $u)", false}, {"fixed.Rescale($u, $u, $u, fixed.Ceil)", false},
		{"send.Payment($a, $u, $u)", true}, {"send.Asset($u, $a, $u, $u)", true}, {"guard.Payment(Group($u), $a, $a, $u)", true}, {"guard.AssetTransfer(Group($u), $a, $a, $u, $u)", true},
		{"asa.Balance($a, $u)", false}, {"asa.Transfer($u, $a, $a, $u)", true}, {"bin.ExtractUint64($b, $u)", false}, {"Btoi(crypto.SHA3_256($b)[24:])", false}, {"Btoi(bin.PadRight($b, $u)[24:32])", false}, {"Len(bin.PadLeft($b, $u))", false}, {"scratch.LoadSelf($u)", false},
	}
	r.Shuffle(len(calls), func(i, j int) { calls[i], calls[j] = calls[j], calls[i] })
	var body strings.Builder
	n := 0
	for _, c := range calls[:1+r.IntN(4)] {
		// For each argument the constant that all calls share, or none.
		same := []string{}
		for range 5 {
			same = append(same, pick("", number()))
		}
		who, data := pick("", "Zero()"), pick("", `"\x01"`, `"a text of thirty bytes or so for"`)
		for range 1 + r.IntN(4) {
			i := 0
			call := holder.ReplaceAllStringFunc(c.call, func(kind string) string {
				i++
				switch kind {
				case "$u":
					return cmp.Or(same[i-1], pick("x", "y", "x+3", "x", number()))
				case "$a":
					return cmp.Or(who, pick("txn.Sender", "app.Creator", "app.Address"))
				}
				return cmp.Or(data, pick("Itob(x)", "txn.ApplicationArgs[1]"))
			})
			if !c.void {
				call = "total = " + call
			}
			if r.IntN(4) == 0 {
				call = "for range 3 {\n\t\t" + call + "\n\t}"
			}
			fmt.Fprintf(&body, "//tealgo:method\nfunc M%d(x, y uint64) {\n\t%s\n}\n", n, call)
			n++
		}
	}
	out := app
	for _, p := range []string{"math", "fixed", "send", "guard", "asa", "bin", "crypto", "scratch"} {
		if strings.Contains(body.String(), p+".") {
			out += "import \"tealgo/" + p + "\"\n"
		}
	}
	return out + "var total = Global[uint64](\"total\")\n" + body.String() + tail
}

// A program never gets larger or dearer without a parameter. GENERATED sets how
// many contracts to try.
func TestConstantParametersNeverLose(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("GENERATED"))
	n = cmp.Or(n, 40)
	smaller, cheaper := 0, 0
	for seed := range uint64(n) {
		src := generated(rand.New(rand.NewPCG(seed, 1)))
		if seed == 0 { // many methods, which get a cheaper lookup on AVM 14
			src = app + "import \"tealgo/send\"\n"
			for i := range 30 {
				src += fmt.Sprintf("//tealgo:method\nfunc M%d(x uint64) { send.Payment(txn.Sender, x+%d, 0) }\n", i, i)
			}
			src += tail
		}
		for _, v := range avm.Versions {
			with, without := builtTwice(t, src, v)
			x, y := bounds(t, with), bounds(t, without)
			if with.Size["approval"] > without.Size["approval"] {
				t.Errorf("contract %d, AVM %d: %d bytes, %d with all parameters", seed, v, with.Size["approval"], without.Size["approval"])
			}
			for i := range x {
				if x[i] > y[i] || (x[i] < 0) != (y[i] < 0) {
					t.Errorf("contract %d, AVM %d, bound %d: %d units, %d with all parameters\n%s", seed, v, i, x[i], y[i], src)
				}
			}
			if with.Size["approval"] < without.Size["approval"] {
				smaller++
			}
			if !slices.Equal(x, y) {
				cheaper++
			}
		}
	}
	t.Logf("%d of %d programs are smaller, %d have a lower bound", smaller, 2*n, cheaper)
	if smaller < n/4 {
		t.Error("too few contracts with a constant parameter")
	}
}
