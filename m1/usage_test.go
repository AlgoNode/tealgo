//go:build goavm_m0

package logic

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/algorand/go-algorand/config"
	"github.com/algorand/go-algorand/crypto"
	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
	avm "github.com/algorand/go-algorand/data/transactions/logic"
	"github.com/algorand/go-algorand/ledger/simulation"
	"github.com/algorand/go-algorand/protocol"
)

// limit is a proven bound of a manifest, or the reason why there is none.
type limit struct {
	n   int
	why string
}

func (l *limit) UnmarshalJSON(b []byte) error {
	if b[0] != '{' {
		return json.Unmarshal(b, &l.n)
	}
	var no struct{ Unknown string }
	e := json.Unmarshal(b, &no)
	l.why = no.Unknown
	return e
}

type listed struct {
	Constant []any
	Unknown  [][2]int
}

// claims is what a manifest says about one route or program.
type claims struct {
	Unknown                        string
	Cost, Logs, LogBytes, Inner    limit
	CostBeforeCall                 *limit
	Calls, Transactions            *limit
	Stack, Scratch                 int
	Accounts, Assets, Applications listed
	Boxes, OtherBoxes              claimedBoxes
	Settings                       []string
}

type claimedBoxes struct {
	Count, Written  limit
	Names, Prefixes []string
	Unknown         [][2]int
	Applications    listed // only of other boxes
}

type claimedRoute struct {
	Selector     string
	Create, Call []string
	Resources    claims
	name         string
	runs         int
	cost, stack  int // highest seen
}

// subject is a program whose manifest is known to this test process.
type subject struct {
	name, part string
	code       []byte
	rows       map[int]mapRow
	any        claimedRoute
	routes     []claimedRoute
	ops        map[int]*avm.OpSpec
	flat       map[int]int // costs that do not depend on operands
	users      int         // parallel tests with these bytes
}

var subjects = struct {
	sync.Mutex
	by map[crypto.Digest]*subject
}{by: map[crypto.Digest]*subject{}}

var opcodes = func() map[[3]byte]*avm.OpSpec {
	table := map[[3]byte]*avm.OpSpec{}
	for _, v := range []byte{13, 14} {
		for _, spec := range avm.OpcodesByVersion(uint64(v)) {
			table[[3]byte{v, spec.Opcode, spec.SubOpcode}] = &spec
		}
	}
	return table
}()

// opcodeAt finds the instruction at pc. Some have a prefix byte.
func opcodeAt(code []byte, pc int) *avm.OpSpec {
	if spec := opcodes[[3]byte{code[0], code[pc]}]; spec != nil {
		return spec
	}
	return opcodes[[3]byte{code[0], code[pc], code[pc+1]}]
}

var actions = []string{"NoOp", "OptIn", "CloseOut", "ClearState", "UpdateApplication", "DeleteApplication"}

// learn prepares a build for the comparison of every later run with its
// manifest, and writes down at the end how close the runs came to it.
func learn(t *testing.T, name, part string, code []byte, rows map[int]mapRow) {
	t.Helper()
	k := &subject{name: name, part: part, code: code, rows: rows, ops: map[int]*avm.OpSpec{}, flat: map[int]int{}}
	raw := buildFile(t, name, "manifest.json")
	if part == "program" {
		var m struct{ Resources claims }
		check(t, json.Unmarshal(raw, &m))
		k.any.Resources = m.Resources
	} else {
		var m struct {
			Resources map[string]claims
			Routes    []struct {
				claimedRoute
				Signature string
			}
		}
		check(t, json.Unmarshal(raw, &m))
		k.any.Resources = m.Resources[part]
		for _, r := range m.Routes {
			if part == "approval" {
				if r.name = r.Signature; r.name == "" {
					r.name = fmt.Sprint("bare create ", r.Create, " call ", r.Call)
				}
				k.routes = append(k.routes, r.claimedRoute)
			}
		}
	}
	k.any.name = "any"
	for pc := range rows {
		k.ops[pc] = opcodeAt(code, pc)
		if cost, ok := fixedCost(k.ops[pc], code, pc); ok {
			k.flat[pc] = cost
		}
	}
	id := crypto.Hash(code) // as the traces name programs
	subjects.Lock()
	defer subjects.Unlock()
	if subjects.by[id] != nil {
		k = subjects.by[id] // the same bytes under another name
	}
	subjects.by[id] = k
	k.users++
	t.Cleanup(func() {
		subjects.Lock()
		defer subjects.Unlock()
		if k.users--; k.users > 0 {
			return
		}
		delete(subjects.by, id)
		var out strings.Builder
		for _, r := range append(slices.Clone(k.routes), k.any) {
			cost := fmt.Sprint(r.Resources.Cost.n)
			if r.Resources.Cost.why != "" {
				cost = "unknown"
			}
			if r.runs > 0 {
				fmt.Fprintf(&out, "%s\t%s\t%s\t%d\t%d\t%s\t%d\t%d\n", k.name, k.part, r.name, r.runs, r.cost, cost, r.stack, r.Resources.Stack)
			}
		}
		file := strings.ReplaceAll(t.Name(), "/", ".") + "." + name + "." + part + ".usage"
		check(t, os.WriteFile(filepath.Join(os.Getenv("M0_OUT"), file), []byte(out.String()), 0600))
	})
}

