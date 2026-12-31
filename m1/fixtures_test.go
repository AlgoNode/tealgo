//go:build goavm_m0

package logic

import (
	"bytes"
	"fmt"
	"math/bits"
	"math/rand"
	"testing"

	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
	"github.com/algorand/go-algorand/ledger/simulation"
)

func u(n uint64) basics.TealValue { return basics.TealValue{Type: basics.TealUintType, Uint: n} }
func s(b string) basics.TealValue { return basics.TealValue{Type: basics.TealBytesType, Bytes: b} }

// fixture opens one ledger for a build and saves its record at the end.
func fixture(t *testing.T, name string, use func(w *world, c *compiled)) {
	c := built(t, name)
	w := open(t, "TealGo", c.pair)
	defer w.l.Close()
	use(w, c)
	save(t, t.Name(), w.records)
	peak := 0
	for _, r := range w.records {
		peak = max(peak, r.Cost)
	}
	t.Logf("%s: %d groups, %d + %d bytes, peak cost %d", name, len(w.records), len(c.pair.approval), len(c.clear), peak)
}

func (w *world) create(uints, byteSlices, localUints, localBytes uint64, sel string, args ...[]byte) tx.Transaction {
	a := w.app(0, sel, args...)
	a.ApplicationID = 0
	a.ApprovalProgram, a.ClearStateProgram = w.code.approval, w.code.clear
	a.GlobalStateSchema = basics.StateSchema{NumUint: uints, NumByteSlice: byteSlices}
	a.LocalStateSchema = basics.StateSchema{NumUint: localUints, NumByteSlice: localBytes}
	return a
}

// discarded is the outcome of a group whose clear program fails. The ledger
// approves the group and removes the local state all the same.
const discarded = "discarded"

// clears checks that each clear program of an approved group ran, and that it
// approved or, if discarded is true, failed. Nothing else tells these apart.
func (w *world) clears(r simulation.TxnGroupResult, discarded bool) {
	w.t.Helper()
	for i, a := range r.Txns {
		if a.Txn.Txn.OnCompletion != tx.ClearStateOC || a.Txn.Txn.ApplicationID == 0 {
			continue
		}
		if tr := a.Trace; tr.ClearStateRollback != discarded || !discarded && len(tr.ClearStateProgramTrace) == 0 {
			w.t.Fatalf("clear program of member %d: rollback %t %s, %d instructions", i, tr.ClearStateRollback, tr.ClearStateRollbackError, len(tr.ClearStateProgramTrace))
		}
	}
}

// ends asserts the outcome class and, for failures, the source operation.
func (w *world) ends(c *compiled, outcome, site string, group ...tx.Transaction) simulation.TxnGroupResult {
	w.t.Helper()
	failing := outcome == discarded
	if failing {
		outcome = "approve"
	}
	target := w.id
	if group[0].ApplicationID == 0 {
		target = 0
	}
	name := fmt.Sprintf("%02d.%s.%s", len(w.records), outcome, site)
	r := w.runAt(target, name, group...)
	last := &w.records[len(w.records)-1]
	if last.Result.Outcome != outcome {
		w.t.Fatalf("%s: got %s: %s", name, last.Result.Outcome, r.FailureMessage)
	}
	if outcome == "approve" {
		w.clears(r, failing)
	}
	if outcome == "trap" || site != "" {
		last.Result.Site = c.site(w.t, failurePC(*last)) // TestOtherRecords compares it
	}
	if site != "" && oneLine(last.Result.Site) != oneLine(site) {
		w.t.Fatalf("%s: failed at %q: %s", name, last.Result.Site, r.FailureMessage)
	}
	return r
}

func logs(r simulation.TxnGroupResult) []string { return r.Txns[0].Txn.EvalDelta.Logs }

func (w *world) holds(want map[string]basics.TealValue) {
	w.t.Helper()
	got := w.state()
	if len(got) != len(want) {
		w.t.Fatalf("state %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			w.t.Fatalf("key %s holds %v, want %v", k, got[k], v)
		}
	}
}

func sameLogs(t *testing.T, r simulation.TxnGroupResult, want ...string) {
	t.Helper()
	got := logs(r)
	if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
		t.Fatalf("logs %q, want %q", got, want)
	}
}

