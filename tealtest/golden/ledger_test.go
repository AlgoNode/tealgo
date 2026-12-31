package golden_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/AlgoNode/tealgo/tealtest/golden"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

const sources = "../../examples/golden/testdata/"

type scenario struct {
	*testing.T
	node                *tealtest.Node
	contract            *tealtest.Contract
	a, b, c             crypto.Account
	owner, bob, carol   golden.Client
	successes, refusals int
	observed            map[string]measurement
}

func TestGolden(t *testing.T) {
	n := tealtest.Start(t)
	results := make(map[string]measurement)
	ran := 0
	examples := []struct {
		path string
		run  func(*scenario)
	}{
		{"beginner/hello", (*scenario).hello},
		{"beginner/counter", (*scenario).counter},
		{"beginner/savings", (*scenario).savings},
		{"beginner/payment", (*scenario).payment},
		{"beginner/asset", (*scenario).asset},
		{"beginner/voting", (*scenario).voting},
		{"intermediate/crowdfunding", (*scenario).crowdfunding},
		{"intermediate/vesting", (*scenario).vesting},
		{"intermediate/escrow", (*scenario).escrow},
		{"intermediate/marketplace", (*scenario).marketplace},
		{"intermediate/multisig", (*scenario).multisig},
		{"intermediate/timelock", (*scenario).timelock},
		{"advanced/amm", (*scenario).amm},
		{"advanced/staking", (*scenario).staking},
		{"advanced/governance", (*scenario).governance},
		{"advanced/oracle", (*scenario).oracle},
		{"advanced/factory", (*scenario).factory},
		{"advanced/arbitrage", (*scenario).arbitrage},
	}
	files := must[[]string](t)(filepath.Glob(sources + "*/*.go"))
	if len(examples) != 18 || len(files) != len(examples) {
		t.Fatalf("expected 18 scenarios and contracts, got %d and %d", len(examples), len(files))
	}
	seen := map[string]bool{}
	for _, ex := range examples {
		if seen[ex.path] {
			t.Fatal("duplicate scenario", ex.path)
		}
		seen[ex.path] = true
		t.Run(ex.path, func(t *testing.T) {
			contract := tealtest.BuildWith(t, sources+ex.path+".go", compiler.Options{AVM: 14})
			user := func() crypto.Account { return n.Account(t, 100_000_000) }
			s := &scenario{T: t, node: n, contract: contract, a: user(), b: user(), c: user(), observed: map[string]measurement{}}
			ex.run(s)
			if s.successes == 0 || s.refusals == 0 {
				t.Fatal("need both an accepted and a refused call")
			}
			for _, method := range contract.Methods {
				m, ok := s.observed[method.Name]
				if !ok {
					t.Fatalf("missing client coverage for %s", method.GetSignature())
				}
				results[ex.path+"\t"+method.Name] = m
			}
			ran++
		})
	}
	if !t.Failed() {
		checkProfile(t, results, ran)
	}
}

func must[T any](t testing.TB) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func (s *scenario) deploy(args ...any) *tealtest.App {
	s.Helper()
	app := &tealtest.App{Contract: s.contract, Node: s.node}
	p := must[transaction.AddMethodCallParams](s)(app.Params(s.a, "create", args...))
	s.send(golden.Call{App: app, Params: p})
	s.owner = golden.Client{App: app, From: s.a}
	s.bob = golden.Client{App: app, From: s.b}
	s.carol = golden.Client{App: app, From: s.c}
	// Sponsor account and box minimums separately from contract deposits.
	s.node.Pay(s, app.Address(), 2_000_000)
	return app
}

func (s *scenario) send(c golden.Call) transaction.ABIMethodResult {
	s.Helper()
	sim, err := c.Simulate(context.Background())
	if err != nil {
		s.Fatalf("%s: %v", c.Params.Method.Name, err)
	}
	if sim.AppBudgetConsumed == 0 || sim.AppBudgetConsumed > sim.AppBudgetAdded {
		s.Fatal("invalid budget", sim)
	}
	r := must[transaction.ABIMethodResult](s)(c.Send())
	s.successes++
	name := c.Params.Method.Name
	fee := uint64(c.Params.SuggestedParams.Fee)
	for _, a := range c.Params.MethodArgs {
		if leg, ok := a.(transaction.TransactionWithSigner); ok {
			fee += uint64(leg.Txn.Fee)
		}
	}
	m := s.observed[name]
	m.Approval, m.Clear = len(c.App.Files["approval.bin"]), len(c.App.Files["clear.bin"])
	m.Units = max(m.Units, sim.AppBudgetConsumed)
	m.Budget = max(m.Budget, sim.AppBudgetAdded)
	m.Fee = max(m.Fee, fee)
	s.observed[name] = m
	s.Logf("%s used %d/%d units, group fee %d microAlgos", name, sim.AppBudgetConsumed, sim.AppBudgetAdded, fee)
	return r
}

func (s *scenario) want(c golden.Call, expected any) transaction.ABIMethodResult {
	s.Helper()
	r := s.send(c)
	if !reflect.DeepEqual(r.ReturnValue, expected) {
		s.Fatalf("%s returned %#v, want %#v", c.Params.Method.Name, r.ReturnValue, expected)
	}
	return r
}

