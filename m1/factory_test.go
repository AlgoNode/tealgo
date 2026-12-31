//go:build goavm_m0

package logic

import (
	"bytes"
	"fmt"
	"maps"
	"math/big"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/algorand/go-algorand/config"
	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
)

// spawned is what the model knows of one application of the factory.
type spawned struct {
	kind         string // the program that runs now
	state        entries
	uints, texts uint64
	local, pages uint64
}

// piDigits computes the first n decimals of pi by Machin's formula.
func piDigits(n int) string {
	one := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n+10)), nil)
	arctan := func(x int64) *big.Int {
		term := new(big.Int).Quo(one, big.NewInt(x))
		sum := new(big.Int).Set(term)
		for k := int64(3); term.Sign() != 0; k += 2 {
			term.Quo(term, big.NewInt(-x*x))
			sum.Add(sum, new(big.Int).Quo(term, big.NewInt(k)))
		}
		return sum
	}
	pi := new(big.Int).Mul(big.NewInt(16), arctan(5))
	pi.Sub(pi, new(big.Int).Mul(big.NewInt(4), arctan(239)))
	return pi.String()[1 : n+1]
}

// factoryLife runs random calls of factory.go or of its PuyaPy form, for which
// c is nil. programs holds the build of each program by itself.
func factoryLife(t *testing.T, w *world, c *compiled, programs map[string]pair, steps int) (counts map[string]int) {
	rng := rand.New(rand.NewSource(76))
	const short = "balance" // after all programs, so no place in one of them
	digits, counts := piDigits(4000), map[string]int{}
	create := w.create(1, 0, 0, 0, "")
	create.ExtraProgramPages = 5
	// Without the optimizer the program has more than 8,192 bytes. These need a
	// higher fee, and budget from box references to write and to read them.
	room := make([]tx.BoxRef, 3)
	create.Boxes, create.Fee.Raw = room, 10_000
	w.must("create", create)
	self := w.id.Address()
	apps := map[basics.AppIndex]*spawned{}
	last := w.id
	rules := config.Consensus[w.proto].BalanceRequirements()

	// step runs one call. site is the place of the failure in factory.go, or
	// empty for a success, whose inner transactions and result must be these.
	step := func(site, sig string, fee uint64, ids []basics.AppIndex, inner []string, want string, args ...[]byte) *tx.EvalDelta {
		t.Helper()
		call := w.app(1, method(sig), args...)
		call.Fee.Raw, call.ForeignApps, call.Accounts, call.Boxes = fee, ids, []basics.Address{w.addrs[7]}, room
		r := w.run(fmt.Sprintf("%d.%s", len(w.records), sig), call)
		record := &w.records[len(w.records)-1]
		if (r.FailureMessage == "") != (site == "") {
			t.Fatalf("%s %s: want %q: %s", w.arm, record.Name, site, r.FailureMessage)
		}
		name, _, _ := strings.Cut(sig, "(")
		if site != "" {
			counts[name+" fails"]++
			if site == short {
				contains(t, r.FailureMessage, "balance ")
			} else if c != nil {
				at := failurePC(*record)
				// The ledger refuses new sizes after the old program has approved.
				// Then only the message names the place.
				if pc := regexp.MustCompile(`app=\d+, pc=(\d+)`).FindStringSubmatch(r.FailureMessage); record.Result.Outcome == "post-validation" && pc != nil {
					at = pc[1]
				}
				if record.Result.Site = c.site(t, at); record.Result.Site != site {
					t.Fatalf("%s failed at %q, want %q", record.Name, record.Result.Site, site)
				}
			}
			return nil
		}
		counts[name]++
		inners(t, r, 0, inner...)
		done := &r.Txns[0].Txn.EvalDelta
		if want != "?" && fmt.Sprintf("%q", done.Logs) != fmt.Sprintf("%q", slices.DeleteFunc([]string{want}, func(s string) bool { return s == "" })) {
			t.Fatalf("%s %s: logs %q, want %q", w.arm, record.Name, done.Logs, want)
		}
		return done
	}
	// same compares every application with the model: programs, pages, sizes,
	// state and what they cost the factory.
	same := func() {
		t.Helper()
		ad := w.account(self)
		if len(ad.AppParams) != len(apps) {
			t.Fatal("wrong number of applications", len(ad.AppParams), len(apps))
		}
		least := uint64(100_000)
		for id, a := range apps {
			p, code := ad.AppParams[id], programs[a.kind]
			if !bytes.Equal(p.ApprovalProgram, code.approval) || !bytes.Equal(p.ClearStateProgram, code.clear) {
				t.Fatalf("%s %d: not the bytes of %s", w.arm, id, a.kind)
			}
			if uint64(p.ExtraProgramPages) != a.pages || p.GlobalStateSchema.NumUint != a.uints || p.GlobalStateSchema.NumByteSlice != a.texts || p.LocalStateSchema.NumUint != a.local || p.LocalStateSchema.NumByteSlice != 0 {
				t.Fatalf("%s %d: wrong sizes %+v", w.arm, id, p.StateSchemas)
			}
			if !maps.Equal(entries(p.GlobalState), a.state) {
				t.Fatalf("%s %d: state %v, want %v", w.arm, id, p.GlobalState, a.state)
			}
			least += 100_000*(1+a.pages) + 28_500*a.uints + 50_000*a.texts
		}
		if got := ad.MinBalance(rules).Raw; got != least {
			t.Fatal("minimum balance", got, "want", least)
		}
	}
	created := func(d *tx.EvalDelta, at int) basics.AppIndex {
		id := d.InnerTxns[at].ApplyData.ApplicationID
		if id <= last {
			t.Fatal("old ID", id)
		}
		last = id
		return id
	}
	const (
		open   = "open(uint64,bool,uint64)(uint64,uint64)"
		single = "Counter{Program: single, Fee: fee}.Create(from)"
		double = "Counter{Program: double, Fee: fee}.Create(from)"
		spawn  = "itxn.Submit(itxn.Payment{Receiver: to, Amount: amount, Fee: 0}, itxn.ApplicationCall{Program: digits, Note: \"digits\", Fee: 0})"
	)
	owner := s(string(self[:]))
	// The factory pays for the room of what it creates.
	step(short, open, 2000, nil, nil, "", word(1), encode(t, "bool", false), word(0))
	fund := w.pay(0, 100_000+300_000+2*28_500+2*50_000-1)
	w.must("fund", fund)
	step(short, open, 2000, nil, nil, "", word(1), encode(t, "bool", false), word(0))
	w.must("fund", w.pay(0, 100_000_000))
	step(single, open, 1000, nil, nil, "", word(1), encode(t, "bool", false), word(0)) // nobody pays the fee
	d := step("", open, 1000, nil, []string{"appl 0 fee 1000"}, "?", word(1), encode(t, "bool", false), word(1000))
	apps[created(d, 0)] = &spawned{"single", entries{"total": u(1), "name": s("single"), "owner": owner}, 2, 2, 1, 2}
	same()

	for range steps {
		known := slices.Sorted(maps.Keys(apps))
		id := basics.AppIndex(9_999_999)
		if len(known) > 0 && rng.Intn(12) > 0 {
			id = known[rng.Intn(len(known))]
		}
		a := apps[id]
		kind := ""
		if a != nil {
			kind = a.kind
		}
		counter := kind == "single" || kind == "double"
		ids := []basics.AppIndex{id}
		called := []string{fmt.Sprintf("appl %d fee 0", id)}
		unless := func(ok bool, site string) string {
			if ok {
				return ""
			}
			return site
		}
		switch n := rng.Intn(22); {
		case n < 4:
			twice, from := rng.Intn(2) == 0, []uint64{0, 1, 999, 1000, 1001, uint64(rng.Intn(1000))}[rng.Intn(6)]
			kind, by, site := "single", uint64(1), single
			if twice {
				kind, by, site = "double", 2, double
			}
			d := step(unless(from <= 1000, site), open, 2000, nil, []string{"appl 0 fee 0"}, "?", word(from), encode(t, "bool", twice), word(0))
			if d != nil {
				id := created(d, 0)
				if d.Logs[0] != ret(t, "(uint64,uint64)", []any{uint64(id), from * by}) {
					t.Fatal("wrong answer", d.Logs)
				}
				apps[id] = &spawned{kind, entries{"total": u(from), "name": s(kind), "owner": owner}, 2, 2, 1, 2}
			}
		case n < 6:
			to, amount := w.addrs[7], uint64(rng.Intn(3))*1000
			d := step("", "openDigits(address,uint64)uint64", 3000, nil, []string{fmt.Sprintf("pay %d fee 0", amount), "appl 0 fee 0"}, "?", to[:], word(amount))
			id := created(d, 1)
			if d.Logs[0] != ret(t, "uint64", uint64(id)) || d.InnerTxns[0].Txn.Receiver != to || string(d.InnerTxns[1].Txn.Note) != "digits" {
				t.Fatal("wrong answer", d.Logs)
			}
			apps[id] = &spawned{"digits", entries{"owner": owner}, 0, 1, 0, 2}
		case n < 10:
			more, by := uint64(rng.Intn(50)), map[string]uint64{"single": 1, "double": 2, "better": 10}[kind]
			total := uint64(0)
			if by > 0 {
				total = a.state["total"].Uint + more*by
			}
			if step(unless(by > 0, "Counter{ApplicationID: id, Fee: 0}.Add(n)"), "add(uint64,uint64)uint64", 2000, ids, called, ret(t, "uint64", total), word(uint64(id)), word(more)) != nil {
				a.state["total"] = u(total)
				if kind == "better" {
					a.state["calls"] = u(a.state["calls"].Uint + 1)
				}
			}
		case n < 12:
			const site = "Counter{ApplicationID: id, OnCompletion: 4, Program: better, Fee: 0}.Update()"
			if step(unless(counter || kind == "better", site), "improve(uint64)void", 2000, ids, called, "", word(uint64(id))) != nil {
				a.kind = "better"
			}
		case n < 14:
			at := uint64(rng.Intn(4001))
			want := ""
			if at < 4000 {
				want = ret(t, "uint64", uint64(digits[at]-'0'))
			}
			step(unless(kind == "digits" && at < 4000, "Digits{ApplicationID: id, Fee: 0}.Digit(n)"), "digit(uint64,uint64)uint64", 2000, ids, called, want, word(uint64(id)), word(at))
		case n < 17:
			// No program can read one of more than 4,096 bytes.
			step(unless(kind != "digits", "AppParam(id, AppApprovalProgram)"), "improved(uint64)bool", 2000, ids, nil, ret(t, "bool", kind == "better"), word(uint64(id)))
		case n < 19:
			gone := counter || kind == "better"
			want := ""
			if gone {
				want = ret(t, "uint64", a.state["total"].Uint)
			}
			if step(unless(gone, "Counter{ApplicationID: id, OnCompletion: 5, Fee: 0}.Remove()"), "remove(uint64)uint64", 2000, ids, called, want, word(uint64(id))) != nil {
				delete(apps, id)
			}
		case n < 21:
			const site = "Counter{ApplicationID: id, OnCompletion: 4, Program: digits, ExtraProgramPages: pages, GlobalNumUint: uints, GlobalNumByteSlice: texts, Fee: 0}.Update()"
			pages, uints, texts := uint64(rng.Intn(5)), uint64(rng.Intn(5)), uint64(rng.Intn(4))
			if rng.Intn(3) == 0 {
				pages, uints, texts = 0, 0, 0
			}
			good := counter || kind == "better"
			if good && pages+uints+texts > 0 {
				words, strs := uint64(0), uint64(0)
				for _, v := range a.state {
					if v.Type == basics.TealUintType {
						words++
					} else {
						strs++
					}
				}
				size := len(programs["digits"].approval) + len(programs["digits"].clear)
				good = uint64(size) <= 2048*(1+pages) && words <= uints && strs <= texts
			} else {
				pages, uints, texts = 0, 0, 0
			}
			if step(unless(good, site), "enlarge(uint64,uint64,uint64,uint64)void", 2000, ids, called, "", word(uint64(id)), word(pages), word(uints), word(texts)) != nil {
				if a.kind = "digits"; pages > 0 {
					a.pages, a.uints, a.texts = pages, uints, texts
				}
			}
		default:
			const site = "itxn.Submit(itxn.ApplicationCall{ApplicationID: id, OnCompletion: 5, Fee: 0})"
			if step(unless(kind == "digits", site), "discard(uint64)void", 2000, ids, called, "", word(uint64(id))) != nil {
				delete(apps, id)
			}
		}
		same()
	}
	return counts
}