func init() {
	watch = func(w *world, signed []tx.SignedTxn, r simulation.TxnGroupResult) {
		w.t.Helper()
		for i := range r.Txns {
			tr, stxn := r.Txns[i].Trace, r.Txns[i].Txn
			if tr == nil {
				continue
			}
			// The node does not charge a last instruction that it refuses to
			// start, for its operand kinds or for its cost.
			failed := r.FailureMessage != "" || stxn.Txn.OnCompletion == tx.ClearStateOC
			same := func(v *visit, cost, charged int) {
				if v.whole && cost != charged && !(failed && slices.Contains(v.last, cost-charged)) {
					w.t.Errorf("replay costs %d, the node charged %d", cost, charged)
				}
			}
			if k := lookup(tr.LogicSigHash); k != nil {
				v := visit{w: w, whole: true, complain: w.t.Errorf}
				same(&v, v.replay(k, tr.LogicSigTrace, tr, nil), r.Txns[i].LogicSigBudgetConsumed)
			}
			v := visit{w: w, whole: true, complain: w.t.Errorf}
			same(&v, v.call(tr, &stxn), r.Txns[i].AppBudgetConsumed)
		}
	}
}

func lookup(id crypto.Digest) *subject {
	subjects.Lock()
	defer subjects.Unlock()
	return subjects.by[id]
}

// visit follows one transaction with its inner calls.
type visit struct {
	w     *world
	whole bool  // every program on the way is known
	last  []int // costs of the last instruction of each program
	// complain reports what a manifest does not allow.
	complain func(format string, args ...any)
}

// call replays an application call and everything it submitted. The recorded
// transaction can be missing after a failure.
func (v *visit) call(tr *simulation.TransactionTrace, stxn *tx.SignedTxnWithAD) int {
	v.w.t.Helper()
	cost := 0
	for i, ops := range [][]simulation.OpcodeTraceUnit{tr.ApprovalProgramTrace, tr.ClearStateProgramTrace} {
		if len(ops) == 0 {
			continue
		}
		if k := lookup([]crypto.Digest{tr.ApprovalProgramHash, tr.ClearStateProgramHash}[i]); k != nil {
			cost += v.replay(k, ops, tr, stxn)
		} else {
			v.whole = false
		}
	}
	for i := range tr.InnerTraces {
		var inner *tx.SignedTxnWithAD
		if stxn != nil && i < len(stxn.EvalDelta.InnerTxns) {
			inner = &stxn.EvalDelta.InnerTxns[i]
		}
		cost += v.call(&tr.InnerTraces[i], inner)
	}
	return cost
}