func (s *scenario) reject(c golden.Call, reason string) {
	s.Helper()
	_, err := c.Send()
	var f *tealtest.Failure
	if !errors.As(err, &f) || f.App != c.App.ID || f.Message != reason || !strings.Contains(f.Source, "Assert(") && !strings.Contains(f.Source, "panic(") {
		s.Fatalf("expected %s to refuse %q, got %v", c.Params.Method.Name, reason, err)
	}
	s.refusals++
}

func (s *scenario) state(key string, want uint64) {
	s.Helper()
	if got := s.owner.App.Global(s, key); got != want {
		s.Fatalf("%s = %v, want %d", key, got, want)
	}
}

func (s *scenario) balance(a types.Address) uint64 {
	s.Helper()
	r, err := s.node.Algod.AccountInformation(a.String()).Do(context.Background())
	if err != nil {
		s.Fatal(err)
	}
	return r.Amount
}

func (s *scenario) units(a types.Address, id uint64) uint64 {
	s.Helper()
	r, err := s.node.Algod.AccountAssetInformation(a.String(), id).Do(context.Background())
	if err != nil {
		s.Fatal(err)
	}
	return r.AssetHolding.Amount
}

// Create a fresh asset with a fixed supply, then opt in the other holders.
func (s *scenario) coin(supply uint64, holders ...crypto.Account) uint64 {
	s.Helper()
	ctx := context.Background()
	params := func() types.SuggestedParams {
		sp := must[types.SuggestedParams](s)(s.node.Algod.SuggestedParams().Do(ctx))
		sp.FlatFee = true
		sp.Fee = types.MicroAlgos(sp.MinFee)
		return sp
	}
	sign := func(from crypto.Account, tx types.Transaction) string {
		var group transaction.AtomicTransactionComposer
		err := group.AddTransaction(transaction.TransactionWithSigner{Txn: tx, Signer: transaction.BasicAccountTransactionSigner{Account: from}})
		if err != nil {
			s.Fatal(err)
		}
		return must[transaction.ExecuteResult](s)(group.Execute(s.node.Algod, ctx, 4)).TxIDs[0]
	}
	tx := must[types.Transaction](s)(transaction.MakeAssetCreateTxn(s.a.Address.String(), nil, params(), supply, 0, false, "", "", "", "", "EX", "Example", "", ""))
	info, _, err := s.node.Algod.PendingTransactionInformation(sign(s.a, tx)).Do(ctx)
	if err != nil || info.AssetIndex == 0 {
		s.Fatal("asset creation", err)
	}
	for _, a := range holders {
		addr := a.Address.String()
		opt := must[types.Transaction](s)(transaction.MakeAssetTransferTxn(addr, addr, 0, nil, params(), "", info.AssetIndex))
		sign(a, opt)
	}
	return info.AssetIndex
}

func (s *scenario) advance(rounds int) {
	for range rounds {
		s.node.Pay(s, s.a.Address, 1000)
	}
}

func (s *scenario) hello() {
	s.deploy()
	s.reject(s.bob.Greet(""), "name length")
	msg := s.send(s.bob.Greet("Ada")).ReturnValue.([]any)
	var got []byte
	for _, v := range msg {
		got = append(got, v.(byte))
	}
	if string(got) != "Hello, Ada" {
		s.Fatalf("greeting: %q", got)
	}
}

func (s *scenario) counter() {
	s.deploy(uint64(41))
	s.want(s.bob.Increment(41), uint64(42))
	s.reject(s.carol.Increment(41), "stale count")
	s.state("count", 42)
}

func (s *scenario) savings() {
	app := s.deploy()
	before := s.balance(app.Address())
	s.want(s.owner.Deposit(50_000), uint64(50_000))
	s.reject(s.bob.Withdraw(1), "only owner")
	s.reject(s.owner.Withdraw(50_001), "insufficient savings")
	s.want(s.owner.Withdraw(50_000), uint64(0))
	if s.balance(app.Address()) != before {
		s.Fatal("deposit not returned")
	}
	s.state("saved", 0)
}

func (s *scenario) payment() {
	s.deploy(uint64(25_000))
	before := s.balance(s.a.Address)
	s.reject(s.bob.Receipt(s.a.Address, 24_999), "wrong price")
	s.want(s.bob.Receipt(s.a.Address, 25_000), uint64(1))
	if s.balance(s.a.Address) != before+25_000 {
		s.Fatal("payment did not settle exactly once")
	}
}

func (s *scenario) asset() {
	app := s.deploy()
	s.reject(s.bob.Issue(100), "only issuer")
	id := s.send(s.owner.Issue(100)).ReturnValue.(uint64)
	if id == 0 || s.units(app.Address(), id) != 100 {
		s.Fatal("unexpected issuance")
	}
	s.reject(s.owner.Issue(1), "invalid issue")
	s.state("token", id)
}

func (s *scenario) voting() {
	s.deploy(s.b.Address)
	s.reject(s.carol.Vote(true), "not a voter")
	s.want(s.bob.Vote(true), uint64(1))
	s.reject(s.bob.Vote(true), "already voted")
	s.want(s.owner.Vote(false), uint64(1))
	s.state("voted", 3)
}