func factoryPrograms(t *testing.T) map[string]pair {
	programs := map[string]pair{}
	for _, name := range []string{"single", "double", "better", "digits"} {
		programs[name] = built(t, "embedded-"+name).pair
	}
	return programs
}

func TestM1Factory(t *testing.T) {
	fixture(t, "factory", func(w *world, c *compiled) {
		programs := factoryPrograms(t)
		if len(programs["digits"].approval) <= 4096 {
			t.Fatal("want a program of two pages")
		}
		counts := factoryLife(t, w, c, programs, 700)
		for _, name := range []string{"open", "add", "improve", "enlarge", "digit", "improved", "remove", "discard"} {
			if counts[name] == 0 || counts[name+" fails"] == 0 {
				t.Error("too few cases of", name)
			}
		}
		t.Log(counts)

		// The program of the escrow signs for its account. The factory takes no
		// payment from another one.
		escrow := signed(t, "embedded-escrow")
		fund := w.pay(1, 1_000_000)
		fund.Receiver = account(escrow)
		w.must("fund.escrow", fund)
		buy := func(amount uint64) (attempt, attempt) {
			pay := w.pay(1, amount)
			pay.Sender = basics.Address{} // the escrow
			call := w.app(1, method("buy(pay)uint64"))
			call.Boxes = make([]tx.BoxRef, 3)
			return attempt{txn: pay}, attempt{txn: call, plain: true}
		}
		sum := uint64(0)
		for _, amount := range []uint64{0, 1, 50_000} {
			sum += amount
			pay, call := buy(amount)
			r := w.spend(escrow, "", pay, call)
			if got := r.Txns[1].Txn.EvalDelta.Logs; len(got) != 1 || got[0] != ret(t, "uint64", sum) {
				t.Fatalf("logs %q", got)
			}
		}
		pay, call := buy(50_001)
		w.spend(escrow, ":rejected by logic", pay, call)
		w.ends(c, "trap", "not from the escrow", w.pay(1, 100), call.txn)
		w.holds(map[string]basics.TealValue{"sold": u(sum)})
	})
}