// The byte strings below are quoted from the language specification.
func TestM1Counter(t *testing.T) {
	fixture(t, "counter", func(w *world, c *compiled) {
		const add = "ff9a73d6"
		if method("add(uint64)uint64") != add {
			t.Fatal("selector")
		}
		w.ends(c, "approve", "", w.create(1, 0, 0, 0, ""))
		w.holds(map[string]basics.TealValue{"n": u(0)})
		w.ends(c, "approve", "", w.app(2, add, word(41)))
		r := w.ends(c, "approve", "", w.app(3, add, unhex("0000000000000001")))
		sameLogs(t, r, string(unhex("151f7c75000000000000002a")))
		w.holds(map[string]basics.TealValue{"n": u(42)})
		w.ends(c, "trap", "", w.app(3, add, word(1), word(1)))
		w.ends(c, "trap", "", w.app(3, add))
		w.ends(c, "trap", "", w.app(3, add, word(1)[1:]))
		w.ends(c, "trap", "", w.app(3, add, append(word(1), 0)))
		w.ends(c, "trap", "", w.app(3, "ff9a73"))
		w.ends(c, "trap", "", w.app(3, "ff9a73d7", word(1)))
		w.ends(c, "trap", "", w.app(3, ""))
		w.ends(c, "trap", "", w.create(1, 0, 0, 0, add, word(1)))
		w.ends(c, "trap", "old + delta", w.app(3, add, word(^uint64(0))))
		for _, oc := range []tx.OnCompletion{tx.OptInOC, tx.CloseOutOC, tx.DeleteApplicationOC, tx.UpdateApplicationOC} {
			a := w.app(0, add, word(1))
			a.OnCompletion = oc
			if oc == tx.UpdateApplicationOC {
				a.ApprovalProgram, a.ClearStateProgram = w.code.approval, w.code.clear
			}
			w.ends(c, "trap", "", a)
		}
		// A creation without the inferred schema cannot store its counter.
		w.ends(c, "trap", "count = 0", w.create(0, 0, 0, 0, ""))
		w.holds(map[string]basics.TealValue{"n": u(42)})
	})
}

// The same contract written with explicit state operations. Renaming a
// descriptor's variable without its key must not change a byte either.
func TestM1OracleExpansion(t *testing.T) {
	typed, explicit := built(t, "oracle"), built(t, "expanded")
	if !bytes.Equal(typed.pair.approval, explicit.pair.approval) || !bytes.Equal(typed.clear, explicit.clear) {
		t.Fatal("descriptor calls and their expansion differ")
	}
}

