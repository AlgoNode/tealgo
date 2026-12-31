//go:build goavm_m0

package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/algorand/go-algorand/data/basics"
	"github.com/algorand/go-algorand/data/bookkeeping"
	tx "github.com/algorand/go-algorand/data/transactions"
)

// refusal is what the evaluator of a block says about a call that it refuses.
// A node gives these attributes to a client: the counter in the program, the
// logs until then and the same for an inner call.
type refusal struct {
	PC     int `json:"pc"`
	States []struct {
		Logs [][]byte `json:"logs"`
	} `json:"eval-states"`
	Inner *refusal `json:"inner-attrs"`
}

func (r *refusal) logs() [][]byte { return r.States[len(r.States)-1].Logs }

func refused(w *world, group ...tx.Transaction) *refusal {
	w.t.Helper()
	h, e := w.l.BlockHdr(w.l.Latest())
	check(w.t, e)
	b := bookkeeping.MakeBlock(h)
	ev, e := w.l.StartEvaluator(b.BlockHeader, 0, 0, nil)
	check(w.t, e)
	if e = ev.TransactionGroup(tx.WrapSignedTxnsWithAD(w.sign(group))...); e == nil {
		w.t.Fatal("the group is approved")
	}
	text, e := json.Marshal(basics.Attributes(e))
	check(w.t, e)
	r := &refusal{}
	check(w.t, json.Unmarshal(text, r))
	if len(r.States) != 1 {
		w.t.Fatalf("attributes %s", text)
	}
	return r
}