// The same calls on the factory of PuyaPy, which creates the programs of
// PuyaPy. Both must do the same to the applications and to the balances.
func TestM1PuyaFactory(t *testing.T) {
	dir := os.Getenv("M1_PUYA")
	if dir == "" {
		t.Skip("m1/run.sh found no PuyaPy")
	}
	load := func(name string) pair {
		var p pair
		for part, code := range map[string]*[]byte{"approval": &p.approval, "clear": &p.clear} {
			b, e := os.ReadFile(filepath.Join(dir, name+"."+part+".bin"))
			check(t, e)
			*code = b
		}
		return p
	}
	c, ours := built(t, "factory"), factoryPrograms(t)
	theirs := map[string]pair{"single": load("Counter"), "double": load("double/Counter"), "better": load("Better"), "digits": load("Digits")}
	code := []pair{c.pair, load("Factory")}
	var arms [2]*world
	for i, arm := range []string{"TealGo", "PuyaPy"} {
		arms[i] = open(t, arm, code[i])
		defer arms[i].l.Close()
		factoryLife(t, arms[i], map[int]*compiled{0: c}[i], []map[string]pair{ours, theirs}[i], 300)
	}
	sums := map[string][3]int{}
	for i, a := range arms[0].records {
		b := arms[1].records[i]
		if a.Name != b.Name || (a.Failure == "") != (b.Failure == "") {
			t.Fatalf("%s: %s, but %s: %s", a.Name, a.Result.Outcome, b.Name, b.Result.Outcome)
		}
		if _, sig, ok := strings.Cut(a.Name, "."); ok && a.Failure == "" {
			n := sums[sig]
			sums[sig] = [3]int{n[0] + 1, n[1] + a.Cost, n[2] + b.Cost}
		}
	}
	for _, sig := range slices.Sorted(maps.Keys(sums)) {
		n := sums[sig]
		t.Logf("%-40s %3d calls, cost %3d here, %3d in PuyaPy", sig, n[0], n[1]/n[0], n[2]/n[0])
	}
	size := func(p map[string]pair) (n int) {
		for _, x := range p {
			n += len(x.approval) + len(x.clear)
		}
		return n
	}
	t.Logf("PuyaPy factory: %d groups, %d bytes with %d of its programs here, %d with %d there", len(arms[0].records), len(code[0].approval), size(ours), len(code[1].approval), size(theirs))
}