// price asks the node what an instruction costs with these operands. The type
// of a stack entry has no exported name.
func price[T any](cost func([]byte, int, []T) int, code []byte, pc int, stack []basics.TealValue) int {
	list := make([]T, len(stack))
	for i, x := range stack {
		v := reflect.ValueOf(&list[i]).Elem()
		v.FieldByName("Uint").SetUint(x.Uint)
		if x.Type == basics.TealBytesType {
			v.FieldByName("Bytes").SetBytes([]byte(x.Bytes))
		}
	}
	return cost(code, pc, list)
}

func fixedCost(spec *avm.OpSpec, code []byte, pc int) (cost int, ok bool) {
	defer func() { ok = recover() == nil }()
	return spec.Cost(code, pc, nil), true
}

// outside says which operands name something outside the application: b a box,
// a an account, s an asset, p an application, q the application of box o.
var outside = map[string]string{
	"balance": "a", "min_balance": "a", "acct_params_get": "a", "voter_params_get": "a", "asset_holding_get": "as",
	"app_opted_in": "ap", "app_local_get": "a.", "app_local_get_ex": "ap.", "app_local_put": "a..", "app_local_del": "a.",
	"asset_params_get": "s", "app_params_get": "p", "app_global_get_ex": "p.",
	"box_create": "b.", "box_extract": "b..", "box_replace": "b..", "box_del": "b", "box_len": "b", "box_get": "b", "box_put": "b.",
	"box_splice": "b...", "box_resize": "b.",
	"app_box_create": "qo.", "app_box_extract": "qo..", "app_box_replace": "qo..", "app_box_del": "qo", "app_box_len": "qo", "app_box_get": "qo",
	"app_box_put": "qo.", "app_box_splice": "qo...", "app_box_resize": "qo.",
	"itxn_field Sender": "a", "itxn_field Receiver": "a", "itxn_field CloseRemainderTo": "a", "itxn_field AssetSender": "a",
	"itxn_field AssetReceiver": "a", "itxn_field AssetCloseTo": "a", "itxn_field FreezeAssetAccount": "a", "itxn_field Accounts": "a",
	"itxn_field XferAsset": "s", "itxn_field ConfigAsset": "s", "itxn_field FreezeAsset": "s", "itxn_field Assets": "s",
	"itxn_field ApplicationID": "p", "itxn_field Applications": "p",
}

// operand is one that a program used, and where.
type operand struct {
	kind byte
	op   string
	x    basics.TealValue
	at   [2]int
}

// rewritten is the size of a box after an instruction that changes one, which
// counts against the write quota. The node leaves it out if the instruction
// fails.
func rewritten(unit simulation.OpcodeTraceUnit) int {
	return len(unit.StateChanges[0].NewValue.Bytes)
}

