// Package tealtest runs Go tests of TealGo contracts on a private Algorand
// node. The official Go SDK does the ABI encoding, signing and sending. This
// package builds the contract, starts the node and explains failures.
package tealtest

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sync"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/tealtest/devnode"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/algod"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// Node is a node in developer mode: it makes a block for every group at once.
// Start makes one. For another node fill in Algod and a Faucet with funds.
type Node struct {
	Algod  *algod.Client
	Faucet crypto.Account

	// URL and Token let other programs use a node that Start made.
	URL, Token string

	mu    sync.Mutex
	apps  map[uint64]*Contract // created here or attached, to explain their failures
	notes uint64
}

// Start runs a private network with a single node until the test ends. The
// environment variable TEALGO_ALGOD names the algod program, else the one that
// node.sh got runs, else the one on the path. If there is none, or the one on
// the path is too old for AVM 14, Start calls node.sh, which downloads about 200
// MB once. TEALGO_DOWNLOAD=off forbids that. The test stops without a right node.
func Start(t testing.TB) *Node {
	t.Helper()
	return StartAVM(t, avm.V14.Version)
}

// StartAVM is Start with the consensus rules for a program version. 13 stands
// for consensus v43, under which programs for AVM 14 do not run. An older node
// will do for them.
func StartAVM(t testing.TB, version int) *Node {
	t.Helper()
	protocol := devnode.Protocol(version)
	if protocol == "" {
		t.Fatalf("no consensus rules for AVM %d", version)
	}
	if n := localnet(t, protocol); n != nil {
		return n
	}
	own := os.Getenv("TEALGO_ALGOD") == ""
	program, err := devnode.Find()
	if err != nil && own {
		program, err = fetch()
	}
	if err != nil {
		t.Fatalf("no node to test on: tealtest/node.sh of the TealGo repository gets one, or TEALGO_ALGOD names it. It must know AVM %d: %v", version, err)
	}
	var transport http.RoundTripper // nil is the default one
	if r := trace(t); r != nil {
		transport = r
	}
	start := func(program string) *devnode.Node {
		run, err := devnode.Run(program, t.TempDir(), version, transport)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(run.Stop)
		return run
	}
	run := start(program)
	if version >= 14 && own {
		old := (*devnode.TooOld)(nil)
		if errors.As(devnode.Check(context.Background(), run.Algod, run.Faucet.Address), &old) {
			// It is the release of the path, or one from before the pin moved.
			if right, err := fetch(); err != nil {
				t.Logf("no newer node: %v", err)
			} else {
				run.Stop()
				program = right
				run = start(program)
			}
		}
	}
	if version >= 14 {
		fits(t, run.Algod, run.Faucet.Address, program, devnode.Script())
	}
	return &Node{Algod: run.Algod, Faucet: run.Faucet, URL: run.URL, Token: run.Token}
}

// fits stops a test for AVM 14 on a node that is too old for it. The sender
// needs funds.
func fits(t testing.TB, client *algod.Client, sender types.Address, name, right string) {
	t.Helper()
	err := devnode.Check(context.Background(), client, sender)
	if old := (*devnode.TooOld)(nil); errors.As(err, &old) {
		t.Fatalf("%s is %v.\nGet the right one: %s\nTests with StartAVM(t, 13) can run on the old one.", name, old, right)
	} else if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

// Account makes an account that holds the given microAlgos.
func (n *Node) Account(t testing.TB, amount uint64) crypto.Account {
	t.Helper()
	a := crypto.GenerateAccount()
	n.Pay(t, a.Address, amount)
	return a
}

// Pay sends microAlgos from the faucet, for example to an application.
func (n *Node) Pay(t testing.TB, to types.Address, amount uint64) {
	t.Helper()
	sp, err := n.params()
	if err != nil {
		t.Fatal(err)
	}
	from := n.Faucet.Address.String()
	tx, err := transaction.MakePaymentTxn(from, to.String(), amount, n.note(), "", sp)
	if err != nil {
		t.Fatal(err)
	}
	var group transaction.AtomicTransactionComposer
	err = group.AddTransaction(transaction.TransactionWithSigner{Txn: tx, Signer: transaction.BasicAccountTransactionSigner{Account: n.Faucet}})
	if err == nil {
		_, err = group.Execute(n.Algod, context.Background(), 4)
	}
	if err != nil {
		t.Fatal(err)
	}
}
