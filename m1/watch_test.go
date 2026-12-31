//go:build goavm_m0

package logic

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/algorand/go-algorand/crypto"
	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
	avm "github.com/algorand/go-algorand/data/transactions/logic"
	"github.com/algorand/go-algorand/ledger/simulation"
)

// A message or a source text does not say which call of a helper failed. What
// the failing instruction looked at does: the second argument, the key "admin",
// the amount of the first payment. A replay of the trace finds that out for the
// original and for the port, without any help from the compiler or its maps.

// origins is a sorted list of the inputs that a value was computed from, with
// bars between them. It is empty for constants.
type origins string

// untracked stands for values of the ledger that have no other origin, such as
// the time. They tell nothing.
const untracked origins = "ledger"

func (o origins) with(more origins) origins {
	if o == more || more == "" || more == untracked && o != "" {
		return o
	}
	if o == "" || o == untracked {
		return more
	}
	list := append(strings.Split(string(o), "|"), strings.Split(string(more), "|")...)
	slices.Sort(list)
	return origins(strings.Join(slices.Compact(list), "|"))
}

// fits compares the inputs of a failure of the original with those of the port.
// One of them can test two values at once where the other tests one after the
// other. Constants have no origin, and an original without any tells nothing.
func (o origins) fits(port origins) bool {
	return o == "" || o == untracked || port != "" && (o.with(port) == o || o.with(port) == port)
}

type traced struct {
	basics.TealValue
	from origins
}

// inputs of the failing instructions of one world: by record, and by program
// counter, since the tested program can run at several levels of a group.
type inputs map[int]map[int]origins

// tracked has the worlds of the comparisons that run now.
var tracked sync.Map

var everyOpcode = sync.OnceValue(func() map[[3]byte]*avm.OpSpec {
	table := map[[3]byte]*avm.OpSpec{}
	for v := byte(7); v <= 14; v++ {
		for _, spec := range avm.OpcodesByVersion(uint64(v)) {
			table[[3]byte{v, spec.Opcode, spec.SubOpcode}] = &spec
		}
	}
	return table
})

// The files are initialized in the order of their names, so this one comes
// after the comparison with the manifests. TestM1Origins fails if
// it is not reached.
func init() {
	manifests := watch
	watch = func(w *world, signed []tx.SignedTxn, r simulation.TxnGroupResult) {
		w.t.Helper()
		manifests(w, signed, r)
		w.note(r)
	}
}

// note remembers what the tested program looked at last, wherever it stands on
// the path of a failure.
func (w *world) note(r simulation.TxnGroupResult) {
	w.t.Helper()
	seen, ok := tracked.Load(w)
	if !ok || r.FailureMessage == "" || len(r.FailedAt) == 0 {
		return
	}
	found := map[int]origins{}
	tr, own := r.Txns[r.FailedAt[0]].Trace, crypto.Hash(w.code.approval)
	at := r.FailedAt[0] // in its group, or in that of the inner transactions
	for _, next := range append(slices.Clone(r.FailedAt[1:]), -1) {
		if tr == nil {
			break
		}
		if ops := tr.ApprovalProgramTrace; len(ops) > 0 && tr.ApprovalProgramHash == own {
			found[ops[len(ops)-1].PC] = lookedAt(w.code.approval, ops, at)
		}
		if next < 0 || next >= len(tr.InnerTraces) {
			break
		}
		tr, at = &tr.InnerTraces[next], next
	}
	seen.(inputs)[len(w.records)] = found
}

// of is what the failing instruction of a record looked at.
func (in inputs) of(step int, r record) (origins, bool) {
	pc, e := strconv.Atoi(failurePC(r))
	if e != nil {
		return "", false
	}
	o, ok := in[step][pc]
	return o, ok
}