// replay rebuilds the stack from the trace, measures what the program used and
// compares it with its manifest. It returns the cost.
func (v *visit) replay(k *subject, trace []simulation.OpcodeTraceUnit, tr *simulation.TransactionTrace, stxn *tx.SignedTxnWithAD) int {
	v.w.t.Helper()
	got := struct{ cost, before, stack, logs, logged, inner, written, others int }{before: -1}
	slots, names, others, settings := map[byte]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	var stack []basics.TealValue
	var used []operand
	last := 0
	for _, unit := range trace {
		spec := k.ops[unit.PC]
		cost, ok := k.flat[unit.PC]
		if !ok {
			cost = price(spec.Cost, k.code, unit.PC, stack[max(0, len(stack)-8):])
		}
		got.cost += cost
		last = cost
		top := func(i int) basics.TealValue { return stack[len(stack)-1-i] }
		name := spec.Name
		switch name {
		case "load", "store":
			slots[k.code[unit.PC+1]] = true
		case "log":
			got.logs++
			got.logged += len(top(0).Bytes)
		case "itxn_field":
			name += " " + avm.TxnFieldNames[k.code[unit.PC+1]]
		case "itxn_submit":
			got.inner += len(unit.SpawnedInners)
			for _, i := range unit.SpawnedInners {
				if x := tr.InnerTraces[i]; got.before < 0 && len(x.ApprovalProgramTrace)+len(x.ClearStateProgramTrace) > 0 {
					got.before = got.cost
				}
			}
		case "box_resize", "box_replace", "box_splice":
			got.written += rewritten(unit)
		case "app_box_resize", "app_box_replace", "app_box_splice":
			got.others += rewritten(unit)
		case "box_put":
			got.written += len(top(0).Bytes)
		case "box_create":
			if len(unit.StackAdded) == 1 && unit.StackAdded[0].Uint == 1 {
				got.written += int(top(0).Uint)
			}
		case "app_box_put":
			got.others += len(top(0).Bytes)
		case "app_box_create":
			if len(unit.StackAdded) == 1 && unit.StackAdded[0].Uint == 1 {
				got.others += int(top(0).Uint)
			}
		case "app_params_set":
			settings[avm.AppParamsField(k.code[unit.PC+1]).String()] = true
		}
		if kinds := outside[name]; len(stack) >= len(kinds) {
			row := k.rows[unit.PC]
			for i, kind := range []byte(kinds) {
				if x := top(len(kinds) - 1 - i); kind != '.' {
					used = append(used, operand{kind, name, x, [2]int{row.Start, row.End}})
					if kind == 'b' {
						names[x.Bytes] = true
					} else if kind == 'o' {
						others[fmt.Sprint(top(len(kinds)-1).Uint, " ", x.Bytes)] = true
					}
				}
			}
		}
		if spec.Name == "itxn_submit" {
			// The node repeats the counts of the last instruction that the inner
			// program ran. The submission itself leaves the stack alone.
			unit.StackPopCount, unit.StackAdded = 0, nil
		}
		stack = append(slices.Clip(stack[:len(stack)-unit.StackPopCount]), unit.StackAdded...)
		got.stack = max(got.stack, len(stack))
	}
	v.last = append(v.last, last)
	if got.before < 0 {
		got.before = got.cost
	}
	for _, r := range k.routed(stxn) {
		c := &r.Resources
		if c.Unknown != "" {
			v.complain("%s %s %s: nothing is known: %s", k.name, k.part, r.name, c.Unknown)
			continue
		}
		fits := func(what string, n int, most limit) {
			if most.why == "" && n > most.n {
				v.complain("%s %s %s: %s %d, the manifest promises %d", k.name, k.part, r.name, what, n, most.n)
			}
		}
		fits("cost", got.cost, c.Cost)
		if c.CostBeforeCall != nil {
			fits("cost before a call", got.before, *c.CostBeforeCall)
		} else if got.before < got.cost {
			v.complain("%s %s: unexpected inner call", k.name, r.name)
		}
		if c.Calls != nil {
			fits("needed calls", (got.cost+699)/700, *c.Calls)
		}
		if c.Transactions != nil {
			fits("needed transactions", (got.cost+19999)/20000, *c.Transactions)
		}
		fits("stack", got.stack, limit{n: c.Stack})
		fits("scratch", len(slots), limit{n: c.Scratch})
		fits("logs", got.logs, c.Logs)
		fits("log bytes", got.logged, c.LogBytes)
		fits("inner transactions", got.inner, c.Inner)
		fits("boxes", len(names), c.Boxes.Count)
		fits("box bytes", got.written, c.Boxes.Written)
		fits("other boxes", len(others), c.OtherBoxes.Count)
		fits("other box bytes", got.others, c.OtherBoxes.Written)
		for name := range settings {
			if !slices.Contains(c.Settings, name) {
				v.complain("%s %s %s: the manifest does not mention %s", k.name, k.part, r.name, name)
			}
		}
		for _, x := range used {
			if !x.listed(c, stxn) {
				v.complain("%s %s %s: the manifest does not mention operand %c of %s at %v", k.name, k.part, r.name, x.kind, x.op, x.at)
			}
		}
		subjects.Lock()
		r.runs++
		r.cost, r.stack = max(r.cost, got.cost), max(r.stack, got.stack)
		subjects.Unlock()
	}
	return got.cost
}