// The worked example of the specification, starting at round 499.
func TestM1Oracle(t *testing.T) {
	fixture(t, "oracle", func(w *world, c *compiled) {
		create, publish, quote := method("create(uint64)void"), method("publish(uint64)void"), "4260b66b"
		nominate, cancel, accept := method("nominate(address)void"), method("cancel()void"), method("accept()void")
		if method("quote(uint64)(uint64,uint64)") != quote {
			t.Fatal("selector")
		}
		const alice, bob = 0, 1
		w.id = 0
		pay := w.pay(5, 0)
		pay.Receiver = w.addrs[5]
		until := func(round uint64) {
			for uint64(w.l.Latest())+1 < round {
				w.must("tick", pay)
			}
		}
		price := func(p, round uint64, admin int) map[string]basics.TealValue {
			return map[string]basics.TealValue{"price": u(p), "round": u(round), "admin": s(string(w.addrs[admin][:]))}
		}
		until(499)
		w.ends(c, "trap", "Assert(initial >= 10)", w.create(2, 2, 0, 0, create, word(9)))
		w.ends(c, "approve", "", w.create(2, 2, 0, 0, create, word(125)))
		w.holds(price(125, 499, alice))
		w.ends(c, "trap", "Assert(distance(next, last) <= last/10)", w.app(alice, publish, word(138)))
		w.ends(c, "trap", "admin required", w.app(bob, publish, word(137)))
		w.ends(c, "trap", "Assert(now > updated)", w.app(alice, publish, word(137)), w.app(alice, publish, word(137)))
		w.ends(c, "approve", "", w.app(alice, publish, word(137)))
		w.holds(price(137, 500, alice))
		w.ends(c, "approve", "", w.app(alice, cancel)) // round 501
		r := w.ends(c, "approve", "", w.app(2, quote, word(2)))
		sameLogs(t, r, string(unhex("151f7c75000000000000008900000000000001f4")))
		w.ends(c, "trap", "stale price", w.app(2, quote, word(2)))
		nominee := price(137, 500, alice)
		nominee["pending"] = s(string(w.addrs[bob][:]))
		w.ends(c, "approve", "", w.app(alice, nominate, w.addrs[bob][:]))
		w.holds(nominee)
		w.ends(c, "approve", "", w.app(alice, cancel))
		w.ends(c, "trap", "pending", w.app(bob, accept))
		w.ends(c, "trap", "Assert(next != Zero())", w.app(alice, nominate, make([]byte, 32)))
		w.ends(c, "trap", "Assert(next != txn.Sender)", w.app(alice, nominate, w.addrs[alice][:]))
		w.ends(c, "approve", "", w.app(alice, nominate, w.addrs[bob][:]))
		w.ends(c, "trap", "Assert(txn.Sender == nominee)", w.app(alice, accept))
		w.ends(c, "approve", "", w.app(bob, accept))
		w.holds(price(137, 500, bob))
		w.ends(c, "approve", "", w.app(bob, publish, word(124)))
		w.ends(c, "trap", "admin required", w.app(alice, publish, word(124)))
	})
}

