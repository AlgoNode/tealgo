package tealtest_test

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// ledger is all that a node knows about an application, without its number and
// the version that counts updates.
type ledger struct {
	Creator                string
	Approval, Clear        []byte
	Extra                  uint64
	Global, Local          models.ApplicationStateSchema
	State                  map[string]models.TealValue
	Members                []map[string]models.TealValue
	Joined                 []bool
	Boxes                  map[string][]byte
	Balance, Least         uint64
	Assets                 map[uint64]uint64
	TotalBytes, TotalBoxes uint64
}

func ledgerOf(t *testing.T, app *tealtest.App, members ...crypto.Account) ledger {
	t.Helper()
	node := app.Node.Algod
	a := must[models.Application](t)(node.GetApplicationByID(app.ID).Do(t.Context())).Params
	account := must[models.Account](t)(node.AccountInformation(app.Address().String()).Do(t.Context()))
	values := func(rows []models.TealKeyValue) map[string]models.TealValue {
		out := map[string]models.TealValue{}
		for _, r := range rows {
			out[r.Key] = r.Value
		}
		return out
	}
	l := ledger{Creator: a.Creator, Approval: a.ApprovalProgram, Clear: a.ClearStateProgram, Extra: a.ExtraProgramPages, Global: a.GlobalStateSchema, Local: a.LocalStateSchema,
		State: values(a.GlobalState), Boxes: map[string][]byte{}, Balance: account.Amount, Least: account.MinBalance, Assets: map[uint64]uint64{},
		TotalBytes: account.TotalBoxBytes, TotalBoxes: account.TotalBoxes}
	for _, h := range account.Assets {
		l.Assets[h.AssetId] = h.Amount
	}
	for _, b := range must[models.BoxesResponse](t)(node.GetApplicationBoxes(app.ID).Do(t.Context())).Boxes {
		l.Boxes[string(b.Name)] = must[models.Box](t)(node.GetApplicationBoxByName(app.ID, b.Name).Do(t.Context())).Value
	}
	for _, m := range members {
		info, err := node.AccountApplicationInformation(m.Address.String(), app.ID).Do(t.Context())
		l.Joined = append(l.Joined, err == nil && info.AppLocalState.Schema.NumUint > 0)
		l.Members = append(l.Members, values(info.AppLocalState.KeyValue))
	}
	return l
}

// TestPrepareAsCalls compares a prepared application with one that got the same
// state by calls of its own methods.
func TestPrepareAsCalls(t *testing.T) {
	for _, version := range []int{13, 14} {
		t.Run(fmt.Sprint("AVM ", version), func(t *testing.T) {
			node := tealtest.StartAVM(t, version)
			c := tealtest.BuildWith(t, "testdata/shares.go", compiler.Options{AVM: version})
			owner, ann := node.Account(t, 100_000_000), node.Account(t, 10_000_000)
			asset := node.Asset(t, owner, 1_000)
			called := must[*tealtest.App](t)(node.Create(c, owner, "create"))
			node.Pay(t, called.Address(), 20_000_000)
			call := func(from crypto.Account, fees uint64, method string, args ...any) {
				t.Helper()
				if _, err := called.Do(from, fees, method, args...); err != nil {
					t.Fatal(err)
				}
			}
			call(owner, 1, "label", []byte("gold"))
			call(owner, 1, "flag", 3, true, 9)
			call(owner, 1, "flag", 4, false, 0)
			join := must[transaction.AddMethodCallParams](t)(called.Params(ann, "join"))
			join.OnComplete = types.OptInOC
			must[transaction.ABIMethodResult](t)(called.Send(join))
			huge := new(big.Int).Lsh(big.NewInt(1), 100)
			call(ann, 1, "mark", 7, huge)
			call(ann, 1, "deposit", 1_000, "héllo")
			call(owner, 1, "deposit", 40, "")
			call(owner, 1, "fill", []uint64{6, 7})
			call(owner, 1, "grow", 6)
			call(owner, 1, "name", "ann", ann.Address)
			call(owner, 2, "hold", asset)
			node.Execute(t, node.Transfer(t, owner, called.Address(), asset, 12))

			large := make([]uint64, 4096)
			large[237], large[4095] = math.MaxUint64, 6
			prepared, err := node.Prepare(c, owner, tealtest.State{
				Values: tealtest.Values{
					"Owner": owner.Address, "total": 1_040, "label": "gold",
					"flags": tealtest.Entries{{3, true}, {4, false}},
					"votes": tealtest.Entries{{3, 9}, {4, 0}},
					"rows":  tealtest.Entries{{ann.Address, []any{975, true, "héllo"}}, {owner.Address, []any{39, true, ""}}},
					"list":  []uint64{6, 7},
					"large": large,
					"names": tealtest.Entries{{"ann", ann.Address}},
				},
				Local:   []tealtest.Member{{Account: ann, Values: tealtest.Values{"credit": 5, "marks": tealtest.Entries{{7, huge}}}}},
				Assets:  map[uint64]uint64{asset: 12},
				Balance: 20_000_000,
			})
			if err != nil {
				t.Fatal(err)
			}
			want, got := ledgerOf(t, called, ann, owner), ledgerOf(t, prepared, ann, owner)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("prepared\n%+v\ncalled\n%+v", got, want)
			}
			if len(want.Boxes) != 5 || len(want.State) != 7 || len(want.Members[0]) != 2 || !want.Joined[0] || want.Joined[1] {
				t.Errorf("the calls left too little to compare: %+v", want)
			}
			// Both go on in the same way, and failures have their place.
			for _, app := range []*tealtest.App{called, prepared} {
				if left, err := app.Do(owner, 1, "withdraw", ann.Address); err != nil || left != uint64(0) {
					t.Error(left, err)
				}
				_, err := app.Do(owner, 1, "withdraw", app.Address())
				var f *tealtest.Failure
				if !errors.As(err, &f) || f.App != app.ID || f.File != "testdata/shares.go" || f.Source != "rows[who]" {
					t.Error(err)
				}
			}

			least := must[*tealtest.App](t)(node.Prepare(c, owner, tealtest.State{Values: tealtest.Values{"list": []uint64{1}}}))
			if l := ledgerOf(t, least); l.Balance != l.Least {
				t.Errorf("the balance is %d and not the least, %d", l.Balance, l.Least)
			}
			if l := ledgerOf(t, must[*tealtest.App](t)(node.Prepare(c, owner, tealtest.State{}))); l.Balance != 0 {
				t.Error("without a state the balance is", l.Balance)
			}
		})
	}
}