// routed returns the claims for any call and those of the matching routes.
func (k *subject) routed(stxn *tx.SignedTxnWithAD) []*claimedRoute {
	list := []*claimedRoute{&k.any}
	if stxn == nil {
		return list
	}
	args := stxn.Txn.ApplicationArgs
	for i := range k.routes {
		r := &k.routes[i]
		allowed := r.Call
		if stxn.Txn.ApplicationID == 0 {
			allowed = r.Create
		}
		match := r.Selector == "" && len(args) == 0 || r.Selector != "" && len(args) > 0 && r.Selector == hexOf(string(args[0]))
		if match && slices.Contains(allowed, actions[stxn.Txn.OnCompletion]) {
			list = append(list, r)
		}
	}
	return list
}

// listed reports whether the manifest names an operand by its value or its
// place, or need not because every call has it.
func (o operand) listed(c *claims, stxn *tx.SignedTxnWithAD) bool {
	text := func(l listed, s string) bool {
		return slices.ContainsFunc(l.Constant, func(v any) bool { return fmt.Sprint(v) == s }) || slices.Contains(l.Unknown, o.at)
	}
	number := func(l listed) bool {
		return slices.ContainsFunc(l.Constant, func(v any) bool { return v == float64(o.x.Uint) }) || slices.Contains(l.Unknown, o.at)
	}
	if o.kind == 'b' || o.kind == 'o' {
		name, boxes := hexOf(o.x.Bytes), c.Boxes
		if o.kind == 'o' {
			boxes = c.OtherBoxes
		}
		return slices.Contains(boxes.Names, name) || slices.Contains(boxes.Unknown, o.at) ||
			slices.ContainsFunc(boxes.Prefixes, func(p string) bool { return strings.HasPrefix(name, p) })
	}
	if stxn == nil {
		return true // a failed inner call has no record of its lists
	}
	self := max(stxn.Txn.ApplicationID, stxn.ApplyData.ApplicationID)
	switch o.kind {
	case 'a':
		if o.x.Type == basics.TealUintType || len(o.x.Bytes) != 32 {
			return true
		}
		a := basics.Address([]byte(o.x.Bytes))
		return text(c.Accounts, a.String()) || a == stxn.Txn.Sender || a == self.Address() || self == 0 || slices.Contains(stxn.Txn.Accounts, a)
	case 's':
		return number(c.Assets) || slices.Contains(stxn.Txn.ForeignAssets, basics.AssetIndex(o.x.Uint))
	}
	if o.kind == 'q' {
		c = &claims{Applications: c.OtherBoxes.Applications}
	}
	id := basics.AppIndex(o.x.Uint)
	return number(c.Applications) || id == 0 || id == self || self == 0 || slices.Contains(stxn.Txn.ForeignApps, id)
}

// The compiler's price list must agree with the node, and its limits with the
// consensus parameters.
func TestM1Costs(t *testing.T) {
	var all struct {
		Limits map[string]int
		Prices []struct {
			Name               string
			Bin                []byte
			PC                 int
			Args               [][]byte
			Known, Sized, Most int
			Exact              bool
		}
	}
	data, e := os.ReadFile(filepath.Join(os.Getenv("M1_BUILD"), "..", fmt.Sprintf("costs%d.json", version)))
	check(t, e)
	check(t, json.Unmarshal(data, &all))
	list, cp := all.Prices, config.Consensus[protocol.ConsensusFuture]
	if version == 13 {
		cp = config.Consensus[protocol.ConsensusV43]
	}
	if int(cp.LogicSigVersion) != version {
		t.Fatalf("the protocol runs AVM %d", cp.LogicSigVersion)
	}
	limits := map[string]int{"value": config.MaxAVMBytesSize,
		"stored": cp.MaxAppBytesValueLen, "box": int(cp.MaxBoxSize), "inner": cp.MaxInnerTransactions * cp.MaxTxGroupSize, "call": cp.MaxAppProgramCost, "sign": int(cp.LogicSigMaxCost)}
	if !maps.Equal(all.Limits, limits) {
		t.Errorf("limits %v, the node has %v", all.Limits, limits)
	}
	// The bounds take any input of a call for as long as a value can be.
	if longest := min(cp.MaxAbsoluteTotalArgLen, cp.MaxAbsoluteTxnNoteBytes, int(cp.MaxAbsoluteLogicSigArgsSize)); longest < config.MaxAVMBytesSize {
		t.Errorf("no argument or note has more than %d bytes", longest)
	}
	names, exact := map[string]bool{}, 0
	worst := 1.0
	for _, p := range list {
		spec := opcodeAt(p.Bin, p.PC)
		if spec.Name != p.Name {
			t.Fatalf("%s: found %s at pc %d", p.Name, spec.Name, p.PC)
		}
		names[p.Name] = true
		stack := make([]basics.TealValue, len(p.Args))
		var sizes []int
		for i, b := range p.Args {
			stack[i] = basics.TealValue{Type: basics.TealBytesType, Bytes: string(b)}
			sizes = append(sizes, len(b))
		}
		want := price(spec.Cost, p.Bin, p.PC, stack)
		if p.Known < want || p.Sized < want || p.Most < want || p.Exact && (p.Known != want || p.Sized != want) {
			t.Errorf("%s of %v bytes at pc %d costs %d, not %d, %d or %d", p.Name, sizes, p.PC, want, p.Known, p.Sized, p.Most)
		}
		if p.Known == want {
			exact++
		}
		worst = max(worst, float64(p.Known)/float64(want))
	}
	for name := range avm.OpsByName[version] {
		if !names[name] {
			t.Errorf("%s has no price", name)
		}
	}
	t.Logf("%d prices of %d instructions, %d of them exact, the others at most %.2f times too high", len(list), len(names), exact, worst)
}

