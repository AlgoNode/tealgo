package lower

import (
	"maps"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// pure lists the operations that PuyaPy drops together with an unused result,
// even where they would fail. Our optimizer keeps those, because TealGo
// promises every failure of the source.
var pure = map[string]bool{"app_global_get_ex": true, "app_local_get_ex": true, "box_get": true, "box_len": true, "box_extract": true, ir.OpConst: true, ir.OpGet: true, ir.OpView: true, ir.OpTrust: true}

func init() {
	for _, op := range strings.Fields("+ - * / % exp shl shr & | ^ ~ ! == != < <= > >= && || len itob btoi concat extract extract3 substring3 replace2 replace3 " +
		"extract_uint16 extract_uint32 extract_uint64 getbyte setbyte getbit setbit select bzero b+ b- b* b/ b% b& b| b^ b~ b== b!= b< b<= b> b>= bsqrt sqrt bitlen addw mulw sha256 txn txna txnas global " +
		"gtxns gtxnsa gtxnsas itxn itxna itxnas gitxn gitxna gitxnas acct_params_get app_params_get asset_holding_get asset_params_get block json_ref app_global_get app_local_get " +
		"loads load gloadss gaids app_opted_in args balance min_balance base64_decode divmodw divw ecdsa_pk_decompress ecdsa_pk_recover ecdsa_verify " +
		"ed25519verify ed25519verify_bare expw falcon_verify keccak256 sha3_256 sha512 sha512_256 sumhash512 poseidon2 vrf_verify " +
		"ec_add ec_map_to ec_multi_scalar_mul ec_pairing_check ec_scalar_mul ec_subgroup_check") {
		pure[op] = true
	}
}

// tie marks the checks among the instructions that f adds. They go away with the
// operation behind them if nobody uses its result.
func (b *body) tie(f func() *ir.Value) *ir.Value {
	at, from := b.Cur, len(b.Cur.Code)
	v := f()
	if b.Cur != at {
		return v
	}
	added := at.Code[from:]
	for i := len(added) - 1; i >= 0; i-- {
		if added[i].Op == "assert" {
			for _, in := range added[:i+1] {
				b.tied[in] = true
			}
			break
		}
	}
	return v
}

// discard removes what only leads to unused results, also variables and calls.
// The functions that f calls go first.
func (u *unit) discard(f *ir.Func, seen map[*ir.Func]bool) {
	if seen[f] {
		return
	}
	seen[f] = true
	for _, b := range f.Blocks {
		for _, in := range b.Code {
			if in.Op == ir.OpCall {
				u.discard(in.Callee, seen)
			}
		}
	}
	u.turning(f)
	for late, changed := false, true; changed || !late; {
		if !changed {
			// PuyaPy looks at the branches later than at unused values. By then
			// these checks are operations of their own, which stay.
			late = true
			for _, b := range f.Blocks {
				for _, in := range b.Code {
					if u.stays[in] {
						u.firm[in] = true
						delete(u.tied, in)
					}
				}
			}
		}
		changed = false
		used := maps.Clone(u.placed)
		for _, b := range f.Blocks {
			for _, v := range b.Args {
				used[v] = true
			}
			for _, in := range b.Code {
				for _, v := range in.Args {
					used[v] = true
				}
			}
		}
		wanted := used
		if !late {
			wanted = maps.Clone(used)
			maps.Copy(wanted, u.tested)
		}
		changed = unread(f, wanted)
		if late {
			changed = shorten(f) || changed
		}
		out := f.Live()
		for _, b := range f.Blocks {
			live, kept, gone := out[b], []*ir.Instr{}, false
			for _, in := range slices.Backward(b.Code) {
				needed := u.firm[in] || !pure[in.Op] && !(in.Op == ir.OpCall && u.idle(in.Callee, nil))
				for _, r := range in.Res {
					needed = needed || used[r]
				}
				if in.Op == ir.OpSet {
					needed = live[in.Local.Slot]
					delete(live, in.Local.Slot)
				}
				if raw := u.found[in]; raw != nil {
					needed = used[raw]
				}
				if in.Limit || u.tied[in] { // belongs to the operation behind it
					needed = !gone
				} else {
					gone = !needed
				}
				if !needed {
					changed = true
					continue
				}
				if in.Op == ir.OpGet {
					live[in.Local.Slot] = true
				}
				kept = append(kept, in)
			}
			slices.Reverse(kept)
			b.Code = kept
		}
	}
}

// meeting is a variable at the start of a block that several blocks lead to.
type meeting struct {
	at   *ir.Block
	slot int
}

// turning keeps the values of a variable that a loop leaves alone on some of its
// ways, if somebody reads it there or later, also for nothing. What it has in
// one turn then depends on the turn before, and PuyaPy only removes values that
// no other one depends on.
func (u *unit) turning(f *ir.Func) {
	before, made := map[*ir.Block][]*ir.Block{}, map[*ir.Value]func() any{}
	// has finds what a variable has after n operations of a block: a value, a
	// meeting, or nothing for a parameter.
	var has func(b *ir.Block, n, slot int) any
	origin := func(v *ir.Value) any {
		if from := made[v]; from != nil {
			return from()
		}
		return v
	}
	has = func(b *ir.Block, n, slot int) any {
		for _, in := range slices.Backward(b.Code[:n]) {
			if in.Op == ir.OpSet && in.Local.Slot == slot {
				return origin(in.Args[0])
			}
		}
		switch from := before[b]; len(from) {
		case 0:
			return nil
		case 1:
			return has(from[0], len(from[0].Code), slot)
		}
		return meeting{b, slot}
	}
	for _, b := range f.Blocks {
		for _, to := range b.To {
			if !slices.Contains(before[to], b) {
				before[to] = append(before[to], b)
			}
		}
		for i, in := range b.Code {
			if in.Op == ir.OpGet {
				made[in.Res[0]] = func() any { return has(b, i, in.Local.Slot) }
			} else if in.Op == ir.OpView {
				made[in.Res[0]] = func() any { return origin(in.Args[0]) }
			}
		}
	}
	comes := map[meeting][]any{} // the different values that meet
	var meet func(x any)
	meet = func(x any) {
		if m, ok := x.(meeting); ok && comes[m] == nil {
			comes[m] = []any{}
			for _, p := range before[m.at] {
				if v := has(p, len(p.Code), m.slot); !slices.Contains(comes[m], v) {
					comes[m] = append(comes[m], v)
					meet(v)
				}
			}
		}
	}
	for v := range made {
		meet(origin(v))
	}
	for again := true; again; { // one that only has one value is that value
		again = false
		for m, list := range comes {
			if list = slices.DeleteFunc(list, func(v any) bool { return v == any(m) }); len(list) == 1 {
				again = true
				delete(comes, m)
				for other, from := range comes {
					var now []any
					for _, v := range from {
						if v == any(m) {
							v = list[0]
						}
						if !slices.Contains(now, v) {
							now = append(now, v)
						}
					}
					comes[other] = now
				}
			}
		}
	}
	// above finds all that a value can come from.
	above := func(m meeting) map[any]bool {
		all := map[any]bool{}
		for list := []any{m}; len(list) > 0; list = list[1:] {
			if at, ok := list[0].(meeting); ok {
				for _, v := range comes[at] {
					if !all[v] {
						all[v], list = true, append(list, v)
					}
				}
			}
		}
		return all
	}
	for m := range comes {
		all := above(m)
		outside := map[any]bool{} // of the loop that leads back to m, if there is one
		for x := range all {
			if at, ok := x.(meeting); ok && above(at)[m] {
				for _, v := range comes[at] {
					if to, ok := v.(meeting); !ok || !above(to)[m] {
						outside[v] = true
					}
				}
			}
		}
		if len(outside) == 0 {
			continue
		}
		for x := range all {
			if v, ok := x.(*ir.Value); ok {
				u.placed[v] = true
			}
		}
	}
}

// unread takes away the parameters of blocks that nobody uses.
func unread(f *ir.Func, used map[*ir.Value]bool) (changed bool) {
	for _, b := range f.Blocks {
		if b.Exit == ir.Jump && len(b.Args) > 0 {
			var args []*ir.Value
			for i, v := range b.Args {
				if used[b.To[0].Params[i]] {
					args = append(args, v)
				}
			}
			changed = changed || len(args) < len(b.Args)
			b.Args = args
		}
	}
	for _, b := range f.Blocks {
		b.Params = slices.DeleteFunc(b.Params, func(v *ir.Value) bool { return b != f.Blocks[0] && !used[v] })
	}
	return changed
}

// shorten takes away branches that go to the same place on all ways. What only
// decides such a branch is unused then.
func shorten(f *ir.Func) (changed bool) {
	end := func(b *ir.Block) *ir.Block {
		for range f.Blocks {
			if len(b.Code) > 0 || b.Exit != ir.Jump || len(b.Args) > 0 {
				break
			}
			b = b.To[0]
		}
		return b
	}
	reached := map[*ir.Block]bool{f.Blocks[0]: true}
	for _, b := range f.Blocks {
		if b.Exit != ir.Branch && b.Exit != ir.Match {
			continue
		}
		to := end(b.To[0])
		if !slices.ContainsFunc(b.To, func(x *ir.Block) bool { return end(x) != to }) {
			b.Exit, b.Args, b.Cases, b.To, changed = ir.Jump, nil, nil, []*ir.Block{to}, true
		}
	}
	for list := f.Blocks[:1:1]; len(list) > 0; list = list[1:] {
		for _, to := range list[0].To {
			if !reached[to] {
				reached[to], list = true, append(list, to)
			}
		}
	}
	f.Blocks = slices.DeleteFunc(f.Blocks, func(b *ir.Block) bool { return !reached[b] })
	return changed
}

// forget takes the changed parameters from the results of functions that only
// the router calls, which has no use for them.
func (u *unit) forget() {
	u.busy = map[*ir.Func]bool{}
	for f := range u.functions() {
		for _, b := range f.Blocks {
			for _, in := range b.Code {
				u.busy[in.Callee] = true
			}
		}
	}
	for _, f := range u.Functions {
		fn := u.done[f]
		if fn == nil || u.busy[fn] || len(f.Outs) == 0 {
			continue
		}
		n := len(u.kinds(f.Result, f.Def))
		fn.Results = fn.Results[:n]
		for _, b := range fn.Blocks {
			if b.Exit == ir.Return {
				b.Args = b.Args[:n]
			}
		}
	}
}

// idle reports whether a function only computes its result. PuyaPy keeps loops,
// and also calls that it does not put in line. We cannot tell which ones, but a
// function that calls itself is one of them. The loops of the ARC-4 code are
// not from the source and always end.
func (u *unit) idle(f *ir.Func, above []*ir.Func) bool {
	if slices.Contains(above, f) {
		return false
	}
	above = append(above, f)
	source := false
	for _, fn := range u.done {
		source = source || fn == f
	}
	for _, b := range f.Blocks {
		if b.Exit == ir.Trap || b.Exit == ir.Finish || b.Turns > 0 && source {
			return false
		}
		for _, in := range b.Code {
			if u.found[in] != nil {
				continue
			}
			if slices.ContainsFunc(in.Res, func(v *ir.Value) bool { return u.placed[v] }) {
				return false
			}
			if u.firm[in] || !pure[in.Op] && in.Op != ir.OpSet && !(in.Op == ir.OpCall && u.idle(in.Callee, above)) && !in.Limit && !u.tied[in] {
				return false
			}
		}
	}
	return true
}
