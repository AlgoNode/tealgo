//go:build goavm_m0

package logic

import (
	"bytes"
	"fmt"
	"maps"
	"math/bits"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
)

// vault.go and board.go import the same three packages. The PuyaPy forms share
// a module and base classes. One model serves all four programs.

// feeOf is the rule of package fees without its code.
func feeOf(amount, rate uint64) (net, fee uint64) {
	high, low := bits.Mul64(amount, rate)
	fee, rest := bits.Div64(high, low, 10_000)
	if rest > 0 {
		fee++
	}
	return amount - fee, fee
}

// move is one call with what it must do. site is empty for a success.
type move struct {
	sig  string
	who  int
	args [][]byte
	paid *tx.Transaction // stands before the call
	odd  bool            // the call before it is no payment, or is missing
	run  func(m *stored) (logs []string, site string)
}

func event(t *testing.T, name, kind string, v ...any) string {
	return string(unhex(method(name+kind))) + string(encode(t, kind, v))
}

// sharedLife runs random calls of a contract. c is nil for PuyaPy.
func sharedLife(t *testing.T, w *world, c *compiled, board bool, steps int) (traps int) {
	rng := rand.New(rand.NewSource(75))
	m := &stored{t: t, global: entries{}, local: map[basics.Address]entries{}, boxes: map[string]string{}}
	who := func(i int) string { return string(w.addrs[i][:]) }
	for i := range 3 {
		w.boxes = append(w.boxes, "c"+who(i))
	}
	owns := func(m *stored, i int) bool { return m.global["owner"].Bytes == who(i) }
	stopped := func(m *stored) bool { return m.global["stopped"].Uint == 1 }
	mark := func(site string) {
		last := &w.records[len(w.records)-1]
		if last.Result.Outcome == "approve" {
			t.Fatalf("%s: %q must fail", w.arm, last.Name)
		}
		if c != nil && last.Failure != "" {
			last.Result.Site = c.site(t, failurePC(*last))
			if site != "?" && last.Result.Site != site {
				t.Fatalf("%s failed at %q, want %q", last.Name, last.Result.Site, site)
			}
		}
		traps++
	}

	start := w.create(2, 1, 0, 0, "")
	if board {
		w.must("create", start)
		m.global["posts"] = u(0)
	} else {
		start = w.create(2, 1, 0, 0, method("create(uint64)void"), word(10_001))
		w.run("create", start)
		mark("rate")
		start.ApplicationArgs[1] = word(333)
		w.must("create", start)
		m.global["rate"] = u(333)
	}
	m.global["owner"] = s(who(0))
	m.same(w)
	w.must("fund", w.pay(0, 5_000_000))

	pick := func() move {
		i, to := rng.Intn(3), rng.Intn(4)
		amount := []uint64{0, 1, 29, 30, 31, 10_000, uint64(rng.Intn(1_000_000))}[rng.Intn(7)]
		switch n := rng.Intn(20); {
		case n < 3:
			next := make([]byte, 32)
			if to < 3 {
				copy(next, who(to))
			}
			return move{sig: "transfer_ownership(address)void", who: i, args: [][]byte{next}, run: func(m *stored) ([]string, string) {
				if !owns(m, i) {
					return nil, "only the owner"
				} else if to == 3 {
					return nil, "no new owner"
				}
				old := m.global["owner"].Bytes
				m.global["owner"] = s(string(next))
				return []string{event(t, "OwnerMoved", "(address,address)", []byte(old), next)}, ""
			}}
		case n < 7:
			on := n > 4
			return move{sig: "stop(bool)void", who: i, args: [][]byte{encode(t, "bool", on)}, run: func(m *stored) ([]string, string) {
				if !owns(m, i) {
					return nil, "only the owner"
				} else if stopped(m) == on {
					return nil, "nothing to change"
				}
				m.global["stopped"] = u(map[bool]uint64{true: 1}[on])
				return nil, ""
			}}
		case board && n < 9:
			return move{sig: "owner()address", who: i, run: func(m *stored) ([]string, string) {
				return []string{ret(t, "address", []byte(m.global["owner"].Bytes))}, ""
			}}
		case board && n < 11:
			return move{sig: "reset()void", who: i, run: func(m *stored) ([]string, string) {
				if !owns(m, i) {
					return nil, "only the owner"
				}
				m.global["posts"] = u(0)
				return nil, ""
			}}
		case board:
			text := strings.Repeat("ż", []int{0, 1, 5, 32, 33}[rng.Intn(5)])
			pay := w.pay(i, uint64(len(text)*100+rng.Intn(2)*rng.Intn(2)))
			if at := rng.Intn(5); at > 0 {
				copy(pay.Receiver[:], m.global["owner"].Bytes)
			}
			return move{sig: "post(pay,string)uint64", who: i, args: [][]byte{encode(t, "string", text)}, paid: &pay, odd: rng.Intn(8) == 0, run: func(m *stored) ([]string, string) {
				switch size := uint64(len(text)); {
				case stopped(m):
					return nil, "stopped"
				case string(pay.Receiver[:]) != m.global["owner"].Bytes:
					return nil, "receiver"
				case size == 0 || size > 64:
					return nil, "size"
				case pay.Amount.Raw != size*100:
					return nil, "price"
				}
				n := m.global["posts"].Uint + 1
				m.global["posts"] = u(n)
				net, _ := feeOf(pay.Amount.Raw, 250)
				return []string{event(t, "Posted", "(uint64,uint64,string)", n, net, text), ret(t, "uint64", n)}, ""
			}}
		case n < 10:
			return move{sig: "quote(uint64)(uint64,uint64)", who: i, args: [][]byte{word(amount << (rng.Intn(2) * 40))}, run: nil}
		case n < 15:
			box := "c" + who(i)
			return move{sig: "withdraw(uint64)uint64", who: i, args: [][]byte{word(amount)}, run: func(m *stored) ([]string, string) {
				old, found := m.boxes[box]
				switch {
				case stopped(m):
					return nil, "stopped"
				case !found:
					return nil, "credits[who]"
				case unword(old) < amount:
					return nil, "credits[who] - amount"
				}
				m.boxes[box] = string(word(unword(old) - amount))
				return []string{ret(t, "uint64", unword(old)-amount)}, ""
			}}
		default:
			from := rng.Intn(3) // the credit is for the one who pays
			pay, box := w.pay(from, amount), "c"+who(from)
			if rng.Intn(6) == 0 {
				pay.Receiver = w.addrs[2]
			}
			return move{sig: "deposit(pay)(uint64,uint64)", who: i, paid: &pay, odd: rng.Intn(8) == 0, run: func(m *stored) ([]string, string) {
				switch {
				case stopped(m):
					return nil, "stopped"
				case pay.Receiver != w.id.Address():
					return nil, "receiver"
				}
				net, fee := feeOf(amount, 333)
				m.boxes[box] = string(word(unword(m.boxes[box]) + net))
				return []string{ret(t, "(uint64,uint64)", []any{net, fee})}, ""
			}}
		}
	}
	play := func(step int, x move) {
		if x.run == nil { // quote
			amount := unword(string(x.args[0]))
			x.run = func(*stored) ([]string, string) {
				net, fee := feeOf(amount, 333)
				return []string{ret(t, "(uint64,uint64)", []any{net, fee})}, ""
			}
		}
		call := w.app(x.who, method(x.sig), x.args...)
		for i := range 3 {
			call.Boxes = append(call.Boxes, tx.BoxRef{Name: []byte("c" + who(i))})
		}
		call.Fee.Raw = 2000
		group := []tx.Transaction{call}
		if x.paid != nil && !x.odd {
			group = []tx.Transaction{*x.paid, call}
		} else if x.odd && step%2 == 0 { // another type in its place
			group = []tx.Transaction{w.app(x.who, method("stop(bool)void"), encode(t, "bool", false)), call}
			group[0].Type, group[0].ApplicationID, group[0].ApplicationArgs = "acfg", 0, nil
		}
		next := m.clone()
		want, site := x.run(next)
		if x.odd {
			site = "?"
		}
		r := w.run(fmt.Sprintf("%d.%s", step, x.sig), group...)
		if site != "" {
			mark(site)
			return
		}
		if r.FailureMessage != "" {
			t.Fatalf("%s step %d %s: %s", w.arm, step, x.sig, r.FailureMessage)
		}
		m = next
		done := r.Txns[len(r.Txns)-1].Txn.EvalDelta
		if !slices.Equal(done.Logs, want) {
			t.Fatalf("%s step %d %s: logs %q, want %q", w.arm, step, x.sig, done.Logs, want)
		}
		if strings.HasPrefix(x.sig, "withdraw") {
			if len(done.InnerTxns) != 1 || done.InnerTxns[0].Txn.Receiver != w.addrs[x.who] || !bytes.Equal(word(done.InnerTxns[0].Txn.Amount.Raw), x.args[0]) || done.InnerTxns[0].Txn.Fee.Raw != 0 {
				t.Fatal(done.InnerTxns)
			}
		} else if len(done.InnerTxns) != 0 {
			t.Fatal(done.InnerTxns)
		}
		m.same(w)
	}
	for step := range steps {
		play(step, pick())
	}
	if board { // the end needs the owner and a stopped contract
		owner := slices.IndexFunc(w.addrs, func(a basics.Address) bool { return string(a[:]) == m.global["owner"].Bytes })
		remove := w.app(owner, "")
		remove.OnCompletion = tx.DeleteApplicationOC
		remove.ApplicationArgs = [][]byte{unhex(method("remove()void"))}
		if stopped(m) {
			w.must("run", w.app(owner, method("stop(bool)void"), encode(t, "bool", false)))
		}
		w.run("remove", remove)
		mark("still running")
		w.must("stop", w.app(owner, method("stop(bool)void"), encode(t, "bool", true)))
		remove.Sender = w.addrs[(owner+1)%3]
		w.run("remove", remove)
		mark("only the owner")
		remove.Sender = w.addrs[owner]
		w.must("remove", remove)
		if _, ok := w.account(w.addrs[0]).AppParams[w.id]; ok {
			t.Fatal("not deleted")
		}
	}
	return traps
}