// Each method of the fixture runs with the arguments that make it take the
// most. The bounds must be reached, not only kept.
func TestM1Usage(t *testing.T) {
	fixture(t, "usage", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(0, 0, 0, 0, ""))
		w.must("fund", w.pay(0, 10_000_000))
		w.ends(c, "approve", "", w.app(1, ""))
		small := w.app(3, "")
		small.ApplicationID = 0
		small.ApprovalProgram, small.ClearStateProgram = teal(t, 11, "int 1"), teal(t, 11, "int 1")
		other := w.must("other", small).Txns[0].Txn.ApplyData.ApplicationID
		data := func(n int) []byte { return encode(t, "byte[]", make([]byte, n)) }
		bare := func(sig string, args ...[]byte) tx.Transaction {
			a := w.app(1, method(sig), args...)
			a.Fee.Raw = 10_000
			return a
		}
		run := func(a tx.Transaction) {
			t.Helper()
			for _, name := range []string{"fixed", "n:" + string(word(0)), "n:" + string(word(1)), "n:" + string(word(2))} {
				a.Boxes = append(a.Boxes, tx.BoxRef{Name: []byte(name)})
			}
			a.ForeignApps = []basics.AppIndex{other}
			w.ends(c, "approve", "", a, w.app(2, ""))
		}
		for _, n := range []int{0, 1, 32, 63, 64, 65, 200} {
			run(bare("digest(byte[])void", data(n)))
			run(bare("anything(byte[])void", data(n)))
		}
		run(bare("anything(byte[])void", data(4094)))
		w.ends(c, "trap", "long", bare("digest(byte[])void", data(201)))
		run(bare("callers(byte[])void", data(64)))
		for which := range uint64(3) {
			run(bare("arms(uint64,byte[])void", word(which), data(100)))
		}
		for i := range uint64(6) {
			run(bare("lines(uint64)void", word(i+1)))
			run(bare("store(uint64)void", word(i+1)))
			run(bare("send(uint64,uint64)void", word(i+1), word(uint64(other))))
			for j := range uint64(6) {
				for end := range uint64(5) {
					run(bare("jumps(uint64,uint64,uint64)void", word(i), word(j), word(end)))
				}
			}
		}
		leave := bare("", nil)
		leave.ApplicationArgs = nil
		leave.OnCompletion = tx.ClearStateOC
		// The program lets nobody opt in, so an earlier one does.
		w.id = 0
		w.setup("", 0, 0)
		opt := w.app(1, "")
		opt.OnCompletion = tx.OptInOC
		w.must("opt in", opt)
		w.update()
		leave.ApplicationID = w.id
		w.ends(c, "approve", "", leave)
	})
	k := lookup(crypto.Hash(built(t, "usage").pair.approval))
	for _, r := range k.routes {
		if r.name == "callers(byte[])void" {
			continue
		}
		if r.cost != r.Resources.Cost.n || r.stack != r.Resources.Stack {
			t.Errorf("%s: cost %d of %d, stack %d of %d", r.name, r.cost, r.Resources.Cost.n, r.stack, r.Resources.Stack)
		}
	}
}