func TestM1Logged(t *testing.T) {
	name := "logged"
	if m := os.Getenv("M1_MUTANT"); m != "" {
		name = m
	}
	fixture(t, name, func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(1, 0, 0, 0, ""))
		w.must("fund", w.pay(0, 10_000_000))
		peer := w.id
		w.id = 0
		w.ends(c, "approve", "", w.create(1, 0, 0, 0, ""))
		w.must("fund", w.pay(0, 10_000_000))
		yes := map[bool][]byte{true: {0x80}, false: {0}}
		ask := func(sig string, args ...[]byte) tx.Transaction { return w.app(1, method(sig), args...) }
		total := uint64(0)
		// fails expects the text at the program counter and the logs, both from the
		// simulator's trace and from the error of the evaluator. The state stays.
		fails := func(site string, call tx.Transaction, logs ...string) {
			t.Helper()
			w.ends(c, "trap", site, call)
			w.holds(map[string]basics.TealValue{"t": u(total)})
			got := refused(w, call)
			if fmt.Sprintf("%q", got.logs()) != fmt.Sprintf("%q", logs) {
				t.Errorf("%s: logs %q, want %q", site, got.logs(), logs)
			}
			if at := c.site(t, fmt.Sprint(got.PC)); at != site {
				t.Errorf("the error of the block names %q, want %q", at, site)
			}
		}
		const taken = "taken"
		take := func(n uint64, open bool) tx.Transaction { return ask("take(uint64,bool)uint64", word(n), yes[open]) }
		fails("the amount is zero", take(0, true), "ERR:Zero")
		fails("the gate is shut", take(0, false), "ERR:Shut")
		fails("the gate is shut", take(5, false), "ERR:Shut")
		fails("more than a call can take", take(101, true), taken, "ERR:Limit:at most 100")
		fails("without a log", take(77, true), taken)
		fails("an odd amount", take(5, true), taken, "ERR:Odd_1")
		for _, n := range []uint64{4, 100, 2} {
			total += n
			sameLogs(t, w.ends(c, "approve", "", take(n, true)), taken, ret(t, "uint64", 1000+n+n/2))
			w.holds(map[string]basics.TealValue{"t": u(total)})
		}

		list := func(n ...uint64) tx.Transaction { return ask("sum(uint64[])uint64", encode(t, "uint64[]", n)) }
		sameLogs(t, w.ends(c, "approve", "", list()), ret(t, "uint64", uint64(0)))
		sameLogs(t, w.ends(c, "approve", "", list(1, 999, 7)), ret(t, "uint64", uint64(1007)))
		fails("the amount is zero", list(0), "ERR:Zero")
		fails("the amount is zero", list(9, 9, 0, 1001), "ERR:Zero")
		fails("the total is too large", list(9, 1000, 1, 0), "ERR:Full")

		kind := func(n uint64) tx.Transaction { return ask("kind(uint64)uint64", word(n)) }
		fails("too late", kind(1), "ERR:Late")
		fails("too late", kind(2), "ERR:Late")
		fails("without a log", kind(3))
		fails("the gate is shut", kind(4), "ERR:Shut")
		fails("more than a call can take", kind(11), "ERR:Limit:at most 100")
		for _, n := range []uint64{0, 5, 10} {
			sameLogs(t, w.ends(c, "approve", "", kind(n)), ret(t, "uint64", n))
		}
		fails("the amount is zero", ask("look(uint64)uint64", word(total+1)), "ERR:Zero")
		sameLogs(t, w.ends(c, "approve", "", ask("look(uint64)uint64", word(total))), ret(t, "uint64", total))

		// An error behind 32 logs, or with fewer bytes left than it needs, fails at
		// its log. The text at the program counter is the same.
		noisy := func(times, size uint64, ok bool) tx.Transaction {
			return ask("noisy(uint64,uint64,bool)void", word(times), word(size), yes[ok])
		}
		some := func(times, size int) (s []string) {
			for range times {
				s = append(s, strings.Repeat("\x00", size))
			}
			return s
		}
		w.ends(c, "approve", "", noisy(32, 32, true))
		fails("too late", noisy(31, 1, false), append(some(31, 1), "ERR:Late")...)
		fails("too late", noisy(32, 1, false), some(32, 1)...)
		fails("too late", noisy(1, 1016, false), append(some(1, 1016), "ERR:Late")...)
		fails("too late", noisy(1, 1017, false), some(1, 1017)...)

		// The log of an inner call is one level deeper. The counter of the outer
		// program is that of the call, and only the trace has the inner one.
		relay := func(n uint64, open bool) tx.Transaction {
			a := ask("relay(uint64,uint64,bool)uint64", word(uint64(peer)), word(n), yes[open])
			a.Fee.Raw, a.ForeignApps = 2000, []basics.AppIndex{peer}
			return a
		}
		const call = "Peer{ApplicationID: to, Fee: 0}.Take(amount, open)"
		for _, tc := range []struct {
			n     uint64
			open  bool
			text  string
			inner []string
		}{{0, true, "the amount is zero", []string{"ERR:Zero"}}, {0, false, "the gate is shut", []string{"ERR:Shut"}}, {5, true, "an odd amount", []string{taken, "ERR:Odd_1"}}} {
			w.ends(c, "trap", call, relay(tc.n, tc.open))
			if at := w.records[len(w.records)-1].InnerPCs; len(at) != 1 || c.site(t, fmt.Sprint(at[0])) != tc.text {
				t.Errorf("inner failure at %v, want %s", at, tc.text)
			}
			got := refused(w, relay(tc.n, tc.open))
			if got.Inner == nil || len(got.logs()) != 0 || fmt.Sprintf("%q", got.Inner.logs()) != fmt.Sprintf("%q", tc.inner) || c.site(t, fmt.Sprint(got.Inner.PC)) != tc.text || c.site(t, fmt.Sprint(got.PC)) != call {
				t.Errorf("%s: %+v, inner %+v", tc.text, got, got.Inner)
			}
		}
		sameLogs(t, w.ends(c, "approve", "", relay(2, true)), ret(t, "uint64", uint64(1003)))
		w.holds(map[string]basics.TealValue{"t": u(total)})
		fails("too late", relay(4, true), "ERR:Late")

		// An earlier member of the group is undone too.
		w.ends(c, "trap", "the amount is zero", take(2, true), take(0, true))
		w.holds(map[string]basics.TealValue{"t": u(total)})
	})
}
