package tealtest_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"math/rand"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/abi"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// The ARC-56 file of SmartAsa in version 3.0.1 of
// https://github.com/algorandfoundation/arc20, commit
// 74781d8e0844c613d4e863c4aa9bb6c0c5009a6d. It is under the GPL-3.0, so it is not
// part of this repository.
const referenceDigest = "1ed64a398e102f224f8bece00adf079698423f97f7ea3feb5d4a40dd56f0873f"

type side struct {
	smart
	prefix string // of the box of an account
}

// params describes one call with every reference that it can need.
func (s side) params(from crypto.Account, about []types.Address, method string, args ...any) transaction.AddMethodCallParams {
	s.t.Helper()
	p := must[transaction.AddMethodCallParams](s.t)(s.app.Params(from, method, args...))
	p.SuggestedParams.Fee = 4000
	for _, who := range append([]types.Address{from.Address}, about...) {
		p.BoxReferences = append(p.BoxReferences, box(s.prefix, who))
	}
	if s.asset != 0 {
		p.ForeignAssets = []uint64{s.asset}
	}
	if method == "asset_destroy" && s.prefix == "f" {
		p.OnComplete = types.DeleteApplicationOC
	}
	return p
}

// group puts the deposit for a box before a freeze, which the reference demands.
func (s side) group(p transaction.AddMethodCallParams) (group transaction.AtomicTransactionComposer) {
	s.t.Helper()
	if p.Method.Name == "account_freeze" {
		tx, err := transaction.MakePaymentTxn(p.Sender.String(), s.app.Address().String(), 18_100, p.Note, "", s.suggested())
		s.ok("deposit", err)
		s.ok("deposit", group.AddTransaction(transaction.TransactionWithSigner{Txn: tx, Signer: p.Signer}))
	}
	s.ok("group", tealtest.Add(&group, p))
	return group
}

var loggedCode = regexp.MustCompile(`ERR:(\w+)`)