// lookedAt replays a trace up to its last instruction and returns the inputs of
// that one. One without operands, such as err, or with constants alone was chosen
// by the last branch, so it has the inputs of that. A value that the program has
// stored before has the inputs that it had then. index is the place of the
// transaction in its group.
func lookedAt(code []byte, trace []simulation.OpcodeTraceUnit, index int) origins {
	var stack []traced
	var frames []int
	var slots [256]origins
	var branch origins
	stored := map[origins]origins{}
	submitted, creates, deletes := 0, true, false
	for i, unit := range trace {
		key := [3]byte{code[0], code[unit.PC]}
		spec := everyOpcode()[key]
		if spec == nil {
			key[2] = code[unit.PC+1]
			spec = everyOpcode()[key]
		}
		imm := func(n int) int { return int(code[unit.PC+n]) }
		top := func(n int) traced { return stack[len(stack)-1-n] }
		var read origins
		if len(stack) >= len(spec.Arg.Types) {
			read = input(spec.Name, imm, top, index)
		}
		var operands origins
		for n := range min(len(spec.Arg.Types), len(stack)) {
			operands = operands.with(top(n).from)
		}
		switch spec.Name {
		case "itxn_begin":
			creates, deletes = true, false
		case "itxn_field":
			switch avm.TxnFieldNames[imm(1)] {
			case "ApplicationID":
				creates = false
			case "OnCompletion":
				deletes = top(0).Uint == uint64(tx.DeleteApplicationOC)
			}
		case "itxn_submit":
			// An application that is deleted by its creation only brings budget.
			// A port may need another number of them.
			if read = origins(fmt.Sprint("submission ", submitted)); !creates || !deletes {
				submitted++
			}
		case "bz", "bnz", "switch":
			branch = operands
		case "match":
			branch = top(0).from
		case "itxn", "itxna", "itxnas", "gitxn", "gitxna", "gitxnas":
			read = origins(fmt.Sprint("answer ", submitted-1))
		case "global", "block", "balance", "min_balance", "online_stake", "acct_params_get", "voter_params_get",
			"asset_holding_get", "asset_params_get", "app_params_get", "app_opted_in":
			operands = operands.with(untracked)
		}
		if i == len(trace)-1 {
			switch {
			case strings.HasPrefix(string(read), "argument "):
				// It is missing, which a check of their number finds as well.
				read = read.with("NumAppArgs 0")
			case (spec.Name == "app_global_put" || spec.Name == "app_local_put") && top(0).Type == basics.TealUintType:
				// Any number fits, so only the place can be refused.
				if operands = top(1).from; spec.Name == "app_local_put" {
					operands = operands.with(top(2).from)
				}
			}
			if read = read.with(operands); read == "" {
				return branch
			}
			return read
		}
		popped := slices.Clone(stack[len(stack)-unit.StackPopCount:])
		if spec.Name == "itxn_submit" {
			popped, unit.StackAdded = nil, nil // the node repeats the counts of the inner program
		}
		stack = stack[:len(stack)-len(popped)]
		last := len(popped) - 1
		from := func(n int) origins { return "" }
		switch spec.Name {
		case "dup", "dup2", "dupn":
			from = func(n int) origins { return popped[n%len(popped)].from }
		case "swap", "cover":
			from = func(n int) origins { return popped[(n+last)%len(popped)].from }
		case "uncover":
			from = func(n int) origins { return popped[(n+1)%len(popped)].from }
		case "bury", "frame_bury":
			from = func(n int) origins {
				if n == 0 {
					return popped[last].from
				}
				return popped[n].from
			}
		case "retsub":
			// With a frame it returns the lowest values above the arguments, and
			// drops what lies on them. Without one it moves nothing.
			first := frames[len(frames)-1] - len(stack) // the results make the stack longer
			from = func(n int) origins { return popped[first+n].from }
		case "dig":
			at := stack[len(stack)-1-imm(1)].from
			from = func(int) origins { return at }
		case "frame_dig":
			at := stack[frames[len(frames)-1]+int(int8(imm(1)))].from
			from = func(int) origins { return at }
		case "load":
			from = func(int) origins { return slots[imm(1)] }
		case "loads":
			from = func(int) origins { return slots[popped[0].Uint] }
		case "store":
			slots[imm(1)] = popped[0].from
		case "stores":
			slots[popped[0].Uint] = popped[1].from
		default:
			all := read
			if all == "" {
				all = operands
			}
			switch spec.Name {
			case "app_global_put":
				stored[read] = popped[last].from
			case "app_global_get", "app_global_get_ex":
				if from, ok := stored[read]; ok && (spec.Name == "app_global_get" || popped[0].Uint == 0) {
					all = from
				}
			}
			from = func(int) origins { return all }
		}
		for n, v := range unit.StackAdded {
			stack = append(stack, traced{v, from(n)})
		}
		switch spec.Name {
		case "callsub":
			frames = append(frames, len(stack))
		case "retsub":
			frames = frames[:len(frames)-1]
		}
	}
	return ""
}