func TestM1Lifecycle(t *testing.T) {
	fixture(t, "lifecycle", func(w *world, c *compiled) {
		visit, status, echo := method("visit()uint64"), method("status(address)(uint64,bool,bool,address,bool)"), method("echo(string,byte[])string")
		with := func(a tx.Transaction, oc tx.OnCompletion) tx.Transaction {
			a.OnCompletion = oc
			if oc == tx.UpdateApplicationOC {
				a.ApprovalProgram, a.ClearStateProgram = w.code.approval, w.code.clear
			}
			return a
		}
		read := func(who int) string {
			a := w.app(4, status, w.addrs[who][:])
			if who != 4 {
				a.Accounts = []basics.Address{w.addrs[who]}
			}
			r := w.ends(c, "approve", "", a)
			return logs(r)[0]
		}
		tuple := func(n uint64, known, exists bool, name basics.Address, note bool) string {
			return ret(t, "(uint64,bool,bool,address,bool)", []any{n, known, exists, name[:], note})
		}
		visits := func(who int) uint64 { return w.account(w.addrs[who]).AppLocalStates[w.id].KeyValue["n"].Uint }
		in := func(who int) bool { _, ok := w.account(w.addrs[who]).AppLocalStates[w.id]; return ok }

		w.ends(c, "false", "", with(w.create(1, 2, 2, 1, ""), tx.DeleteApplicationOC))
		mk := method("make(string,bool)void")
		text := encode(t, "string", "hi")
		w.ends(c, "trap", "Assert(open)", w.create(1, 2, 2, 1, mk, text, []byte{0}))
		w.ends(c, "trap", "", w.create(1, 2, 2, 1, mk, text, []byte{0x40}))
		w.ends(c, "trap", "", w.create(1, 2, 2, 1, mk, text, []byte{0x81}))
		w.ends(c, "trap", "", w.create(1, 2, 2, 1, mk, append(text, 0), []byte{0x80}))
		w.ends(c, "trap", "", w.create(1, 2, 2, 1, mk, text[:1], []byte{0x80}))
		w.ends(c, "approve", "", with(w.create(1, 2, 2, 1, mk, text, []byte{0x80}), tx.DeleteApplicationOC))
		w.id = 0
		w.ends(c, "approve", "", with(w.create(1, 2, 2, 1, ""), tx.OptInOC))
		w.holds(map[string]basics.TealValue{"owner": s(string(w.addrs[0][:]))})
		w.ends(c, "false", "", w.app(2, ""))
		w.ends(c, "false", "", w.app(2, "00000000"))
		w.ends(c, "false", "", with(w.app(2, status, w.addrs[2][:]), tx.OptInOC))
		w.ends(c, "trap", "visits[me]", w.app(2, visit)) // not opted in
		for n := uint64(1); n <= 2; n++ {
			oc := tx.OptInOC
			if n > 1 {
				oc = tx.NoOpOC
			}
			sameLogs(t, w.ends(c, "approve", "", with(w.app(2, visit), oc)), ret(t, "uint64", n))
		}
		if got := read(2); got != tuple(2, true, true, w.addrs[2], false) {
			t.Fatalf("status %x", got)
		}
		if got := read(0); got != tuple(7, false, false, basics.Address{}, false) {
			t.Fatalf("absent status %x", got)
		}
		long := string(make([]byte, 300))
		r := w.ends(c, "approve", "", w.app(4, echo, encode(t, "string", "héllo\xff"), encode(t, "string", long), word(1), nil))
		sameLogs(t, r, ret(t, "string", "héllo\xff"+long+string(word(5))))
		w.ends(c, "trap", "", w.app(4, echo, encode(t, "string", "x")))

		// Clear: false and trapping programs lose their writes but still opt out.
		clear := func(who int, outcome string) { w.ends(c, outcome, "", with(w.app(who, ""), tx.ClearStateOC)) }
		clear(2, "approve")
		if in(2) || w.state()["left"] != u(1) {
			t.Fatal("approving clear")
		}
		for _, n := range []uint64{3, 4} {
			w.ends(c, "approve", "", with(w.app(3, visit), tx.OptInOC))
			for visits(3) < n {
				w.ends(c, "approve", "", w.app(3, visit))
			}
			clear(3, discarded)
			mode := map[uint64]string{3: "0:trap", 4: "0:false"}[n]
			got := w.records[len(w.records)-1].Result.Clear
			if in(3) || w.state()["left"] != u(1) || len(got) != 1 || got[0] != mode {
				t.Fatal("discarded clear", n, got)
			}
		}
		w.ends(c, "pre-execution", "", with(w.app(3, ""), tx.ClearStateOC))

		// The creator joined in the bare creation without running visit.
		w.ends(c, "trap", "guest", with(w.app(0, ""), tx.CloseOutOC))
		w.ends(c, "approve", "", with(w.app(2, visit), tx.OptInOC))
		w.ends(c, "approve", "", with(w.app(2, ""), tx.CloseOutOC))
		if in(2) {
			t.Fatal("close out")
		}
		w.ends(c, "false", "", with(w.app(2, ""), tx.UpdateApplicationOC))
		w.ends(c, "approve", "", with(w.app(0, ""), tx.UpdateApplicationOC))
		w.ends(c, "false", "", with(w.app(2, ""), tx.DeleteApplicationOC))
		w.ends(c, "approve", "", with(w.app(0, ""), tx.DeleteApplicationOC))
		if _, ok := w.account(w.addrs[0]).AppParams[w.id]; ok {
			t.Fatal("delete")
		}
	})
}

func TestM1HeaderOnlyClear(t *testing.T) {
	fixture(t, "headeronly", func(w *world, c *compiled) {
		if string(c.clear) != string([]byte{byte(version)}) {
			t.Fatalf("clear program %x", c.clear)
		}
		join := method("join()void")
		optIn := func(a tx.Transaction) tx.Transaction { a.OnCompletion = tx.OptInOC; return a }
		// A plain creation leaves the creator without local state to write.
		w.ends(c, "trap", "LPut(txn.Sender, \"x\", 1)", w.create(0, 0, 1, 0, join))
		w.ends(c, "approve", "", optIn(w.create(0, 0, 1, 0, join)))
		w.ends(c, "approve", "", optIn(w.app(2, join)))
		a := w.app(2, "")
		a.OnCompletion = tx.ClearStateOC
		w.ends(c, discarded, "", a)
		if got := w.records[len(w.records)-1].Result.Clear; len(got) != 1 || got[0] != "0:trap" {
			t.Fatal("empty program must fail evaluation", got)
		}
		if _, ok := w.account(w.addrs[2]).AppLocalStates[w.id]; ok {
			t.Fatal("still opted in")
		}
	})
}

