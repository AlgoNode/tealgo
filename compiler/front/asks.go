package front

import (
	"fmt"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file has the static checks that ask a question. Each looks for the
// dangerous shape of something that is mostly harmless, see docs/VET.md.

// Rules that need judgement, all of them hints.
const (
	staleRead     = "stale-read"
	sameAsset     = "same-asset"
	clearedLocal  = "cleared-local"
	anySignature  = "any-signature"
	anyAsset      = "any-asset"
	openBoxDelete = "open-box-delete"
	zeroSetting   = "zero-setting"
	storedLoop    = "stored-loop"
	openChange    = "open-change"
	smallID       = "small-id"

	growing = "growing" // no rule, for storedLoop
)

// outside tells whether a value reads what a called application can change. No
// application can call back, so that is never the state of this one. The state
// of others counts only if the caller chooses whom to call.
func (t *term) outside(free bool) bool {
	switch t.op {
	case "balance", "min_balance", "asset_holding_get", "acct_params_get":
		return true
	case "app_global_get_ex":
		return free && !t.args[0].is(0)
	}
	return free && strings.HasPrefix(t.op, "app_box_")
}

// has looks for a part of a value.
func (t *term) has(is func(*term) bool) bool {
	return t.within(func(*term) bool { return true }, is)
}

// within looks only at the operands of the parts that into accepts. It comes to
// each part once, since a value can be an operand of many others.
func (t *term) within(into, is func(*term) bool) bool {
	seen := map[*term]bool{}
	var visit func(t *term) bool
	visit = func(t *term) bool {
		if seen[t] {
			return false
		}
		seen[t] = true
		return is(t) || into(t) && slices.ContainsFunc(t.args, visit)
	}
	return visit(t)
}

// constant tells whether a value is made of constants alone, such as a record or
// a stored bool.
func (t *term) constant() bool {
	made := func(t *term) bool {
		return slices.Contains([]string{"setbit", "concat", "itob", "bzero"}, t.op)
	}
	return !t.within(made, func(t *term) bool { return t.word == nil && !made(t) })
}

func (t *term) fixed() string {
	if t.word == nil {
		return ""
	}
	return t.word.Data
}

// ask looks at an instruction like look.
func (w *watch) ask(x *explorer, p *route, n *test, in *ir.Instr, args []*term) {
	op := in.Op
	note := func(rule string, needs uint) { w.add(n, concern{rule: rule, span: p.shown(in), needs: needs}) }
	if p.scratch == nil {
		p.scratch = map[any]*term{}
	}
	keep := func(name string, t *term) { p.scratch[name] = t }
	used := w.bit("used")
	what := writes.of(in)
	if (what != "" || strings.HasPrefix(op, "box_") || strings.HasPrefix(op, "app_")) && slices.ContainsFunc(args, func(t *term) bool { return t.risks&w.inputs != 0 }) {
		n.met |= used
	}
	// A value that an application of the caller's choice may have changed since.
	old := func(t *term) bool {
		free := w.input(p.scratch["called"])
		return t.has(func(t *term) bool { return t.outside(free) && !t.vague }) && !t.has(func(t *term) bool { return t.outside(free) && t.vague })
	}
	if p.scratch["called"] != nil && (what != "" || op == "itxn_field" && strings.HasSuffix(in.Imm[0], "Amount")) {
		for _, a := range args {
			if old(a) {
				note(staleRead, caller|p.scratch["called"].risks)
			}
		}
	}
	if where := map[string]string{"app_global_put": "global ", "box_put": "box ", "box_splice": "box ", "box_resize": "box "}[op]; where != "" && args[0].word != nil {
		key, v := where+args[0].fixed(), args[len(args)-1]
		if op == "box_splice" || op == "box_resize" || (v.op == "+" || v.op == "concat") && v.stored() == key {
			w.add(n, concern{rule: growing, span: p.shown(in), needs: caller, paid: true, key: key})
		}
	}
	if key, ok := w.switches(p, in, args); ok {
		w.add(n, concern{rule: openChange, span: p.shown(in), needs: caller, paid: true, key: key})
	}
	w.identify(p, n, in, args)
	switch op {
	case "itxn_field":
		switch in.Imm[0] {
		case "ApplicationID":
			keep("callee", args[0])
		case "XferAsset":
			keep("asset", args[0])
		}
	case "itxn_next", "itxn_submit":
		if c := p.scratch["callee"]; c != nil {
			keep("called", c)
		}
		if a, m, to := p.scratch["asset"], p.scratch["Amount"], p.scratch["Receiver"]; a != nil && to != nil {
			home := to.has(func(t *term) bool { return t.op == "global" })
			if home && (m == nil || m.is(0)) && w.input(a) {
				w.add(n, concern{rule: anyAsset, span: p.shown(in), needs: caller | a.risks, paid: true})
			}
			if !home && m != nil && !m.is(0) {
				if b := p.scratch["sent"]; b != nil && b != a && w.input(a) && w.input(b) {
					note(sameAsset, w.same(a, b)|w.bit("checked", a)|w.bit("checked", b))
				}
				keep("sent", a)
			}
		}
		delete(p.scratch, "callee")
		delete(p.scratch, "asset")
	case "ed25519verify_bare", "ecdsa_verify", "falcon_verify":
		if !args[0].has(func(t *term) bool {
			return !w.direct[t] && len(t.args) == 0 && t.word == nil || t.risks&caller != 0
		}) {
			note(anySignature, used)
		}
	case "box_del", "app_box_del":
		if !w.entry.replaced[in] && args[len(args)-1].risks&w.inputs != 0 && args[len(args)-1].risks&caller == 0 {
			w.add(n, concern{rule: openBoxDelete, span: p.shown(in), needs: caller | args[len(args)-1].risks, paid: true})
		}
	case "app_global_put":
		if v := args[1]; w.input(v) && args[0].word != nil && in.Args[1].Type.Kind() == avm.Word {
			w.add(n, concern{rule: zeroSetting, span: p.shown(in), needs: v.risks | w.sized(v.risks&w.inputs) | w.bit("checked", v), key: args[0].fixed()})
		}
	case "/", "%", "divw", "divmodw":
		if by := args[len(args)-1]; by.op == "app_global_get_ex" {
			w.divisors[by.args[1].fixed()] = true
		}
	}
}

// switches tells whether an instruction makes a change that an application
// rarely leaves to everybody: it sets or drops a setting, stores an argument
// under a key from an argument or adds one there, changes an asset, closes or
// empties an account, or pays the caller. A result of a calculation is left
// out, because a public refresh stores one. It returns the key of a setting.
func (w *watch) switches(p *route, in *ir.Instr, args []*term) (string, bool) {
	switch in.Op {
	case "app_global_del":
		return "", args[0].risks&caller == 0 && (args[0].word != nil || args[0].risks&w.inputs != 0)
	case "box_del": // see openBoxDelete
		return "", args[0].word != nil && !w.entry.replaced[in]
	case "app_global_put", "box_put", "box_replace":
		key, v := in.Op+" "+args[0].fixed(), args[len(args)-1]
		if args[0].word == nil {
			for v.op == "itob" || v.op == "+" || v.op == "b+" || v.op == "b|" { // the last one pads
				if last := len(v.args) - 1; v.op == "b|" || w.input(v.args[0]) || v.args[last].word != nil {
					v = v.args[0]
				} else {
					v = v.args[last]
				}
			}
			return "", args[0].risks&w.inputs != 0 && args[0].risks&caller == 0 && w.input(v)
		}
		if in.Op == "box_replace" {
			return "", false // a part of a record, see openWrite
		}
		// A counter that starts again and a lock that opens again are no settings.
		if last := p.scratch[key]; last != nil && last != v {
			w.passing[key] = true
		}
		p.scratch[key] = v
		if v.constant() {
			return key, true
		}
		if a := w.read(v); a != nil {
			return key, a.risks&caller != 0
		}
		from := v.stored()
		if from != "" && !strings.HasSuffix(from, " "+args[0].fixed()) && !v.has(func(t *term) bool {
			return slices.Contains([]string{"+", "-", "*", "/", "%", "b+", "b-", "b*", "b/", "b%", "mulw", "divw", "divmodw"}, t.op)
		}) {
			return key, true
		}
		w.passing[key] = true
	case "itxn_field":
		return "", slices.Contains([]string{"ConfigAsset", "ConfigAssetTotal", "FreezeAsset", "CloseRemainderTo", "AssetCloseTo"}, in.Imm[0])
	case "itxn_next", "itxn_submit":
		to, amount := p.scratch["Receiver"], p.scratch["Amount"]
		if to == nil || amount == nil || amount.is(0) || to == p.scratch["Sender"] || w.input(to) {
			return "", false
		}
		return "", w.read(to) != nil || w.input(amount) || to.risks == 0 && amount.holds()
	}
	return "", false
}

// holds tells whether an amount depends on what an account has. The difference
// of two such values is what came in between.
func (t *term) holds() bool {
	n := 0
	t.has(func(t *term) bool {
		if t.op == "balance" || t.op == "asset_holding_get" {
			n++
		}
		return false
	})
	return n == 1
}

// missing returns the value of a test if the local state of the caller is gone,
// and whether it depends on that.
func (t *term) missing() (uint64, bool) {
	type result struct {
		n     uint64
		known bool
	}
	seen, uses := map[*term]result{}, false
	var value func(t *term) result
	value = func(t *term) (r result) {
		if r, ok := seen[t]; ok {
			return r
		}
		defer func() { seen[t] = r }()
		if t.word != nil {
			return result{t.word.Word, t.word.Type.Kind() == avm.Word || t.word.Data == ""}
		}
		if t.op == "app_local_get_ex" && t.args[0].risks&caller != 0 {
			uses = true
			return result{0, true}
		}
		var words []uint64
		for _, a := range t.args {
			r := value(a)
			if !r.known {
				return result{}
			}
			words = append(words, r.n)
		}
		switch t.op {
		case "not":
			return result{1 - min(words[0], 1), true}
		case "select":
			return result{words[min(words[2], 1)], true}
		}
		n, known := ir.Fold(t.op, words)
		return result{n, known}
	}
	r := value(t)
	return r.n, r.known && uses
}

// same is what a test for equality depends on, apart from the values: whether
// two inputs differ, or whether one input is the expected value.
func (w *watch) same(a, b *term) uint {
	ina, inb := w.input(a), w.input(b)
	switch {
	case ina && inb && a.id < b.id:
		return w.bit("same", a, b)
	case ina && inb:
		return w.bit("same", b, a)
	case ina:
		return w.bit("checked", a)
	case inb:
		return w.bit("checked", b)
	}
	return 0
}

// input tells whether a value is one of the caller, or a part of it.
func (w *watch) input(t *term) bool {
	a := w.read(t)
	return a != nil && a.risks&w.inputs != 0
}

// stored returns the key of the own state that a value has a part of.
func (t *term) stored() (key string) {
	t.has(func(t *term) bool {
		switch {
		case t.op == "app_global_get_ex" && t.args[0].is(0):
			key = "global " + t.args[1].fixed()
		case strings.HasPrefix(t.op, "box_") && t.args[0].word != nil:
			key = "box " + t.args[0].fixed()
		}
		return key != ""
	})
	return key
}

// identifies maps the operations that take an ID or a place in a list of the
// call to the operand with it.
var identifies = map[string]int{"asset_params_get": 0, "asset_holding_get": 1, "app_params_get": 0, "app_global_get_ex": 0, "app_local_get_ex": 1, "app_opted_in": 1}

// identify looks for an argument that such an operation takes and the
// application also stores, or uses as a key. Then it relies on the number. One
// that only reads what the caller asks for does not.
func (w *watch) identify(p *route, n *test, in *ir.Instr, args []*term) {
	note := func(id *term) {
		w.add(n, concern{rule: smallID, span: p.shown(in), needs: caller | w.bit("number", id)})
	}
	if at, ok := identifies[in.Op]; ok {
		id := args[at]
		if id.op == "app_global_get_ex" && id.args[1].word != nil {
			w.numbers[id.args[1].fixed()] = true
		}
		if id = w.read(id); id != nil && w.given[id] {
			p.scratch[fmt.Sprint("found ", id.id)] = id
			if p.scratch[fmt.Sprint("kept ", id.id)] != nil {
				note(id)
			}
		}
		return
	}
	if in.Op == "itxn_field" && slices.Contains([]string{"XferAsset", "ConfigAsset", "FreezeAsset", "ApplicationID"}, in.Imm[0]) {
		n.met |= w.compared(args[0]) // it takes an ID only, and fails without one
	}
	if what := writes.of(in); what == "" || strings.HasPrefix(in.Op, "itxn") {
		return
	}
	for _, a := range args {
		for _, id := range w.numbered(a) {
			p.scratch[fmt.Sprint("kept ", id.id)] = id
			if p.scratch[fmt.Sprint("found ", id.id)] != nil {
				note(id)
			}
		}
	}
	if in.Op == "app_global_put" && args[0].word != nil {
		if id := w.read(args[1]); id != nil && w.given[id] {
			w.add(n, concern{rule: smallID, span: p.shown(in), needs: caller | w.bit("number", id), key: args[0].fixed()})
		}
	}
}

// numbered lists the arguments that a value has as they are, and not as what
// these operations or a member of the group have for them, or as their length.
func (w *watch) numbered(t *term, past ...string) (list []*term) {
	t.within(func(t *term) bool {
		_, finds := identifies[t.op]
		return !finds && !strings.HasPrefix(t.op, "gtxns") && t.op != "len" && !slices.Contains(past, t.op)
	}, func(t *term) bool {
		if w.given[t] {
			list = append(list, t)
		}
		return false
	})
	return list
}

// compared returns what a test on t says about the numbers in it.
func (w *watch) compared(t *term) uint { return w.named("number", w.numbered(t)) }

// placed returns the same for places in the group. An order leaves the choice.
func (w *watch) placed(t *term) uint {
	return w.named("place", w.numbered(t, "<", ">", "<=", ">=", "b<", "b>", "b<=", "b>="))
}

func (w *watch) named(what string, ids []*term) (risks uint) {
	for _, id := range ids {
		risks |= w.bit(what, id)
	}
	return risks
}
