package tealtest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/AlgoNode/tealgo/tealtest/devnode"
	"github.com/algorand/go-algorand-sdk/v2/client/kmd"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/algod"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// localnet joins the network that TEALGO_LOCALNET names by the address of its
// algod, such as http://localhost:4001. As in AlgoKit LocalNet, KMD has the
// next port and both have the token of 64 letters a. Without the variable, or
// if the network has other consensus rules, it returns nil.
//
// All tests share the network. Each has a faucet of its own, filled from the
// richest account of the network and emptied into it at the end. What a test
// creates stays. Once a test called Until, the clock of the network stands still
// for the others too, until the node starts again.
func localnet(t testing.TB, protocol string) *Node {
	t.Helper()
	address := os.Getenv("TEALGO_LOCALNET")
	if address == "" {
		return nil
	}
	n := &Node{URL: strings.TrimSuffix(address, "/"), Token: strings.Repeat("a", 64), Faucet: crypto.GenerateAccount()}
	background := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("TEALGO_LOCALNET=%s: %v", address, err)
		}
	}
	var err error
	n.Algod, err = algod.MakeClient(n.URL, n.Token)
	must(err)
	genesis, err := n.Algod.GetGenesis().Do(background)
	must(err)
	if !genesis.Devmode {
		t.Fatalf("TEALGO_LOCALNET=%s: the network must make a block for each group, as in developer mode", address)
	}
	if genesis.Proto != protocol {
		t.Logf("TEALGO_LOCALNET=%s runs consensus %s. This test needs %s and a node of its own", address, genesis.Proto, protocol)
		return nil
	}
	if protocol == devnode.Protocol(14) {
		sender, err := devnode.Richest(background, n.Algod)
		must(err)
		fits(t, n.Algod, sender, "TEALGO_LOCALNET="+address, "stop that network and run tealgokit localnet start, or unset TEALGO_LOCALNET for a node of the test")
	}
	// A test before this one can have left a step between blocks. There is no
	// call to take it away, only one to make it zero.
	if step, err := n.Algod.GetBlockTimeStampOffset().Do(background); err == nil && step.Offset != 0 {
		_, err = n.Algod.SetBlockTimeStampOffset(0).Do(background)
		must(err)
	}
	bank, err := bank()
	must(err)

	faucet := n.Faucet.Address
	(&Node{Algod: n.Algod, Faucet: bank}).Pay(t, faucet, 1_000_000*1_000_000)
	t.Cleanup(func() {
		sp, err := n.params()
		if err == nil {
			tx, failed := transaction.MakePaymentTxn(faucet.String(), bank.Address.String(), 0, n.note(), bank.Address.String(), sp)
			if err = failed; err == nil {
				_, signed, failed := crypto.SignTransaction(n.Faucet.PrivateKey, tx)
				if err = failed; err == nil {
					_, err = n.Algod.SendRawTransaction(signed).Do(background)
				}
			}
		}
		if err != nil {
			t.Logf("the faucet of the test keeps its funds: %v", err)
		}
	})
	return n
}

// bank is the account with the most funds in the wallets of the network that
// have no password. KMD takes most of a second for it, so a test program asks
// once.
var bank = sync.OnceValues(func() (best crypto.Account, err error) {
	at, err := url.Parse(os.Getenv("TEALGO_LOCALNET"))
	if err != nil {
		return best, err
	}
	token := strings.Repeat("a", 64)
	node, err := algod.MakeClient(strings.TrimSuffix(at.String(), "/"), token)
	if err != nil {
		return best, err
	}
	port, err := strconv.Atoi(at.Port())
	if err != nil {
		return best, fmt.Errorf("the address needs a port: %w", err)
	}
	client, err := kmd.MakeClient(fmt.Sprintf("%s://%s:%d", at.Scheme, at.Hostname(), port+1), token)
	if err != nil {
		return best, err
	}
	wallets, err := client.ListWallets()
	if err != nil {
		return best, fmt.Errorf("no answer of KMD: %w", err)
	}
	most, handle := uint64(0), ""
	for _, w := range wallets.Wallets {
		open, err := client.InitWalletHandle(w.ID, "")
		if err != nil {
			continue // it has a password
		}
		keys, err := client.ListKeys(open.WalletHandleToken)
		if err != nil {
			return best, err
		}
		for _, address := range keys.Addresses {
			info, err := node.AccountInformation(address).Do(context.Background())
			if err != nil {
				return best, err
			}
			if info.Amount > most {
				most, handle = info.Amount, open.WalletHandleToken
				best.Address, err = types.DecodeAddress(address)
				if err != nil {
					return best, err
				}
			}
		}
	}
	if most == 0 {
		return best, fmt.Errorf("KMD has no account with funds")
	}
	key, err := client.ExportKey(handle, "", best.Address.String())
	if err != nil {
		return best, err
	}
	return crypto.AccountFromPrivateKey(key.PrivateKey)
})