func TestM1Words(t *testing.T) {
	fixture(t, "values", func(w *world, c *compiled) {
		sel := method("word(uint64,uint64,uint64)uint64")
		w.ends(c, "approve", "", w.create(8, 8, 0, 0, method("create()void")))
		// Independent model with explicit overflow rules.
		model := func(op, a, b uint64) (uint64, bool) {
			flag := func(on bool, at uint) uint64 {
				if on {
					return 1 << at
				}
				return 0
			}
			switch op {
			case 0:
				v, carry := bits.Add64(a, b, 0)
				return v, carry == 0
			case 1:
				v, borrow := bits.Sub64(a, b, 0)
				return v, borrow == 0
			case 2:
				hi, lo := bits.Mul64(a, b)
				return lo, hi == 0
			case 3, 4, 12:
				if b == 0 {
					return 0, false
				}
				return map[uint64]uint64{3: a / b, 4: a % b, 12: 12}[op], true
			case 5:
				return a & b, true
			case 6:
				return a | b, true
			case 7:
				return a ^ b, true
			case 8:
				return a << (b & 63), b < 64
			case 9:
				return a >> (b & 63), b < 64
			case 10:
				return ^a, true
			}
			return flag(a < b, 0) | flag(a <= b, 1) | flag(a > b, 2) | flag(a >= b, 3) | flag(a == b, 4) | flag(a != b, 5), true
		}
		top := ^uint64(0)
		pairs := [][2]uint64{{0, 0}, {1, 0}, {0, 1}, {7, 3}, {3, 7}, {top, top}, {top, 1}, {1, top}, {1 << 63, 2}, {1 << 32, 1 << 32}, {5, 63}, {5, 64}}
		rng := rand.New(rand.NewSource(14))
		for range 4 {
			pairs = append(pairs, [2]uint64{rng.Uint64(), rng.Uint64() >> rng.Intn(64)})
		}
		for op := range uint64(13) {
			for _, p := range pairs {
				call := w.app(1, sel, word(op), word(p[0]), word(p[1]))
				if v, ok := model(op, p[0], p[1]); ok {
					sameLogs(t, w.ends(c, "approve", "", call), ret(t, "uint64", v))
				} else {
					w.ends(c, "trap", "", call)
				}
			}
		}
		w.ends(c, "false", "", w.app(1, sel, word(13), word(1), word(1)))
	})
}

func TestM1Order(t *testing.T) {
	fixture(t, "values", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(8, 8, 0, 0, method("create()void")))
		sel := method("order(bool,bool,bool)(bool,bool,uint64,bool)")
		for i := range 8 {
			in := [3]bool{i&4 != 0, i&2 != 0, i&1 != 0}
			var trace []string
			mark := func(n uint64, on bool) bool { trace = append(trace, string(word(n))); return on }
			x := mark(1, in[0]) && (mark(2, in[1]) || mark(3, in[2]))
			y, trap := true, false
			if !(mark(4, in[0]) || !mark(5, in[1])) && mark(6, in[2]) {
				y = false
			} else if mark(7, y) && !mark(8, x) {
				trap = !(mark(9, in[0]) && mark(10, true))
			}
			var args [][]byte
			for _, on := range in {
				args = append(args, encode(t, "bool", on))
			}
			if trap {
				w.ends(c, "trap", "both", w.app(1, sel, args...))
				continue
			}
			trace = append(trace, ret(t, "(bool,bool,uint64,bool)", []any{x, y, uint64(5), !x}))
			sameLogs(t, w.ends(c, "approve", "", w.app(1, sel, args...)), trace...)
		}
		sum := func(a, b, c uint64) uint64 { return a*100 + b*10 + c }
		for _, v := range [][3]uint64{{1, 2, 3}, {9, 40, 5}, {0, 0, 0}, {100, 7, 1}} {
			a, b, cc := v[0], v[1], v[2]
			d, e := cc, cc+cc
			f, a2 := b, a
			want := []any{sum(sum(a2, b, cc), a2-sum(0, 0, d-cc), sum(cc, b, a2)+e), sum(f, sum(f, e, d), f)}
			r := w.ends(c, "approve", "", w.app(1, method("nested(uint64,uint64,uint64)(uint64,uint64)"), word(a), word(b), word(cc)))
			sameLogs(t, r, ret(t, "(uint64,uint64)", want))
		}
	})
}