// input names what an instruction reads from outside the program.
func input(name string, imm func(int) int, top func(int) traced, index int) origins {
	field := func(n int) string { return avm.TxnFieldNames[imm(n)] }
	member := func(group any, what string, element any) origins {
		at := fmt.Sprint(what, " ", element)
		switch {
		case fmt.Sprint(group) != fmt.Sprint(index):
			return origins(fmt.Sprint("member ", group, " ", at))
		case what == "ApplicationArgs":
			return origins(fmt.Sprint("argument ", element))
		case at == "Applications 0" || at == "Sender 0":
			return "" // the application and the sender are known without a group
		}
		return origins(at)
	}
	switch name {
	case "txn":
		return member(index, field(1), 0)
	case "txna":
		return member(index, field(1), imm(2))
	case "txnas":
		return member(index, field(1), top(0).Uint)
	case "gtxn":
		return member(imm(1), field(2), 0)
	case "gtxna":
		return member(imm(1), field(2), imm(3))
	case "gtxnas":
		return member(imm(1), field(2), top(0).Uint)
	case "gtxns":
		return member(top(0).Uint, field(1), 0)
	case "gtxnsa":
		return member(top(0).Uint, field(1), imm(2))
	case "gtxnsas":
		return member(top(1).Uint, field(1), top(0).Uint)
	case "app_global_get", "app_global_get_ex", "app_global_del", "app_local_get", "app_local_get_ex", "app_local_del":
		return origins(fmt.Sprintf("key %x", top(0).Bytes))
	case "app_global_put", "app_local_put":
		return origins(fmt.Sprintf("key %x", top(1).Bytes))
	case "box_get", "box_len", "box_del":
		return origins(fmt.Sprintf("box %x", top(0).Bytes))
	case "box_put", "box_create", "box_resize":
		return origins(fmt.Sprintf("box %x", top(1).Bytes))
	case "box_extract", "box_replace":
		return origins(fmt.Sprintf("box %x", top(2).Bytes))
	case "box_splice":
		return origins(fmt.Sprintf("box %x", top(3).Bytes))
	}
	return ""
}