// The comparison must count every byte that a box instruction makes dirty. The
// programs and the expected numbers come from here, not from the compiler.
func TestM1BoxBytes(t *testing.T) {
	steps := []struct {
		ops  [][2]string // operands after the name, instruction
		want int
	}{
		{[][2]string{{"int 100", "create"}}, 100},
		{[][2]string{{"int 100", "create"}}, 0}, // it is there
		{[][2]string{{"int 100\nbzero", "put"}}, 100},
		{[][2]string{{"int 7\nbyte \"abc\"", "replace"}}, 100},
		{[][2]string{{"int 7\nint 1\nbyte \"abc\"", "splice"}}, 100},
		{[][2]string{{"int 150", "resize"}}, 150},
		{[][2]string{{"int 20", "resize"}}, 20},
		{[][2]string{{"int 30", "resize"}, {"int 30\nbzero", "put"}, {"int 0\nbyte \"abc\"", "replace"}}, 90},
		{[][2]string{{"int 0\nint 9", "extract"}, {"", "len"}, {"", "get"}, {"", "del"}}, 0},
		{[][2]string{{"int 9\nbzero", "put"}}, 9}, // a new box
	}
	results := map[string]int{"create": 1, "extract": 1, "len": 2, "get": 2, "del": 1}
	for _, other := range []bool{false, true} {
		body, labels := "", ""
		for i, s := range steps {
			labels += fmt.Sprint(" step", i)
			body += fmt.Sprintf("step%d:\n", i)
			for _, op := range s.ops {
				if other {
					body += "global CurrentApplicationID\nbyte \"b\"\n" + op[0] + "\napp_box_" + op[1] + "\n"
				} else {
					body += "byte \"b\"\n" + op[0] + "\nbox_" + op[1] + "\n"
				}
				body += strings.Repeat("pop\n", results[op[1]])
			}
			body += "int 1\nreturn\n"
		}
		code, e := avm.AssembleString(fmt.Sprintf("#pragma version %d\ntxn ApplicationID\nbz done\ntxna ApplicationArgs 0\nbtoi\nswitch%s\ndone:\nint 1\nreturn\n%s", version, labels, body))
		check(t, e)
		w := open(t, "TEAL", pair{code.Program, teal(t, version, "int 1")})
		defer w.l.Close()
		w.must("create", w.create(0, 0, 0, 0, ""))
		w.must("fund", w.pay(0, 1_000_000))
		k := &subject{name: "steps", part: "approval", code: code.Program, ops: map[int]*avm.OpSpec{}}
		for i, s := range steps {
			a := w.app(0, "")
			a.ApplicationArgs, a.Boxes = [][]byte{word(uint64(i))}, []tx.BoxRef{{Name: []byte("b")}}
			r := w.must(fmt.Sprint("step ", i), a).Txns[0]
			for _, unit := range r.Trace.ApprovalProgramTrace {
				k.ops[unit.PC] = opcodeAt(code.Program, unit.PC)
			}
			for _, less := range []int{0, 1} {
				promise, found := claimedBoxes{Written: limit{n: s.want - less}}, false
				k.any.Resources = claims{Boxes: promise}
				if other {
					k.any.Resources = claims{OtherBoxes: promise}
				}
				v := visit{w: w, complain: func(format string, args ...any) {
					found = found || strings.Contains(fmt.Sprintf(format, args...), "box bytes")
				}}
				v.replay(k, r.Trace.ApprovalProgramTrace, r.Trace, &r.Txn)
				if found != (less > 0) {
					t.Errorf("other %v, step %d %v: a promise of %d bytes is refused: %v", other, i, s.ops, s.want-less, found)
				}
			}
		}
	}
}