func TestPrepareRefuses(t *testing.T) {
	node := tealtest.Start(t)
	c := tealtest.Build(t, "testdata/shares.go", nil)
	owner := node.Account(t, 100_000_000)
	before := node.Round(t)
	for _, x := range []struct {
		state tealtest.State
		want  string
	}{
		{tealtest.State{Values: tealtest.Values{"totl": 5}}, `has no variable "totl" in storage, only box large, box list`},
		{tealtest.State{Values: tealtest.Values{"": 5}}, `has no variable ""`},
		{tealtest.State{Values: tealtest.Values{"total": "5"}}, "total: 5 (string) is no value for uint64"},
		{tealtest.State{Values: tealtest.Values{"total": -5}}, "total: -5 (int) is no value for uint64"},
		{tealtest.State{Values: tealtest.Values{"owner": []byte{1, 2}}}, "is no value for address"},
		{tealtest.State{Values: tealtest.Values{"label": 7}}, "label: int is no value for bytes"},
		{tealtest.State{Values: tealtest.Values{"credit": 7}}, "credit: local credit cannot stand here"},
		{tealtest.State{Local: []tealtest.Member{{Account: owner, Values: tealtest.Values{"total": 7}}}}, "total: global total cannot stand here"},
		{tealtest.State{Values: tealtest.Values{"votes": 7}}, "votes is a map: its value must be tealtest.Entries, not int"},
		{tealtest.State{Values: tealtest.Values{"votes": tealtest.Entries{{"a", 7}}}}, "votes, key 0: a (string) is no value for uint64"},
		{tealtest.State{Values: tealtest.Values{"votes": tealtest.Entries{{1, 7}, {1, 8}}}}, "votes, entry 1 is there twice"},
		{tealtest.State{Values: tealtest.Values{"total": 1, "Total": 1}}, "total is there twice"},
		{tealtest.State{Values: tealtest.Values{"rows": tealtest.Entries{{owner.Address, []any{1, true}}}}}, "is no value for (uint64,bool,string)"},
		{tealtest.State{Values: tealtest.Values{"large": make([]uint64, 999)}}, "is no value for uint64[4096]"},
		{tealtest.State{Values: tealtest.Values{"list": []uint64{1}}, Balance: 100_000}, "the balance 100000 is less than the 108100 that"},
	} {
		if _, err := node.Prepare(c, owner, x.state); err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%+v: %v\nwant %s", x.state, err, x.want)
		}
	}
	if now := node.Round(t); now != before {
		t.Errorf("a refused state sent something: round %d after %d", now, before)
	}
	// What the ledger refuses.
	votes := tealtest.Entries{{1, 1}, {2, 2}, {3, 3}, {4, 4}}
	if _, err := node.Prepare(c, owner, tealtest.State{Values: tealtest.Values{"votes": votes}}); err == nil || !strings.Contains(err.Error(), "votes, entry 3") || !strings.Contains(err.Error(), "exceeds schema") {
		t.Error(err)
	}
	if _, err := node.Prepare(c, owner, tealtest.State{Values: tealtest.Values{"label": strings.Repeat("x", 124)}}); err == nil || !strings.Contains(err.Error(), "label") {
		t.Error(err)
	}
}

func TestUntilRound(t *testing.T) {
	node := tealtest.Start(t)
	start := time.Now()
	node.UntilRound(t, 200)
	t.Log(time.Since(start), "for 199 rounds")
	if r := node.Round(t); r != 199 {
		t.Error(r)
	}
	node.UntilRound(t, 200)
	if text := stopped(t, func(t testing.TB) { node.UntilRound(t, 199) }); text != "the next round is 200 already, after 199" {
		t.Error(text)
	}
}