func unword(word string) (n uint64) {
	for _, b := range []byte(word) {
		n = n<<8 | uint64(b)
	}
	return n
}

func sharedTest(t *testing.T, name string) {
	fixture(t, name, func(w *world, c *compiled) {
		if traps := sharedLife(t, w, c, name == "board", 600); traps < 100 {
			t.Fatal("only", traps, "failures")
		} else {
			t.Logf("%d of %d groups fail", traps, len(w.records))
		}
	})
}

func TestM1Vault(t *testing.T) { sharedTest(t, "vault") }
func TestM1Board(t *testing.T) { sharedTest(t, "board") }

// The same calls on PuyaPy's programs, with the cost of each method.
func TestM1PuyaShared(t *testing.T) {
	dir := os.Getenv("M1_PUYA")
	if dir == "" {
		t.Skip("m1/run.sh found no PuyaPy")
	}
	load := func(name string) []byte { b, e := os.ReadFile(filepath.Join(dir, name)); check(t, e); return b }
	for _, name := range []string{"Vault", "Board"} {
		c := built(t, strings.ToLower(name))
		code := []pair{c.pair, {load(name + ".approval.bin"), load(name + ".clear.bin")}}
		var arms [2]*world
		for i, arm := range []string{"TealGo", "PuyaPy"} {
			arms[i] = open(t, arm, code[i])
			defer arms[i].l.Close()
			sharedLife(t, arms[i], map[int]*compiled{0: c}[i], name == "Board", 300)
		}
		sums := map[string][3]int{}
		for i, ours := range arms[0].records {
			theirs := arms[1].records[i]
			if ours.Name != theirs.Name || ours.Result.Outcome != theirs.Result.Outcome {
				t.Fatalf("%s: %s, but %s: %s", ours.Name, ours.Result.Outcome, theirs.Name, theirs.Result.Outcome)
			}
			if _, sig, ok := strings.Cut(ours.Name, "."); ok && ours.Failure == "" {
				n := sums[sig]
				sums[sig] = [3]int{n[0] + 1, n[1] + ours.Cost, n[2] + theirs.Cost}
			}
		}
		for _, sig := range slices.Sorted(maps.Keys(sums)) {
			n := sums[sig]
			t.Logf("%-40s %3d calls, cost %3d here, %3d in PuyaPy", sig, n[0], n[1]/n[0], n[2]/n[0])
		}
		t.Logf("PuyaPy %s: %d groups, %d + %d bytes here and %d + %d there", strings.ToLower(name), len(arms[0].records), len(code[0].approval), len(code[0].clear), len(code[1].approval), len(code[1].clear))
	}
}