func TestM1Bytes(t *testing.T) {
	fixture(t, "values", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(8, 8, 0, 0, method("create()void")))
		sel := method("text(byte[],uint64,uint64)byte[]")
		data := "0123456789abcdef"
		abi := func(b string) []byte { return encode(t, "string", b) }
		for _, tc := range []struct {
			data  string
			at, n uint64
			site  string
		}{
			{data, 0, 16, ""}, {data, 3, 0, ""}, {data, 15, 1, ""}, {data, 16, 0, "ByteAt(data, at)"}, {data, 9, 8, "Extract(data, at, n)"},
			{data, 1, ^uint64(0), "Extract(data, at, n)"}, {data, ^uint64(0), 1, "Extract(data, at, n)"}, {data[:7], 0, 1, "Extract(data, 0, 8)"},
		} {
			call := w.app(1, sel, abi(tc.data), word(tc.at), word(tc.n))
			if tc.site != "" {
				w.ends(c, "trap", tc.site, call)
				continue
			}
			want := tc.data[tc.at:tc.at+tc.n] + string(word(uint64(len(tc.data)))) + string(word(uint64(tc.data[tc.at]))) + tc.data[:8]
			sameLogs(t, w.ends(c, "approve", "", call), ret(t, "string", want))
		}
		context := w.app(3, method("context()(address,address,address,uint64,uint64,uint64,uint64)"))
		before := w.app(1, sel, abi(data), word(0), word(1))
		self := w.id.Address()
		round := uint64(w.l.Latest()) + 1
		r := w.ends(c, "approve", "", before, context)
		want := ret(t, "(address,address,address,uint64,uint64,uint64,uint64)", []any{w.addrs[3][:], w.addrs[0][:], self[:], round, uint64(2), uint64(1), uint64(1)})
		if got := r.Txns[1].Txn.EvalDelta.Logs; len(got) != 1 || got[0] != want {
			t.Fatalf("context %x, want %x", got, want)
		}
	})
}

// Every typed read against an absent key, both kinds and a wrong width.
func TestM1StoredTypes(t *testing.T) {
	fixture(t, "values", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(8, 8, 0, 0, method("create()void")))
		put, get := method("store(uint64,byte[])void"), method("load(uint64)byte[]")
		self := w.id.Address()
		zero, one := string(word(0)), string(word(1))
		wide, short := string(w.addrs[2][:]), "31 bytes of data, not an address"[:31]
		const trap = "\x00trap"
		n := string(word(77))
		type row struct {
			kind uint64
			data string
			want [12]string
		}
		for _, r := range []row{
			{2, "", [12]string{trap, trap, trap, zero + zero, zero, string(make([]byte, 32)) + zero, string(word(9)), "none", string(self[:]), trap, zero, zero}},
			{0, "", [12]string{n, trap, trap, n + one, trap, trap, n, trap, trap, trap, n, one}},
			{1, wide, [12]string{trap, wide, wide, trap, wide + one, wide + one, trap, wide, wide, one + wide, trap, one}},
			{1, short, [12]string{trap, short, trap, trap, short + one, trap, trap, short, trap, one + short, trap, one}},
			{1, "", [12]string{trap, "", trap, trap, one, trap, trap, "", trap, one, trap, one}},
		} {
			w.ends(c, "approve", "", w.app(1, put, word(r.kind), encode(t, "string", r.data)))
			for form, want := range r.want {
				call := w.app(1, get, word(uint64(form)))
				if want == trap {
					w.ends(c, "trap", "", call)
					continue
				}
				expect := []string{ret(t, "string", want)}
				if form == 6 {
					expect = append([]string{"f"}, expect...) // eager fallback
				}
				sameLogs(t, w.ends(c, "approve", "", call), expect...)
			}
		}
	})
}

// tealBytes is a TEAL instruction that pushes b.
func tealBytes(b []byte) string { return fmt.Sprintf("byte 0x%x", b) }