// try simulates a call. It returns the code of the refusal and the cost.
func (s side) try(p transaction.AddMethodCallParams) (refusal string, cost uint64) {
	s.t.Helper()
	group := s.group(p)
	r, err := group.Simulate(context.Background(), s.node.Algod, models.SimulateRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	g := r.SimulateResponse.TxnGroups[0]
	if g.FailureMessage == "" {
		return "", g.AppBudgetConsumed
	}
	for _, log := range g.TxnResults[len(g.TxnResults)-1].TxnResult.Logs {
		if m := loggedCode.FindSubmatch(log); m != nil {
			return string(m[1]), 0
		}
	}
	for _, short := range []string{"underflow", "overflow", "must optin", "budget"} {
		if strings.Contains(g.FailureMessage, short) {
			return short, 0
		}
	}
	_, after, _ := strings.Cut(g.FailureMessage, ": ")
	return "other: " + after[:min(len(after), 50)], 0
}

func TestReferenceSmartASA(t *testing.T) {
	name := os.Getenv("TEALGO_ARC20")
	if name == "" {
		t.Skip("TEALGO_ARC20 names no SmartAsa.arc56.json of algorandfoundation/arc20 3.0.1")
	}
	data, err := os.ReadFile(name)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != referenceDigest {
		t.Fatal("not the file of version 3.0.1", err)
	}
	var spec struct {
		Methods  []abi.Method
		ByteCode struct{ Approval, Clear []byte }
	}
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	extra := (len(spec.ByteCode.Approval) + len(spec.ByteCode.Clear) - 1) / 2048
	reference := &tealtest.Contract{Methods: spec.Methods, Artifact: &compiler.Artifact{App: &front.App{Extra: extra},
		Files: map[string][]byte{"approval.bin": spec.ByteCode.Approval, "clear.bin": spec.ByteCode.Clear}}}
	reference.App.Global.Reserved = [2]int{6, 8}

	for _, frozen := range []bool{false, true} {
		t.Run(fmt.Sprint(frozen), func(t *testing.T) {
			t.Parallel()
			compareSmart(t, reference, frozen)
		})
	}
}

// compareSmart makes random calls on our example, without its limit, and on the
// reference. Each is simulated on both and made if both accept it, so their
// states stay equal.
func compareSmart(t *testing.T, reference *tealtest.Contract, defaultFrozen bool) {
	node := tealtest.Start(t)
	contract := tealtest.Build(t, smartFile, nil)
	var who [7]crypto.Account
	for i := range who {
		who[i] = node.Account(t, 1_000_000_000)
	}
	creator, manager, reserve, freezer, clawback := who[0], who[1], who[2], who[3], who[4]
	sides := [2]side{
		{smart{t: t, node: node, app: must[*tealtest.App](t)(node.Create(contract, creator, "create", uint64(math.MaxUint64)))}, "frozen"},
		{smart{t: t, node: node, app: must[*tealtest.App](t)(node.Create(reference, creator, "app_create", 0))}, "f"},
	}
	c := setup{5000, 6, defaultFrozen, "UNIT", "The name", "https://example.com", make([]byte, 32), manager.Address, reserve.Address, freezer.Address, clawback.Address}
	costs, differences, agreed := map[string][2]uint64{}, map[string]int{}, map[string]int{}

	// both makes the same call on both sides, if both accept it.
	both := func(kind string, from crypto.Account, about func(side) []types.Address, method string, args func(side) []any) (accepted bool, results [2]any) {
		t.Helper()
		var ps [2]transaction.AddMethodCallParams
		var refusals [2]string
		var spent [2]uint64
		for i, s := range sides {
			var boxes []types.Address
			if about != nil {
				boxes = about(s)
			}
			ps[i] = s.params(from, boxes, method, args(s)...)
			refusals[i], spent[i] = s.try(ps[i])
		}
		if (refusals[0] == "") != (refusals[1] == "") {
			differences[fmt.Sprintf("%s: ours %q, reference %q", kind, refusals[0], refusals[1])]++
			return false, results
		}
		if refusals[0] != "" {
			agreed[fmt.Sprintf("%s: %s = %s", kind, refusals[0], refusals[1])]++
			return false, results
		}
		agreed[kind]++
		for i := range sides {
			most := costs[kind]
			most[i] = max(most[i], spent[i])
			costs[kind] = most
			group := sides[i].group(ps[i])
			r := must[transaction.ExecuteResult](t)(group.Execute(node.Algod, context.Background(), 4))
			results[i] = r.MethodResults[0].ReturnValue
		}
		return true, results
	}
	for i := range sides {
		node.Pay(t, sides[i].app.Address(), 10_000_000)
	}
	ok, ids := both("create", creator, nil, "asset_create", func(side) []any { return c.args() })
	if !ok {
		t.Fatal(differences, agreed)
	}
	for i := range sides {
		sides[i].asset = ids[i].(uint64)
		for _, x := range who {
			sides[i].optIn(x)
		}
	}
	place := func(s side, i int) types.Address {
		switch i {
		case len(who):
			return s.app.Address()
		case len(who) + 1:
			return types.Address{}
		}
		return who[i].Address
	}
	r := rand.New(rand.NewSource(1))
	for step := range 700 {
		caller := who[r.Intn(len(who))]
		switch pick := r.Intn(14); {
		case pick == 0:
			if r.Intn(4) > 0 {
				caller = freezer
			}
			on := r.Intn(4) == 0
			both("asset_freeze", caller, nil, "asset_freeze", func(s side) []any { return []any{s.asset, on} })
		case pick <= 3:
			if r.Intn(4) > 0 {
				caller = freezer
			}
			x, on := r.Intn(len(who)+1), r.Intn(4) == 0
			both(fmt.Sprintf("account_freeze app=%v", x == len(who)), caller, func(s side) []types.Address { return []types.Address{place(s, x)} }, "account_freeze",
				func(s side) []any { return []any{s.asset, place(s, x), on} })
		case pick == 4:
			next, what := c, r.Intn(9)
			if r.Intn(6) > 0 {
				caller = manager
			}
			switch what {
			case 0:
				next.total = uint64(r.Intn(8000))
			case 1:
				next.decimals = uint32(r.Intn(22))
			case 2:
				next.defaultFrozen = !c.defaultFrozen
			case 3:
				next.unit = strings.Repeat("u", r.Intn(12))
			case 4:
				next.name = strings.Repeat("n", r.Intn(40))
			case 5:
				next.url = strings.Repeat("l", 80+r.Intn(30))
			case 6:
				next.hash = make([]byte, []int{0, 31, 32, 33}[r.Intn(4)])
			}
			label := []string{"total", "decimals", "default_frozen", "unit_name", "name", "url", "metadata_hash", "nothing", "nothing"}[what]
			if ok, _ := both("asset_config "+label, caller, nil, "asset_config", func(s side) []any { return append([]any{s.asset}, next.args()...) }); ok {
				c = next
			}
		default:
			from, to := r.Intn(len(who)+2), r.Intn(len(who)+1)
			switch r.Intn(6) {
			case 0:
				caller, from = reserve, len(who)
			case 1:
				caller, from, to = reserve, 2, len(who)
			case 2:
				caller = clawback
			case 3, 4:
				from = slices.IndexFunc(who[:], func(x crypto.Account) bool { return x.Address == caller.Address })
			}
			amount := uint64(r.Intn(1500))
			if r.Intn(6) == 0 {
				amount = 0
			}
			role := func(i int) string {
				return []string{"other", "other", "reserve", "other", "clawback", "other", "other", "app", "zero"}[i]
			}
			at := slices.IndexFunc(who[:], func(x crypto.Account) bool { return x.Address == caller.Address })
			kind := fmt.Sprintf("transfer by %s, %s to %s", role(at), role(from), role(to))
			if at == from {
				kind += ", own"
			}
			if amount == 0 {
				kind += ", nothing"
			}
			both(kind, caller, func(s side) []types.Address { return []types.Address{place(s, from), place(s, to)} }, "asset_transfer",
				func(s side) []any { return []any{s.asset, amount, place(s, from), place(s, to)} })
		}
		if step%50 == 49 {
			for _, x := range who {
				if a, b := sides[0].held(x.Address), sides[1].held(x.Address); a != b {
					t.Fatalf("step %d: balances %d and %d", step, a, b)
				}
			}
			for _, method := range []string{"get_asset_config", "get_asset_is_frozen", "get_circulating_supply"} {
				if ok, got := both(method, who[5], nil, method, func(s side) []any { return []any{s.asset} }); !ok || flat([]any{got[0]}) != flat([]any{got[1]}) {
					t.Fatalf("step %d: %s %v", step, method, got)
				}
			}
			for i := range who {
				if ok, got := both("get_account_is_frozen", who[5], func(side) []types.Address { return []types.Address{who[i].Address} }, "get_account_is_frozen",
					func(s side) []any { return []any{s.asset, who[i].Address} }); !ok || got[0] != got[1] {
					t.Fatalf("step %d: %v", step, got)
				}
			}
		}
	}
	// Only the limits of some fields differ. docs/STDLIB.md lists them.
	known := map[string]bool{
		`asset_config default_frozen: ours "Default", reference ""`:            true,
		`asset_config metadata_hash: ours "", reference "metadataHashInvalid"`: true,
		`asset_config unit_name: ours "Config", reference ""`:                  true,
		`asset_config name: ours "Config", reference ""`:                       true,
		`asset_config url: ours "Config", reference ""`:                        true,
	}
	for _, x := range slices.Sorted(maps.Keys(differences)) {
		if !known[x] {
			t.Errorf("%d times %s", differences[x], x)
		}
	}
	if len(differences) < 4 || len(agreed) < 80 {
		t.Errorf("%d differences and %d kinds of equal calls", len(differences), len(agreed))
	}
	for _, x := range slices.Sorted(maps.Keys(agreed)) {
		t.Logf("same %4d %s", agreed[x], x)
	}
	for _, x := range slices.Sorted(maps.Keys(costs)) {
		t.Logf("cost %4d ours, %4d reference: %s", costs[x][0], costs[x][1], x)
	}
}
