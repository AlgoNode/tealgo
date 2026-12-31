package compiler

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The tests of the static checks see each of these mistakes in the analysis.
// Each copy compiles once more, so this runs only with VET_BROKEN=1.
func TestVetBrokenCopies(t *testing.T) {
	if os.Getenv("VET_BROKEN") == "" {
		t.Skip("set VET_BROKEN=1")
	}
	for _, c := range []struct{ name, file, old, new string }{
		{"control", "vet.go", "// checked is one entry", "// checked is an entry"},
		{"any test of a receiver", "vet.go", "if bad[n.to[n.odd]] {", "if false {"},
		{"no test counts", "vet.go", "case n.risks&risk == 0:", "case true:"},
		{"a test on one way counts", "vet.go", "case !slices.ContainsFunc(n.to, func(o *test) bool { return !bad[o] }):", "case slices.ContainsFunc(n.to, func(o *test) bool { return bad[o] }):"},
		{"a size checks an asset", "vet.go", "t.risks & (w.inputs | w.settles); w", "t.risks & w.inputs; w"},
		{"unequal is refused", "vet.go", "t, n.odd = t.args[0], yes", "t, n.odd = t.args[0], no"},
		{"before the place only", "vet.go", "bad := reach(before, within(nodes, after[risk]), risk)", "bad := reach(before, nodes, risk)"},
		{"after the place only", "vet.go", "if bad[x.entry] {", "if len(bad) > 0 {"},
		{"a size checks an address", "influence.go", "risks = x.watch.ordered(a) | x.watch.ordered(b)", "_ = x"},
		{"no payment settles", "vet.go", "if p.paid {", "if false {"},
		{"zero payouts", "vet.go", "!amount.is(0) && ", ""},
		{"payout to the sender", "vet.go", ` && to != p.scratch["Sender"]`, ""},
		{"payout without balance", "vet.go", "		return args[0].risky()\n	case \"box_extract\"", "		return nil\n	case \"box_extract\""},
		{"caller risk of inputs", "vet.go", "note(localAccount, caller|a.risks)", "note(localAccount, a.risks)"},
		{"checked address of a payout", "vet.go", "needs: caller | a.risks, paid: true})", "needs: caller, paid: true})"},
		{"asset of the group", "vet.go", `if a.field == "AssetAmount" {`, "if false {"},
		{"receiver of assets", "vet.go", `"AssetAmount": "AssetReceiver"}`, `"AssetAmount": "Receiver"}`},
		{"use of a receiver", "vet.go", "n.met |= a.risks & w.settles", "_ = a"},
		{"only the first member", "vet.go", "b := w.bit(in.Imm[0], args[0])", "b := w.bit(in.Imm[0])"},
		{"close to the caller's choice", "vet.go", `case "CloseRemainderTo", "AssetCloseTo", "RekeyTo":`, `case "CloseRemainderTo":`},
		{"zero fee", "vet.go", "case len(args) > 0 && args[0].is(0):", "case false:"},
		{"chosen fee", "vet.go", "case len(args) > 0 && args[0].risks&w.inputs != 0:", "case false:"},
		{"constant caller", "vet.go", "o.word.Data == zeroAddress.Data", "o.word.Data == \"\""},
		{"constant key", "vet.go", " && args[key].word != nil {", " {"},
		{"computed value", "vet.go", "if v := w.read(args[len(args)-1]); v != nil && v.risks&w.inputs != 0", "if v := args[len(args)-1]; v.risks&w.inputs != 0"},
		{"rounding down", "vet.go", "d.args[len(d.args)-1] != args[1-i]", "i < 2"},
		{"halves", "vet.go", "if ones == 1 {", "if false {"},
		{"product before a division", "vet.go", "slices.ContainsFunc(t.args[:len(t.args)-1], (*term).product)", "false"},
		{"skipped helper", "vet.go", "if !dull || layoutCheck(f) {", "if dull || layoutCheck(f) {"},
		{"large division", "vet.go", `[]string{"/", "b/", "divw", "divmodw"}`, `[]string{"/", "divw", "divmodw"}`},
		{"updates", "vet.go", "map[int]string{4: openUpdate, 5: openDelete}", "map[int]string{5: openDelete}"},
		{"deletions", "vet.go", "map[int]string{4: openUpdate, 5: openDelete}", "map[int]string{4: openUpdate}"},
		{"one action for all", "vet.go", `case op == "txn" && in.Imm[0] == "OnCompletion" && w.action >= 0:`, "case false:"},
		{"router with a method", "vet.go", "if e.router && run.method == nil && !run.only {", "if e.router && run.method == nil {"},
		{"method of a router", "vet.go", "known = a.selectors()", "known = nil"},
		{"place in a helper of the library", "vet.go", "for i := len(p.frames) - 1; i > 0; i-- {", "for i := 0; i > 0; i-- {"},
		{"creation", "vet.go", "!run.creates && !e.signs {", "e.signs {"},
		{"certain in a large entry", "vet.go", "Hint: text.hint || coarse", "Hint: text.hint"},
		{"exception after the place", "allow.go", "f.span.Start < x.of.End", "true"},
		{"exception before the place", "allow.go", "x.of.Start <= f.span.Start && ", ""},
		{"exception of any rule", "allow.go", "x.rule == f.ID && ", ""},
		{"unused exceptions", "allow.go", "if x.own && !x.used {", "if false {"},
		{"unused exceptions of packages", "allow.go", "if x.own && !x.used {", "if !x.used {"},
		{"empty reason", "allow.go", `strings.TrimSpace(reason) == ""`, "m == nil && reason == \"\""},
		{"unknown rule", "allow.go", "; !ok {", "; false && !ok {"},
		{"two reads are one value", "influence.go", "key = append(key, '~')", "_ = key"},
		{"way without local state", "asks.go", "return result{0, true}", "return result{1, true}"},
		{"local state on both ways", "vet.go", "&& !can[n.to[2-n.clear]] {", "{"},
		{"state of the application", "asks.go", `return free && !t.args[0].is(0)`, "return free"},
		{"state of a fixed application", "asks.go", `return free && !t.args[0].is(0)`, "return !t.args[0].is(0)"},
		{"payment is a call", "asks.go", `if c := p.scratch["callee"]; c != nil {`, `if c := p.scratch["Receiver"]; c != nil {`},
		{"difference of two reads", "asks.go", " && !t.has(func(t *term) bool { return t.outside(free) && t.vague })", ""},
		{"assets that differ", "asks.go", `return w.bit("same", b, a)`, "return 0"},
		{"known assets", "asks.go", `|w.bit("checked", a)|w.bit("checked", b)`, ""},
		{"one asset twice", "asks.go", "b != nil && b != a && ", "b != nil && "},
		{"message with a name", "asks.go", "len(t.args) == 0 && t.word == nil || t.risks&caller != 0", "t.risks&caller != 0"},
		{"message of the caller", "asks.go", "len(t.args) == 0 && t.word == nil || t.risks&caller != 0", "len(t.args) == 0 && t.word == nil && t.risks&caller == 0"},
		{"message used once", "asks.go", "n.met |= used", "_ = used"},
		{"asset for a payment", "asks.go", "needs: caller | a.risks, paid: true})", "needs: caller | a.risks})"},
		{"asset of the caller's choice", "asks.go", "(m == nil || m.is(0)) && w.input(a)", "(m == nil || m.is(0))"},
		{"box of the caller", "asks.go", "args[len(args)-1].risks&w.inputs != 0 && args[len(args)-1].risks&caller == 0", "true"},
		{"box of a known owner", "asks.go", "rule: openBoxDelete, span: p.shown(in), needs: caller", "rule: openBoxDelete, span: p.shown(in), needs: 0"},
		{"setting of the caller", "asks.go", "return key, a.risks&caller != 0", "return key, false"},
		{"calculated setting", "asks.go", `return slices.Contains([]string{"+", "-", "*", "/", "%"`, `return slices.Contains([]string{"-", "*", "/", "%"`},
		{"setting from another", "asks.go", `if from != "" && !strings`, `if from == "?" && !strings`},
		{"counter that starts again", "asks.go", "		w.passing[key] = true\n	case", "	case"},
		{"lock that opens again", "asks.go", "last != nil && last != v", "last != nil && last == nil"},
		{"dropped setting", "asks.go", `(args[0].word != nil || args[0].risks&w.inputs != 0)`, "args[0].risks&w.inputs != 0"},
		{"dropped entry", "asks.go", `(args[0].word != nil || args[0].risks&w.inputs != 0)`, "args[0].word != nil"},
		{"payout to an application", "vet.go", `to.op == "app_params_get"`, "false"},
		{"payout to an application by hash", "vet.go", `to.op == "sha512_256" && to.args[0].op == "concat"`, "false"},
		{"asset and account", "asks.go", `return "", slices.Contains(`, `return "", false && slices.Contains(`},
		{"emptied account", "asks.go", "|| to.risks == 0 && amount.holds()", ""},
		{"moved amount", "asks.go", "|| w.input(amount) || to", "|| to"},
		{"payment to the caller", "asks.go", `return "", w.read(to) != nil || `, `return "", `},
		{"account that stays the same", "asks.go", ` || to == p.scratch["Sender"] || w.input(to)`, " || w.input(to)"},
		{"entry of the caller's choice", "asks.go", "&& args[0].risks&caller == 0 && w.input(v)", "&& false"},
		{"entry of the caller", "asks.go", "args[0].risks&caller == 0 && w.input(v)", "w.input(v)"},
		{"encoded entry", "asks.go", `v.op == "itob" || v.op == "+" ||`, `v.op == "+" ||`},
		{"padded entry", "asks.go", `v.op == "b|" || w.input(v.args[0])`, "w.input(v.args[0])"},
		{"stored bool", "asks.go", "if v.constant() {", "if v.word != nil {"},
		{"record with another part", "asks.go", "return t.word == nil && !made(t) })", "return false })"},
		{"part of a record", "asks.go", `"box_put", "box_replace":`, `"box_put":`},
		{"added amount", "asks.go", `v.op == "itob" || v.op == "+" ||`, `v.op == "itob" ||`},
		{"difference of two balances", "asks.go", "return n == 1", "return n > 0"},
		{"payout to the caller", "vet.go", "case a.risks&caller != 0 && (w.input(amount) || amount.holds()):", "case false:"},
		{"payout of a balance", "vet.go", "(w.input(amount) || amount.holds())", "w.input(amount)"},
		{"payout of a chosen amount", "vet.go", "(w.input(amount) || amount.holds())", "amount.holds()"},
		{"payout of an agreed amount", "vet.go", "needs: caller | amount.risks", "needs: caller"},
		{"account closed to the caller", "vet.go", "a.risks&(w.inputs|caller) != 0", "a.risks&w.inputs != 0"},
		{"signer of a signature", "vet.go", `op == "ecdsa_pk_recover"`, `op == "?"`},
		{"accounts of the own call", "influence.go", "ok && x.watch != nil && args[0] == x.place", "ok && false"},
		{"change by the administrator", "asks.go", "rule: openChange, span: p.shown(in), needs: caller", "rule: openChange, span: p.shown(in), needs: nothing"},
		{"change for a payment", "asks.go", "needs: caller, paid: true, key: key})\n\t}\n\tw.identify", "needs: caller, key: key})\n\t}\n\tw.identify"},
		{"every change of a method", "vet.go", "p.rule == openChange && at-1 != first", "false"},
		{"change next to another rule", "vet.go", "first = len(found)\n", "first = max(first, 0)\n"},
		{"any setting", "vet.go", "p.rule == zeroSetting && divisors[p.key]", "p.rule == zeroSetting"},
		{"setting with a lower limit", "asks.go", " | w.sized(v.risks&w.inputs)", ""},
		{"setting that is not zero", "asks.go", ` | w.bit("checked", v), key`, ", key"},
		{"any list", "vet.go", "p.rule == storedLoop && grown[p.key]", "p.rule == storedLoop"},
		{"list of the administrator", "asks.go", "concern{rule: growing, span: p.shown(in), needs: caller", "concern{rule: growing, span: p.shown(in), needs: nothing"},
		{"loop of the administrator", "influence.go", "span: b.Loop, needs: nothing", "span: b.Loop, needs: caller"},
		{"order of places", "asks.go", `"place", w.numbered(t, "<", ">", "<=", ">=", "b<", "b>", "b<=", "b>=")`, `"place", w.numbered(t)`},
		{"receiver of any member", "asks.go", `!strings.HasPrefix(t.op, "gtxns") && `, ""},
		{"any place", "vet.go", "place := w.placed(a.member); place != 0", "place := w.placed(a.member); false"},
		{"size of the group", "vet.go", `needs: place | w.bit("GroupSize") |`, "needs: place |"},
		{"found is known", "asks.go", "_, finds := identifies[t.op]", "finds := false"},
		{"only read", "asks.go", `if p.scratch[fmt.Sprint("found ", id.id)] != nil {`, "if true {"},
		{"any setting is an ID", "vet.go", "p.rule == smallID && numbers[p.key]", "p.rule == smallID"},
		{"inner transactions take places", "asks.go", "n.met |= w.compared(args[0])", "_ = n"},
		{"counter", "asks.go", `(v.op == "+" || v.op == "concat")`, `v.op == "concat"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			brokenVet(t, c.name, c.file, c.old, c.new, "^TestVet(Rules|Actions|Exceptions|Packages|Signature|Large)$")
		})
	}
}

// The same for the hints on style.
func TestStyleBrokenCopies(t *testing.T) {
	if os.Getenv("VET_BROKEN") == "" {
		t.Skip("set VET_BROKEN=1")
	}
	for _, c := range []struct{ name, file, old, new string }{
		{"control", "style.go", "// styler collects the hints", "// styler has the hints"},
		{"copy from elsewhere", "style.go", "library || s.Copy != nil", "library"},
		{"only equal", "style.go", "n.Op == token.EQL || n.Op == token.NEQ {\n\t\t\t\t\ty.number", "n.Op == token.EQL {\n\t\t\t\t\ty.number"},
		{"one side", "style.go", "\t\t\t\t\ty.number(n, n.Y, n.X)\n", ""},
		{"cases", "style.go", "\t\t\t\t\t\t\ty.number(e, n.Tag, e)\n", "\t\t\t\t\t\t\t_ = e\n"},
		{"blocks", "style.go", "\t\t\t\ty.signed(n.List)\n", "\t\t\t\t_ = n\n"},
		{"steps of loops", "style.go", "y.steps[n.Init], y.steps[n.Post] = true, true", "_ = n"},
		{"own name of a package", "style.go", `return s.Name.Name, "", true`, `return name, "", true`},
		{"taken name", "style.go", "!y.taken[name] && !y.unit.taken", "!y.unit.taken"},
		{"field of a record", "style.go", "|| slices.ContainsFunc(y.decls, func(d ast.Decl) bool {", "|| false && slices.ContainsFunc(y.decls, func(d ast.Decl) bool {"},
		{"name of the library", "style.go", `y.home(c.name.Pos()).Package == "tealgo/tx" || `, ""},
		{"template", "style.go", " || y.outside(e) {", " {"},
		{"number without a name", "style.go", `|| names[n] == ""`, ""},
		{"signature programs only", "style.go", "\tif !y.signs {\n\t\treturn\n\t}\n", ""},
		{"sponsored", "style.go", `sponsored := count["fee"] == 1 && `, "sponsored := false && "},
		{"sponsored without a place", "style.go", `count["place"] == 1 && `, ""},
		{"other conditions", "style.go", "\t\t\t\tleft = append(left, y.text(e))\n", "\t\t\t\t_ = left\n"},
		{"order of checks", "style.go", "\t\t\t\trest()\n\t\t\t\tfound = true\n", "\t\t\t\tfound = true\n"},
		{"another field", "style.go", `field == other && `, `other != "" && `},
		{"another member", "style.go", "if _, own := of.(*ast.Ident); own {\n\t\t\t\treturn name", "if of != nil {\n\t\t\t\treturn name"},
		{"another place", "style.go", `|| !y.mine(call.Args[0], "GroupIndex")`, ""},
		{"own len", "style.go", `|| y.unit.taken[y.of.pack.prefix+"len"]`, ""},
		{"another left side", "style.go", "|| !same(s.Lhs[0], b.X)", ""},
		{"call that changes it", "style.go", "if !y.local(s.Lhs[0]) && !y.quiet(b.Y) {", "if false {"},
		{"call for a local", "style.go", "if !y.local(s.Lhs[0]) && !y.quiet(b.Y) {", "if !y.quiet(b.Y) {"},
		{"one", "style.go", `n.Value == "1" && `, `n.Value != "" && `},
		{"value that is used", "style.go", `!blank || first.Name != "_" || `, `!blank || first.Name == "" || `},
		{"answer that is used again", "style.go", "|| uses(s.Body, name) > 0 ", ""},
		{"counts to a variable", "style.go", "; !fixed {\n\t\treturn\n\t}\n\ttext := \"range \"", "; false && !fixed {\n\t\treturn\n\t}\n\ttext := \"range \""},
		{"unused index", "style.go", "\tif uses(s.Body, i) > 0 {\n", "\tif true {\n"},
		{"two statements", "style.go", "len(s.Body.List) != 1 ||", "len(s.Body.List) == 0 ||"},
		{"storage as a target", "style.go", ", func(e ast.Expr) bool { return !y.local(e) }) {", ", func(e ast.Expr) bool { return false }) {"},
		{"many rounds", "style.go", "count < 2 || count > 3", "count < 2"},
		{"changed values", "style.go", "if isList && !y.simple(list, count, body) {", "if false {"},
		{"text twice", "style.go", "ast.Expr(n) == message)", "(true || ast.Expr(n) == message))"},
		{"key twice", "style.go", "sure = sure && y.slots[y.sym(n)] == nil", "_ = n"},
		{"another index", "style.go", "own && id.Name == index && ", "own && id.Name != \"\" && "},
		{"index as a value", "style.go", "uses(of, index) == 0 && ", ""},
		{"below zero", "style.go", "sure = sure && (n.Op != token.SUB", "sure = sure && (true || n.Op != token.SUB"},
		{"large statement", "style.go", "|| size*int(count-1) > mostRepeated", ""},
		{"statement that changes a value", "style.go", "return changed(body, id.Name)", "return false"},
		{"style first", "allow.go", "style = append(style, *f)", "left = append(left, *f)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			brokenVet(t, c.name, c.file, c.old, c.new, "^TestVetStyle")
		})
	}
}

// brokenVet runs tests with one mistake in a file of the analysis.
func brokenVet(t *testing.T, name, in, old, new, tests string) {
	t.Helper()
	file, err := filepath.Abs(filepath.Join("front", in))
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(source), old); n != 1 {
		t.Fatalf("%q stands %d times in %s", old, n, in)
	}
	dir := t.TempDir()
	broken, overlay := filepath.Join(dir, "broken.go"), filepath.Join(dir, "overlay.json")
	text, _ := json.Marshal(map[string]any{"Replace": map[string]string{file: broken}})
	for name, data := range map[string][]byte{broken: []byte(strings.Replace(string(source), old, new, 1)), overlay: text} {
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command("go", "test", "-overlay", overlay, "-vet=off", "-p=1", "-run", tests, ".").CombinedOutput()
	if name == "control" {
		if err != nil {
			t.Fatalf("the unchanged analysis fails: %s", out)
		}
		return
	}
	if err == nil || !strings.Contains(string(out), "--- FAIL: Test") || strings.Contains(string(out), "panic:") {
		t.Fatalf("not caught: %v\n%s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "--- FAIL: "); ok {
			t.Log("caught by", name)
		}
	}
}
