package tealtest_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

const contracts, examples = "../m1/testdata/", "../examples/testdata/"

// must returns the result of a call that has to succeed.
func must[T any](t *testing.T) func(v T, err error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// refused checks the place of a failure. A contract line holds the text.
func refused(t *testing.T, err error, app uint64, file, text, message string) {
	t.Helper()
	var f *tealtest.Failure
	if !strings.Contains(file, "shared/") && !strings.HasPrefix(file, examples) {
		file = contracts + file
	}
	if !errors.As(err, &f) || f.App != app || f.File != file || f.Message != message || !strings.Contains(f.Source, text) || f.Line < 2 {
		t.Fatalf("want %s %q %q, got %+v: %v", file, text, message, f, err)
	}
}

func TestContracts(t *testing.T) {
	node := tealtest.Start(t)
	user := node.Account(t, 100_000_000)
	call, create := must[any](t), must[*tealtest.App](t)

	// This contract has a manual router.
	t.Run("stations", func(t *testing.T) {
		const file = examples + "stations.go"
		c := tealtest.Build(t, file, nil)
		_, err := node.Create(c, user, "open", 101)
		refused(t, err, 0, file, "next <= percent", "limit is a percentage")
		app := create(node.Create(c, user, "open", 10))
		reporter := node.Account(t, 10_000_000)
		call(app.Call(user, "add_station", 7, reporter.Address))
		call(app.Call(reporter, "report", 7, 1000))
		// Blocks follow each other by a fixed number of seconds from here on.
		if _, err := node.Algod.SetBlockTimeStampOffset(3600).Do(context.Background()); err != nil {
			t.Fatal(err)
		}
		before := call(app.Call(user, "latest", 7)).([]any)
		call(app.Call(reporter, "report", 7, 1100))
		after := call(app.Call(user, "latest", 7)).([]any)
		if before[0] != uint64(1000) || after[0] != uint64(1100) || after[1].(uint64) < before[1].(uint64)+3600 {
			t.Fatal(before, after)
		}
		if v := app.Global(t, "keeper"); !bytes.Equal(v.([]byte), user.Address[:]) || app.Global(t, "none") != nil {
			t.Fatal(v)
		}
		_, err = app.Call(reporter, "report", 7, 1211)
		refused(t, err, app.ID, file, "value <= last+step", "reading is too high")
		_, err = app.Call(reporter, "report", 7, 989)
		refused(t, err, app.ID, file, "value+step >= last", "reading is too low")
		call(app.Call(reporter, "report", 7, 990))
		_, err = app.Call(user, "report", 7, 1000)
		refused(t, err, app.ID, file, "txn.Sender == who", "only the reporter of the station")
		call(app.Call(user, "silence", 7, true))
		_, err = app.Call(reporter, "report", 7, 1000)
		refused(t, err, app.ID, file, "!silent.Exists(id)", "station is silent")
		call(app.Call(user, "silence", 7, false))
		call(app.Call(user, "replace_reporter", 7, user.Address))
		call(app.Call(user, "report", 7, 1000))
		call(app.Call(user, "nominate", reporter.Address))
		_, err = app.Call(user, "accept")
		refused(t, err, app.ID, file, "txn.Sender == next", "only the nominee")
		call(app.Call(reporter, "accept"))
		_, err = app.Call(user, "drop_station", 7)
		refused(t, err, app.ID, file, "txn.Sender == keeper", "only the keeper")
		call(app.Call(reporter, "drop_station", 7))
		if n := call(app.Call(user, "stations")); n != uint64(0) {
			t.Fatal(n)
		}
		_, err = app.Call(user, "latest", 7)
		refused(t, err, app.ID, file, "Assert(ok,", "no reading yet")
	})

	t.Run("actions and local state", func(t *testing.T) {
		app := create(node.Create(tealtest.Build(t, contracts+"lifecycle.go", nil), user, ""))
		if v := app.Local(t, user.Address, "n"); v != nil {
			t.Fatal(v)
		}
		_, err := app.Call(user, "visit")
		var f *tealtest.Failure
		if err == nil || !errors.As(err, &f) || f.Message != "" || !strings.Contains(f.Source, "visits[me]") {
			t.Fatal(err)
		}
		join := must[transaction.AddMethodCallParams](t)(app.Params(user, "visit"))
		join.OnComplete = types.OptInOC
		if r, err := app.Send(join); err != nil || r.ReturnValue != uint64(1) {
			t.Fatal(r, err)
		}
		call(app.Call(user, "visit()uint64"))
		if v := app.Local(t, user.Address, "n"); v != uint64(2) {
			t.Fatal(v)
		}
		leave := must[transaction.AddMethodCallParams](t)(app.Params(user, ""))
		leave.OnComplete = types.CloseOutOC
		if _, err := app.Send(leave); err != nil || app.Local(t, user.Address, "n") != nil {
			t.Fatal(err)
		}
		if _, err := app.Call(user, "nothing"); err == nil || !strings.Contains(err.Error(), `0 methods "nothing"`) {
			t.Fatal(err)
		}
	})

	t.Run("boxes", func(t *testing.T) {
		app := create(node.Create(tealtest.Build(t, contracts+"boxes.go", nil), user, ""))
		node.Pay(t, app.Address(), 1_000_000)
		name := append([]byte("p:"), user.Address[:]...)
		set := must[transaction.AddMethodCallParams](t)(app.Params(user, "setPosition", user.Address, 42))
		set.BoxReferences = []types.AppBoxReference{{Name: name}}
		must[transaction.ABIMethodResult](t)(app.Send(set))
		box, err := node.Algod.GetApplicationBoxByName(app.ID, name).Do(context.Background())
		if err != nil || !bytes.Equal(box.Value, []byte{0, 0, 0, 0, 0, 0, 0, 42}) {
			t.Fatal(box, err)
		}
	})

	// The SDK takes and returns a fixed-point value as its scaled integer.
	t.Run("numbers", func(t *testing.T) {
		app := create(node.Create(tealtest.Build(t, contracts+"fixed.go", nil), user, ""))
		node.Pay(t, app.Address(), 1_000_000)
		send := func(method string, args ...any) any {
			t.Helper()
			p := must[transaction.AddMethodCallParams](t)(app.Params(user, method, args...))
			p.BoxReferences = []types.AppBoxReference{{Name: []byte("o\x01\x00\x00")}}
			return must[transaction.ABIMethodResult](t)(app.Send(p)).ReturnValue
		}
		send("list", 65536, 1<<40-2, 1_250_000, 1<<48-1, "note")
		if v := send("quote", 65536); !reflect.DeepEqual(v, []any{uint64(1_250_000), uint64(1<<40 - 2)}) {
			t.Fatal(v)
		}
		if v := send("lift", 65536, 5); v != uint64(1_250_005) {
			t.Fatal(v)
		}
		most, _ := new(big.Int).SetString("4722366482869645213695", 10)
		if v := send("add", []any{0, 1, most}, most, 1); fmt.Sprint(v) != "[0 4722366482869645213695 2361183241434822606847]" {
			t.Fatal(v)
		}
	})

	t.Run("groups and inner calls", func(t *testing.T) {
		c := tealtest.Build(t, contracts+"remote.go", nil)
		app, peer := create(node.Create(c, user, "")), create(node.Create(c, user, ""))
		ask := must[transaction.AddMethodCallParams](t)(app.Params(user, "askSum", peer.ID, 2, 3, 0))
		ask.ForeignApps, ask.SuggestedParams.Fee = []uint64{peer.ID}, 2000
		if r, err := app.Send(ask); err != nil || r.ReturnValue != uint64(5) {
			t.Fatal(r, err)
		}
		// The sum overflows in the called application.
		over := must[transaction.AddMethodCallParams](t)(app.Params(user, "askSum", peer.ID, uint64(1<<63), uint64(1<<63), 0))
		over.ForeignApps, over.SuggestedParams.Fee = ask.ForeignApps, 2000
		_, err := app.Send(over)
		refused(t, err, peer.ID, "remote.go", "a + b", "")

		// Two calls in one group of the SDK.
		var group transaction.AtomicTransactionComposer
		for _, text := range []string{"one", "two"} {
			p := must[transaction.AddMethodCallParams](t)(app.Params(user, "note", text))
			if err := tealtest.Add(&group, p); err != nil {
				t.Fatal(err)
			}
		}
		done, err := group.Execute(node.Algod, context.Background(), 4)
		if err != nil || len(done.TxIDs) != 2 || string(done.MethodResults[1].TransactionInfo.Logs[0]) != "two" {
			t.Fatal(done, err)
		}
	})

	// Another file has the failing line. Its name does not depend on where the
	// test runs.
	t.Run("shared packages", func(t *testing.T) {
		c := tealtest.Build(t, contracts+"vault.go", nil)
		_, err := node.Create(c, user, "create", 10_001)
		refused(t, err, 0, "vault.go", "bps <= fees.Whole", "rate")
		app := create(node.Create(c, user, "create", 250))
		if v := call(app.Call(user, "quote", 1001)); !reflect.DeepEqual(v, []any{uint64(975), uint64(26)}) {
			t.Fatal(v)
		}
		_, err = app.Call(node.Faucet, "transfer_ownership", node.Faucet.Address)
		refused(t, err, app.ID, "m1/testdata/shared/owner/owner.go", "txn.Sender == Current", "only the owner")
		var f *tealtest.Failure
		if !errors.As(err, &f) || f.Line != 13 {
			t.Fatal(f)
		}
	})

	t.Run("factory", func(t *testing.T) {
		factory := create(node.Create(tealtest.Build(t, contracts+"factory.go", nil), user, ""))
		node.Pay(t, factory.Address(), 1_000_000)
		open := must[transaction.AddMethodCallParams](t)(factory.Params(user, "open", 21, true, 0))
		open.SuggestedParams.Fee = 2000
		made := must[transaction.ABIMethodResult](t)(factory.Send(open)).ReturnValue.([]any)
		if made[1] != uint64(42) {
			t.Fatal(made)
		}
		child := node.Attach(tealtest.Build(t, contracts+"embedded/counter.go", map[string]string{"STEP": "2", "LABEL": `"double"`}), made[0].(uint64))
		if info, err := node.Algod.GetApplicationByID(child.ID).Do(context.Background()); err != nil || !bytes.Equal(info.Params.ApprovalProgram, child.Files["approval.bin"]) {
			t.Fatal("another program", err)
		}
		if v := child.Global(t, "total"); v != uint64(21) {
			t.Fatal(v)
		}
		_, err := child.Call(user, "add", 1)
		refused(t, err, child.ID, "m1/testdata/shared/owner/owner.go", "txn.Sender == Current", "only the owner")
		// The same through the factory.
		open.MethodArgs = []any{1001, true, 0}
		_, err = factory.Send(open)
		if err == nil || !strings.Contains(err.Error(), "inner tx") {
			t.Fatal(err)
		}
	})

	t.Run("templates", func(t *testing.T) {
		c := tealtest.Build(t, contracts+"templates/tariff.go", map[string]string{
			"FEE": "5", "ROUNDS": "3", "OPEN": "false", "KEY": `"low"`, "CAP": "1", "TIER": "9"})
		app := create(node.Create(c, user, ""))
		if v := call(app.Call(user, "limits")); !reflect.DeepEqual(v, []any{big.NewInt(1), uint8(9)}) {
			t.Fatalf("%#v", v)
		}
		_, err := app.Call(user, "settle", 5)
		refused(t, err, app.ID, "templates/tariff.go", "Assert(open", "closed")
	})

	t.Run("signature program", func(t *testing.T) {
		c := tealtest.Build(t, contracts+"timestamp.go", nil)
		if _, err := node.Create(c, user, ""); err == nil || !strings.Contains(err.Error(), "not an application") {
			t.Fatal(err)
		}
		if _, err := crypto.MakeLogicSigAccountEscrowChecked(c.Files["program.bin"], nil); err != nil {
			t.Fatal(err)
		}
	})
}

// A program for AVM 13 runs under the consensus rules of today, one for AVM 14
// does not.
func TestAVM13(t *testing.T) {
	node := tealtest.StartAVM(t, 13)
	user := node.Account(t, 100_000_000)
	const file = examples + "stations.go"
	c := tealtest.BuildWith(t, file, compiler.Options{AVM: 13})
	app := must[*tealtest.App](t)(node.Create(c, user, "open", 10))
	_, err := app.Call(node.Faucet, "add_station", 7, user.Address)
	refused(t, err, app.ID, file, "txn.Sender == keeper", "only the keeper")
	must[any](t)(app.Call(user, "add_station", 7, user.Address))
	if _, err := node.Create(tealtest.Build(t, file, nil), user, "open", 10); err == nil || !strings.Contains(err.Error(), "version 14") {
		t.Fatal(err)
	}
}

// What a node answers when an error logs its code: the program counter leads
// to the same text as without a log, and the answer carries the log.
func TestLoggedErrors(t *testing.T) {
	for _, avm := range []int{13, 14} {
		t.Run(fmt.Sprint(avm), func(t *testing.T) {
			node := tealtest.StartAVM(t, avm)
			user := node.Account(t, 100_000_000)
			c := tealtest.BuildWith(t, contracts+"logged.go", compiler.Options{AVM: avm})
			create := must[*tealtest.App](t)
			peer, app := create(node.Create(c, user, "")), create(node.Create(c, user, ""))
			// answered reads the logs of the failed call from the answer of the node,
			// for an inner call those of the innermost one.
			answered := func(err error, want ...string) {
				t.Helper()
				type attributes struct {
					PC     int `json:"pc"`
					States []struct {
						Logs [][]byte `json:"logs"`
					} `json:"eval-states"`
					Inner *attributes `json:"inner-attrs"`
				}
				var answer struct{ Data *attributes }
				status, body, _ := strings.Cut(errors.Unwrap(err).Error(), ": ")
				if e := json.Unmarshal([]byte(body), &answer); e != nil || answer.Data == nil || status != "HTTP 400" {
					t.Fatal(e, err)
				}
				at := answer.Data
				for at.Inner != nil {
					at = at.Inner
				}
				var f *tealtest.Failure
				if !errors.As(err, &f) || f.PC != at.PC || len(at.States) != 1 || fmt.Sprintf("%q", at.States[0].Logs) != fmt.Sprintf("%q", want) {
					t.Errorf("want logs %q: %v", want, err)
				}
			}
			_, err := app.Call(user, "take", uint64(0), true)
			refused(t, err, app.ID, "logged.go", "Assert(amount > 0, ErrZero)", "the amount is zero")
			answered(err, "ERR:Zero")
			// The log of a program does not tell which of the places it was.
			var f *tealtest.Failure
			if !errors.As(err, &f) || len(f.Places) != 3 || f.Places[0] != (tealtest.Place{File: f.File, Line: f.Line, Source: f.Source}) ||
				f.Places[1].Source != "Assert(n > 0, ErrZero)" || f.Places[2].Source != "Assert(total >= least, ErrZero)" ||
				!strings.Contains(err.Error(), fmt.Sprintf("logged.go:%d or %slogged.go:%d or", f.Line, contracts, f.Places[1].Line)) {
				t.Errorf("%+v", f)
			}
			_, err = app.Call(user, "take", uint64(101), true)
			refused(t, err, app.ID, "logged.go", "Assert(amount <= 100, ErrLimit)", "more than a call can take")
			answered(err, "taken", "ERR:Limit:at most 100")
			_, err = app.Call(user, "take", uint64(77), true)
			refused(t, err, app.ID, "logged.go", "Assert(amount != 77, ErrSilent)", "without a log")
			answered(err, "taken")
			if errors.As(err, &f); f.Places != nil {
				t.Errorf("%+v", f)
			}
			// Places in the contract come before those in a package.
			_, err = app.Call(user, "take", uint64(5), false)
			refused(t, err, app.ID, "logged.go", "panic(gate.ErrShut)", "the gate is shut")
			if errors.As(err, &f); len(f.Places) != 2 || f.Places[1].File != "m1/testdata/shared/gate/gate.go" || f.Places[1].Source != "Assert(open, ErrShut)" {
				t.Errorf("%+v", f)
			}
			answered(err, "ERR:Shut")
			if v := app.Global(t, "t"); v != uint64(0) {
				t.Error("the state changed:", v)
			}

			relay := must[transaction.AddMethodCallParams](t)(app.Params(user, "relay", peer.ID, uint64(5), true))
			relay.SuggestedParams.Fee, relay.ForeignApps = 2000, []uint64{peer.ID}
			_, err = app.Send(relay)
			refused(t, err, peer.ID, "logged.go", "panic(ErrOdd)", "an odd amount")
			answered(err, "taken", "ERR:Odd_1")

			// A simulation returns the logs of the failed call in its result.
			var group transaction.AtomicTransactionComposer
			if err := tealtest.Add(&group, must[transaction.AddMethodCallParams](t)(app.Params(user, "kind", uint64(1)))); err != nil {
				t.Fatal(err)
			}
			sim, err := group.Simulate(context.Background(), node.Algod, models.SimulateRequest{})
			if err != nil {
				t.Fatal(err)
			}
			result := sim.SimulateResponse.TxnGroups[0]
			if got := result.TxnResults[0].TxnResult.Logs; fmt.Sprintf("%q", got) != `["ERR:Late"]` || !strings.Contains(result.FailureMessage, "err opcode executed") {
				t.Errorf("simulated: %q, %s", got, result.FailureMessage)
			}
		})
	}
}
