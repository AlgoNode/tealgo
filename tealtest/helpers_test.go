package tealtest_test

import (
	"encoding/binary"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// TestEntry calls methods in ways that the SDK does not allow. The failure must
// name the method and the argument, not the package clause.
func TestEntry(t *testing.T) {
	for _, version := range []int{13, 14} {
		node := tealtest.StartAVM(t, version)
		user := node.Account(t, 100_000_000)
		build := func(path string) *tealtest.Contract {
			return tealtest.BuildWith(t, path, compiler.Options{AVM: version})
		}
		const savings, exchange = "../starter/testdata/savings.go", examples + "exchange.go"
		app := must[*tealtest.App](t)(node.Create(build(savings), user, "create"))
		market := must[*tealtest.App](t)(node.Create(build(exchange), user, "create", 30))
		coin := node.Asset(t, user, 1000)
		pay := node.Payment(t, user, app.Address(), 200_000)
		move := node.Transfer(t, user, user.Address, coin, 0)

		// call sends the raw arguments of a method behind other transactions.
		call := func(a *tealtest.App, method string, action types.OnCompletion, before []transaction.TransactionWithSigner, args ...[]byte) *tealtest.Failure {
			t.Helper()
			full := must[transaction.AddMethodCallParams](t)(a.Params(user, method))
			all := []any{full.Method.GetSelector()}
			for _, b := range args {
				all = append(all, b)
			}
			p := must[transaction.AddMethodCallParams](t)(a.Params(user, "", all...))
			p.OnComplete = action
			if action == types.UpdateApplicationOC {
				p.ApprovalProgram, p.ClearProgram = a.Files["approval.bin"], a.Files["clear.bin"]
			}
			var group transaction.AtomicTransactionComposer
			for _, tx := range before {
				tx.Txn.Group = types.Digest{}
				if err := group.AddTransaction(tx); err != nil {
					t.Fatal(err)
				}
			}
			if err := tealtest.Add(&group, p); err != nil {
				t.Fatal(err)
			}
			_, err := group.Execute(node.Algod, t.Context(), 4)
			var f *tealtest.Failure
			if err == nil || !errors.As(node.Explain(err), &f) {
				t.Fatal(method, err)
			}
			return f
		}
		group := func(txs ...transaction.TransactionWithSigner) []transaction.TransactionWithSigner { return txs }
		number := binary.BigEndian.AppendUint64(nil, 0)
		for _, c := range []struct {
			got          *tealtest.Failure
			source, want string
		}{
			{call(app, "deposit", 0, nil), "payment pay", "deposit: the group has no pay transaction for the argument payment"},
			{call(app, "deposit", 0, group(move)), "payment pay", "deposit: the group has no pay transaction for the argument payment"},
			{call(app, "deposit", types.UpdateApplicationOC, group(pay)), "package savings", "no method takes this call"},
			{call(app, "deposit", 0, group(pay), number), "package savings", "no method takes this call"},
			{call(app, "pause", 0, nil, []byte{1}), "until uint64", "pause: the argument until is not the encoding of a value of type uint64"},
			{call(app, "withdraw", 0, nil, []byte{1}), "amount uint64", "withdraw: the argument amount is not the encoding of a value of type uint64"},
			{call(market, "join", 0, group(move), number), "first, second axfer", "join: the group has no axfer transaction for the argument first."},
		} {
			text := must[[]byte](t)(os.ReadFile(c.got.File))
			if line := strings.Split(string(text), "\n")[c.got.Line-1]; c.got.Source != c.source || !strings.Contains(line, c.source) || !strings.HasPrefix(c.got.Message, c.want) {
				t.Errorf("AVM %d, want %s: line %d, %q: %v", version, c.want, c.got.Line, c.got.Source, c.got)
			}
		}
	}
}

func TestHelpers(t *testing.T) {
	node := tealtest.Start(t)
	at := node.Now(t) + 1
	if at == 1 {
		at = 5_000_000_000
	}
	node.Until(t, at)
	a, b := node.Account(t, 1_000_000), crypto.GenerateAccount()
	if got := node.Now(t); got != at {
		t.Errorf("the clock moved from %d to %d", at, got)
	}
	coin := node.Asset(t, a, 50)
	node.Execute(t, node.Payment(t, a, b.Address, 300_000), node.Transfer(t, b, b.Address, coin, 0), node.Transfer(t, a, b.Address, coin, 20))
	if x, y, z := node.Units(t, a.Address, coin), node.Units(t, b.Address, coin), node.Units(t, a.Address, coin+1); x != 30 || y != 20 || z != 0 {
		t.Error(x, y, z)
	}
	if got := node.Balance(t, b.Address); got != 299_000 {
		t.Error(got)
	}
}

// TestNodeScript keeps the script at the node that all other tests use.
func TestNodeScript(t *testing.T) {
	script, pin := string(must[[]byte](t)(os.ReadFile("node.sh"))), string(must[[]byte](t)(os.ReadFile("../m1/node.tsv")))
	lines := strings.Split(strings.TrimSpace(pin), "\n")
	if commit := strings.Split(lines[len(lines)-1], "\t")[1]; !strings.Contains(script, "\ncommit="+commit+"\n") {
		t.Error("node.sh gets another node than", commit)
	}
}