// TestM1Origins follows values through every instruction that moves them.
func TestM1Origins(t *testing.T) {
	const a, b, c, fail = "txna ApplicationArgs 0; ", "txna ApplicationArgs 1; ", "txna ApplicationArgs 2; ", "len; !; assert; "
	for _, x := range [][2]string{
		{a + b + fail, "argument 1"},
		{a + b + "swap; " + fail, "argument 0"},
		{a + b + c + "cover 2; " + fail, "argument 1"},
		{a + b + c + "cover 2; popn 2; " + fail, "argument 2"},
		{a + b + c + "uncover 2; " + fail, "argument 0"},
		{a + b + c + "uncover 2; pop; " + fail, "argument 2"},
		{a + b + c + "dig 2; " + fail, "argument 0"},
		{a + b + c + "bury 2; pop; " + fail, "argument 2"},
		{a + b + c + "bury 2; " + fail, "argument 1"},
		{a + b + "dup2; pop; " + fail, "argument 0"},
		{a + b + "dup; pop; " + fail, "argument 1"},
		{a + b + "dupn 3; popn 3; " + fail, "argument 1"},
		{a + b + "dupn 3; popn 4; " + fail, "argument 0"},
		{a + b + "store 1; store 2; load 1; " + fail, "argument 1"},
		{"int 7; " + a + "stores; int 7; loads; " + fail, "argument 0"},
		{a + b + "callsub f; " + fail + "f: proto 2 1; frame_dig -2; retsub", "argument 0"},
		{a + b + "callsub f; " + fail + "f: proto 2 1; " + c + "frame_bury -2; frame_dig -2; retsub", "argument 2"},
		{a + b + "callsub f; pop; " + fail + "f: proto 1 1; frame_dig -1; retsub", "argument 0"},
		{a + b + "callsub f; " + fail + "f: swap; retsub", "argument 0"},
		{a + "callsub f; " + fail + "f: proto 1 1; " + b + c + "retsub", "argument 1"},
		{"callsub f; pop; " + fail + "f: proto 0 2; " + a + b + c + "retsub", "argument 0"},
		{"callsub f; swap; pop; " + fail + "f: proto 0 2; " + a + b + c + "retsub", "argument 1"},
		{a + "callsub g; " + fail + "g: proto 1 1; " + b + "callsub f; pop; retsub; f: proto 0 1; " + c + a + "retsub", "argument 1"},
		{"byte \"k\"; " + a + "len; app_global_put", "key 6b"},
		{"byte \"k\"; int 128; bzero; " + a + "concat; app_global_put", "argument 0|key 6b"},
		{a + b + "concat; " + fail, "argument 0|argument 1"},
		{"int 9; txnas ApplicationArgs; " + fail, "NumAppArgs 0|argument 9"},
		{"txna ApplicationArgs 7; " + fail, "NumAppArgs 0|argument 7"},
		{"txn NumAppArgs; int 7; >; assert", "NumAppArgs 0"},
		{"byte \"k\"; " + a + "app_global_put; byte \"k\"; app_global_get; " + fail, "argument 0"},
		{"byte \"k\"; app_global_get; !; !; assert", "key 6b"},
		{"byte \"k\"; " + a + "app_global_put; int 0; byte \"k\"; app_global_get_ex; pop; " + fail, "argument 0"},
		{a + "len; bz f; int 0; assert; f: int 1; return", "argument 0"},
		{"byte \"k\"; " + a + "app_global_put; " + b + fail, "argument 1"},
		{"byte \"key\"; box_len; assert; pop", "box 6b6579"},
		{"gtxn 0 Sender; " + fail, ""},
		{"gtxn 0 Fee; !; assert", "Fee 0"},
		{"itxn_begin; int pay; itxn_field TypeEnum; " + a + "len; itxn_field Amount; itxn_submit", "submission 0"},
		{"itxn_begin; int pay; itxn_field TypeEnum; int 0; itxn_field Fee; itxn_submit; itxn Amount; assert", "answer 0"},
		{a + "len; global MinTxnFee; >; assert", "argument 0"},
		{"global MinTxnFee; !; assert", "ledger"},
		{a + "err", ""},
		{a + b + "len; !; bnz f; pop; err; f: pop; int 0; assert", "argument 1"},
		{a + b + "len; bz f; int 2; byte \"x\"; dig 2; match f; err; f: int 1; return", "argument 0"},
	} {
		w := openFrom(t, "R2", pair{teal(t, version, strings.ReplaceAll(x[0], "; ", "\n")+"\nint 1"), teal(t, version, "int 1")})
		seen := inputs{}
		tracked.Store(w, seen)
		create := w.create(0, 1, 0, 0, hexOf("a"), []byte("b"), []byte("c"))
		create.Fee.Raw = 2000 // for an inner transaction
		w.run("origin", create)
		if got, ok := seen.of(0, w.records[0]); !ok || string(got) != x[1] {
			t.Errorf("%s: failed on %q, want %q: %s", x[0], got, x[1], w.records[0].Failure)
		}
		tracked.Delete(w)
		w.l.Close()
	}
}
