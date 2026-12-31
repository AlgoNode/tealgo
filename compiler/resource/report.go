package resource

import (
	"cmp"
	"encoding/hex"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// references says which operands need something that the transaction has to
// name: b box, a account, s asset, p application, q application that has the
// box o.
var references = map[string]string{
	"balance": "a", "min_balance": "a", "acct_params_get": "a", "voter_params_get": "a",
	"app_opted_in": "ap", "app_local_get": "a", "app_local_get_ex": "ap", "app_local_put": "a", "app_local_del": "a",
	"app_global_get_ex": "p", "app_params_get": "p", "asset_holding_get": "as", "asset_params_get": "s",
	"box_create": "b", "box_extract": "b", "box_replace": "b", "box_del": "b", "box_len": "b", "box_get": "b", "box_put": "b",
	"box_splice": "b", "box_resize": "b",
}

var innerReferences = map[string]string{
	"Sender": "a", "Receiver": "a", "CloseRemainderTo": "a", "AssetSender": "a", "AssetReceiver": "a", "AssetCloseTo": "a",
	"FreezeAssetAccount": "a", "Accounts": "a", "XferAsset": "s", "ConfigAsset": "s", "FreezeAsset": "s", "Assets": "s",
	"ApplicationID": "p", "Applications": "p",
}

// given fields always name something available: the sender, the application
// itself and entries of the transaction's own lists.
var given = map[string]bool{
	"txn Sender": true, "global CurrentApplicationAddress": true, "global CurrentApplicationID": true, "txn ApplicationID": true,
	"txna Accounts": true, "txna Assets": true, "txna Applications": true,
}

// record counts what an instruction uses besides its cost.
func (r *routine) record(n *node, in avm.Ins, args []value, s *state) {
	count := func(which int, much uint64) {
		k := product(much, 1)
		n.sums[which].add(total{peak: k, out: k})
	}
	op, needs, names, writes := in.Op, references[in.Op], boxNames, boxWrites
	name, other := strings.CutPrefix(in.Op, "app_box_")
	if other {
		op, needs, names, writes = "box_"+name, "qo", otherNames, otherWrites
	}
	last := len(args) - 1
	switch op {
	case "log":
		count(logs, 1)
		count(logged, uint64(args[0].max))
	case "itxn_begin", "itxn_next":
		s.calls, s.opens = in.Op == "itxn_next" && (s.calls || s.opens), false
		count(inner, 1)
	case "itxn_submit":
		if s.calls || s.opens {
			n.sums[early].out = -1
		}
	case "itxn_field":
		v := args[0]
		switch in.Imm[0] {
		case "TypeEnum":
			sure := v.fixed() && v.lo == 6
			s.opens, n.calls = sure, n.calls || sure || !v.fixed()
		case "Type":
			sure := v.known() && v.data == "appl"
			s.opens, n.calls = sure, n.calls || sure || !v.known()
		}
		needs = innerReferences[in.Imm[0]]
	case "box_create", "box_resize":
		count(writes, min(args[last].hi, avm.MaxBox))
	case "box_put":
		count(writes, uint64(args[last].max))
	case "box_replace", "box_splice":
		n.sums[writes].add(total{why: &Unknown{Reason: "the size of an existing box", At: in.Span}})
	case "app_params_set":
		n.uses[use{kind: 'f', name: in.Imm[0]}] = true
	}
	for i, kind := range []byte(needs) {
		v := args[i]
		u := use{kind: kind, at: in.Span}
		switch {
		case kind == 'b', kind == 'o':
			u.name, u.whole = v.data, v.known()
			if other && args[0].fixed() {
				u.number = args[0].lo // no application has the number zero
			}
			if !u.whole || other && u.number == 0 {
				count(names, 1)
			}
			if u.whole || u.name != "" {
				u.at = avm.Span{}
			}
		case given[v.from] || kind == 'p' && v.fixed() && v.lo == 0 || kind == 'a' && v.kind == avm.Word:
			continue // an account can only be a word if it is a place in the list
		case kind == 'a' && v.known(), kind != 'a' && v.fixed():
			u = use{kind: kind, name: v.data, number: v.lo, whole: true}
		}
		n.uses[u] = true
	}
}

func (r *routine) where(at int) avm.Span {
	if in := r.code[at]; in.Turns == avm.Unbounded && in.Span != (avm.Span{}) {
		return in.Span
	}
	for ; at < len(r.code); at++ {
		if r.code[at].Label == "" {
			return r.code[at].Span
		}
	}
	return avm.Span{}
}

type object = map[string]any

func (u *Unknown) json() object {
	return object{"unknown": u.Reason, "at": [2]int{u.At.Start, u.At.End}}
}

func bound(t total) any {
	if t.why == nil && t.peak >= endless {
		t.why = &Unknown{Reason: "more than 2^53"}
	}
	if t.why != nil {
		return t.why.json()
	}
	return t.peak
}

// follow prepares the analysis of one kind of call.
func follow(target *avm.Target, code []avm.Ins, call Call) *flow {
	f := &flow{target: target, code: code, call: call, labels: map[string]int{}, slots: map[string]int{}, pools: map[string]string{},
		done: map[string]*passed{}, long: map[avm.Span]string{}, inputs: maxInputs, counts: map[int]int{}, bodies: map[int]*body{}}
	start := true
	for i, in := range code {
		if start = start && (in.Op == "intcblock" || in.Op == "bytecblock"); start {
			f.pools[in.Op+strconv.Itoa(i)] = ""
			for j, x := range in.Imm {
				f.pools[strings.TrimSuffix(in.Op, "block")+strconv.Itoa(j)] = x
			}
		}
		if in.Label != "" {
			f.labels[in.Label] = i
		} else if _, seen := f.slots[first(in.Imm)]; !seen && (in.Op == "load" || in.Op == "store") {
			f.slots[in.Imm[0]] = len(f.slots)
		}
	}
	return f
}

func (f *flow) run() (*passed, *Unknown) {
	entry := &state{}
	for range f.slots {
		entry.slots = append(entry.slots, number(0))
	}
	return f.routine(0, entry)
}

// Oversized finds the instructions of a complete program with an operand that
// can be longer than the target takes, in source order.
func Oversized(target *avm.Target, code []avm.Ins) []Unknown {
	limited := slices.IndexFunc(code, func(in avm.Ins) bool { return in.Label == "" && target.Ops[in.Op].Limit > 0 })
	if limited < 0 {
		return nil
	}
	check := func(strict bool) (list []Unknown, why *Unknown) {
		f := follow(target, code, Call{})
		if f.strict = strict; strict {
			f.inputs = maxStrict
		}
		if _, why = f.run(); why != nil {
			return []Unknown{{Reason: "the lengths in byte math are not known: " + why.Reason, At: code[limited].Span}}, why
		}
		for at, reason := range f.long {
			list = append(list, Unknown{reason, at})
		}
		slices.SortFunc(list, func(a, b Unknown) int { return cmp.Or(a.At.Start-b.At.Start, a.At.End-b.At.End) })
		return list, nil
	}
	// Both answers are safe. The strict one knows more and takes longer.
	quick, _ := check(false)
	if len(quick) == 0 {
		return nil
	}
	if list, why := check(true); why == nil {
		return list
	}
	return quick
}

// Analyze describes the most that a run of the program can use for any of the
// calls, or for every call if there are none. Address prints an account. The
// keys are explained in docs/BUILD.md. One is left out if it has nothing to say.
func Analyze(target *avm.Target, code []avm.Ins, calls []Call, mode avm.Mode, address func([32]byte) string) object {
	p := &passed{usage: usage{slots: map[string]bool{}, uses: map[use]bool{}}}
	if len(calls) == 0 {
		calls = []Call{{}}
	}
	for _, call := range calls {
		if len(code) == 0 { // only a version byte
			break
		}
		one, why := follow(target, code, call).run()
		if why != nil {
			return why.json()
		}
		p.include(&one.usage)
		for i, sum := range one.sums {
			p.sums[i].peak = max(p.sums[i].peak, sum.peak)
			if p.sums[i].why == nil {
				p.sums[i].why = sum.why
			}
		}
	}
	out := object{"cost": bound(p.sums[units]), "stack": p.stack, "scratch": len(p.slots)}
	key, budget := "calls", int64(avm.CallBudget)
	if mode == avm.SignatureMode {
		key, budget = "transactions", avm.SignBudget
	}
	if cost, ok := out["cost"].(int64); ok {
		out[key] = max(1, (cost+budget-1)/budget)
	} else {
		out[key] = out["cost"]
	}
	if p.calls {
		out["costBeforeCall"] = bound(p.sums[early])
	}
	for i, name := range map[int]string{logs: "logs", logged: "logBytes", inner: "inner"} {
		if t := p.sums[i]; t.peak > 0 || t.why != nil {
			out[name] = bound(t)
		}
	}
	p.resources(out, address)
	return out
}

func first(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

// resources lists the constants among the names and references, and the places
// in the source that use others.
func (p *passed) resources(out object, address func([32]byte) string) {
	names, prefixes, places := map[byte]map[string]bool{}, map[byte]map[string]bool{}, map[byte]map[avm.Span]bool{}
	numbers, distinct := map[byte]map[uint64]bool{}, map[byte]int64{} // boxes that are known completely
	for _, kind := range []byte("baspoqf") {
		names[kind], prefixes[kind], places[kind], numbers[kind] = map[string]bool{}, map[string]bool{}, map[avm.Span]bool{}, map[uint64]bool{}
	}
	for u := range p.uses {
		if u.whole && (u.kind == 'b' || u.kind == 'o' && u.number > 0) {
			distinct[u.kind]++
		}
		switch {
		case u.kind == 'f', u.whole && (u.kind == 'a' || u.kind == 'b' || u.kind == 'o'):
			names[u.kind][u.name] = true
		case u.whole:
			numbers[u.kind][u.number] = true
		case u.name != "":
			prefixes[u.kind][u.name] = true
		default:
			places[u.kind][u.at] = true
		}
	}
	at := func(kind byte) [][2]int {
		var list [][2]int
		for s := range places[kind] {
			list = append(list, [2]int{s.Start, s.End})
		}
		slices.SortFunc(list, func(a, b [2]int) int { return slices.Compare(a[:], b[:]) })
		return list
	}
	put := func(to object, key string, n int, v any) {
		if n > 0 {
			to[key] = v
		}
	}
	list := func(to object, kind byte, key string) {
		row := object{}
		var accounts []string
		for _, name := range slices.Sorted(maps.Keys(names[kind])) {
			if len(name) == 32 {
				accounts = append(accounts, address([32]byte([]byte(name))))
			}
		}
		put(row, "constant", len(accounts), accounts)
		put(row, "constant", len(numbers[kind]), slices.Sorted(maps.Keys(numbers[kind])))
		put(row, "unknown", len(places[kind]), at(kind))
		put(to, key, len(row), row)
	}
	list(out, 'a', "accounts")
	list(out, 's', "assets")
	list(out, 'p', "applications")
	put(out, "settings", len(names['f']), slices.Sorted(maps.Keys(names['f'])))
	coded := func(all map[string]bool) []string {
		var list []string
		for _, name := range slices.Sorted(maps.Keys(all)) {
			list = append(list, hex.EncodeToString([]byte(name)))
		}
		return list
	}
	boxes := func(kind byte, key string, many, wrote total) object {
		if len(names[kind])+len(prefixes[kind])+len(places[kind]) == 0 && many.why == nil {
			return nil
		}
		many.peak = sum(many.peak, distinct[kind])
		row := object{"count": bound(many), "written": bound(wrote), "read": object{"unknown": "the size of existing boxes"}}
		put(row, "names", len(names[kind]), coded(names[kind]))
		put(row, "prefixes", len(prefixes[kind]), coded(prefixes[kind]))
		put(row, "unknown", len(places[kind]), at(kind))
		out[key] = row
		return row
	}
	boxes('b', "boxes", p.sums[boxNames], p.sums[boxWrites])
	if row := boxes('o', "otherBoxes", p.sums[otherNames], p.sums[otherWrites]); row != nil {
		list(row, 'q', "applications")
	}
}
