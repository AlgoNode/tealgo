//go:build goavm_m0

package logic

import (
	"encoding/binary"
	"fmt"
	"strings"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
	"golang.org/x/crypto/sha3"
)

// budgets runs a method of the budget contract that reports what was left
// before and after, and checks the inner calls that it made.
func (w *world) budgets(c *compiled, sig string, n, fee, each uint64) (before, after uint64, calls int) {
	w.t.Helper()
	a := w.app(1, method(sig), word(n))
	a.Fee.Raw = fee
	r := w.ends(c, "approve", "", a)
	out := []byte(logs(r)[0])
	before, after = binary.BigEndian.Uint64(out[4:]), binary.BigEndian.Uint64(out[12:])
	want := []string{}
	for _, in := range r.Txns[0].Txn.EvalDelta.InnerTxns {
		want = append(want, fmt.Sprintf("appl 0 fee %d", each))
		x := in.Txn
		if x.OnCompletion != tx.DeleteApplicationOC || string(x.ApprovalProgram) != "\x06\x81\x01" || string(x.ClearStateProgram) != "\x06\x81\x01" || x.Sender != w.id.Address() {
			w.t.Fatal("wrong call", x)
		}
		if _, there := w.account(w.id.Address()).AppParams[in.ApplicationID]; there {
			w.t.Fatal("application left behind")
		}
	}
	inners(w.t, r, 0, want...)
	return before, after, len(want)
}

const budgetCredit, budgetOwn = "credit(uint64)(uint64,uint64)", "own(uint64)(uint64,uint64)"

func budgetWorld(t *testing.T, use func(w *world, c *compiled)) {
	fixture(t, "budget", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(0, 0, 0, 0, ""))
		use(w, c)
	})
}

// The amount is promised right after the statement. One call is added at a
// time and none too many.
func TestM1Budget(t *testing.T) {
	budgetWorld(t, func(w *world, c *compiled) {
		w.must("fund", w.pay(0, 1_000_000))
		for _, m := range []struct {
			sig  string
			each uint64
		}{{budgetCredit, 0}, {budgetOwn, 1000}} {
			credit := uint64(1000)
			if m.each == 0 {
				credit = 20_000
			}
			ask := func(n uint64) (before, after uint64, calls int) {
				before, after, calls = w.budgets(c, m.sig, n, credit, m.each)
				if after < n || calls > 0 && after >= n+700 {
					t.Fatalf("%s: asked %d, before %d, after %d, %d calls", m.sig, n, before, after, calls)
				}
				return
			}
			left, _, calls := ask(0)
			if calls != 0 {
				t.Fatal("calls for nothing")
			}
			// The single amount where each further call begins.
			var edges [4]uint64
			for k := range edges {
				low, high := uint64(700*k), uint64(700*(k+1)+100)
				for low+1 < high {
					if mid := (low + high) / 2; func() bool { _, _, calls := ask(mid); return calls > k }() {
						high = mid
					} else {
						low = mid
					}
				}
				edges[k] = high
			}
			spent := left - edges[0] // by the statement when it does nothing
			net := edges[1] - edges[0]
			if spent > 40 || net < 650 || net >= 700 || edges[2]-edges[1] != net || edges[3]-edges[2] != net {
				t.Fatal("edges", left, edges)
			}
			_, exact, none := ask(edges[0] - 1)
			_, _, one := ask(edges[0])
			if none != 0 || one != 1 || exact < edges[0]-1 {
				t.Fatal("wrong at the edge", none, one)
			}
			t.Logf("budget %s: %d left, first call for %d, each adds %d", m.sig, left, edges[0], net)
		}
		w.ends(c, "trap", "EnsureBudget(n, GroupCredit)", w.app(1, method(budgetCredit), word(top))) // the reserve overflows
	})
}

// The group or the contract pays, never the other one.
func TestM1BudgetFees(t *testing.T) {
	budgetWorld(t, func(w *world, c *compiled) {
		const n, calls = 2100, 3
		pays := func(fee, own uint64) tx.Transaction {
			sig := budgetCredit
			if own != 0 {
				sig = budgetOwn
			}
			a := w.app(1, method(sig), word(n))
			a.Fee.Raw = fee
			return a
		}
		// The credit needs nothing from the contract, which has no Algo here.
		w.budgets(c, budgetCredit, n, 1000*(calls+1), 0)
		w.ends(c, "trap", "EnsureBudget(n, GroupCredit)", pays(1000*(calls+1)-1, 0))
		w.ends(c, "trap", "EnsureBudget(n, GroupCredit)", pays(1000, 0))
		// Another member of the group can pay.
		other := w.app(2, "")
		other.Fee.Raw = 1000 * (calls + 1)
		w.ends(c, "approve", "", pays(1000, 0), other)

		// The contract pays although the group left enough.
		w.ends(c, "trap", "", pays(9000, 1))
		w.must("fund", w.pay(0, 100_000+1000*calls-1))
		address := w.id.Address()
		w.ends(c, "post-validation", "", pays(1000, 1)) // one microAlgo under its minimum balance
		w.must("one more", w.pay(0, 1))
		if _, _, k := w.budgets(c, budgetOwn, n, 9000, 1000); k != calls || w.micros(address) != 100_000 {
			t.Fatal("wrong payer", k, w.micros(address))
		}
		w.budgets(c, budgetOwn, 0, 1000, 1000)
	})
}

func TestM1BudgetLimits(t *testing.T) {
	budgetWorld(t, func(w *world, c *compiled) {
		const most = 256 // inner transactions of a group with one outer call
		_, two, _ := w.budgets(c, budgetCredit, 1400, 300_000, 0)
		_, one, _ := w.budgets(c, budgetCredit, 700, 300_000, 0)
		// after is what the last call leaves, so this asks for the last one.
		full := one + (most-1)*(two-one)
		_, after, calls := w.budgets(c, budgetCredit, full-300, 300_000, 0)
		if calls != most || after != full {
			t.Fatal("limit", calls, after, full)
		}
		r := w.ends(c, "trap", "EnsureBudget(n, GroupCredit)", func() tx.Transaction {
			a := w.app(1, method(budgetCredit), word(full+100))
			a.Fee.Raw = 300_000
			return a
		}())
		if !strings.Contains(r.FailureMessage, "too many inner transactions") {
			t.Fatal(r.FailureMessage)
		}
		t.Logf("budget: %d calls raise it to %d", most, after)

		// Useful work: it fails without the statement and passes with it.
		const rounds = 60
		x := make([]byte, 32)
		for range rounds {
			sum := sha3.NewLegacyKeccak256()
			sum.Write(x)
			x = sum.Sum(nil)
		}
		job := func(ensure bool) tx.Transaction {
			a := w.app(1, method("work(bool,uint64)byte[]"), encode(t, "bool", ensure), word(rounds))
			a.Fee.Raw = 30_000
			return a
		}
		if r := w.run("no budget", job(false)); !strings.Contains(r.FailureMessage, "cost budget exceeded") {
			t.Fatal(r.FailureMessage)
		}
		sameLogs(t, w.ends(c, "approve", "", job(true)), ret(t, "byte[]", x))

		// Between other inner transactions, with both payers in one method.
		w.must("fund", w.pay(0, 200_000))
		a := w.app(1, method("twice(uint64,uint64)uint64"), word(700), word(1400))
		a.Fee.Raw = 4000
		r = w.ends(c, "approve", "", a)
		inners(t, r, 0, "appl 0 fee 0", "pay 1 fee 0", "appl 0 fee 1000")
		sameLogs(t, r, ret(t, "uint64", uint64(1)))
	})
}
