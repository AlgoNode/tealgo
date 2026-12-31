package devnode

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/algod"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// Least is the version that the least node for AVM 14 tells, and commit the one
// of go-algorand that node.sh gets.
const (
	Least  = "5.2.0"
	commit = "ea4fb39a"
)

// hashes are instructions that became cheaper with the prices of AVM 14. The
// program runs each on an empty value:
//
//	#pragma version 14
//	pushbytes ""; sha256; pop    and so on
//	pushint 1
var (
	hashes  = []string{"sha256", "keccak256", "sha512_256", "sha512", "sha3_256"}
	program = []byte("\x0e\x80\x00\x01\x48\x80\x00\x02\x48\x80\x00\x03\x48\x80\x00\x87\x48\x80\x00\x98\x48\x81\x01")
)

// others is what the program costs without its hashes.
const others = 11

// TooOld is a node on which a program for AVM 14 costs more than the compiler
// says, or does not run. So a test there fails for no fault of the contract.
type TooOld struct {
	Version string // of the node, as it tells
	Reason  string
}

func (e *TooOld) Error() string {
	return fmt.Sprintf("algod %s, which is too old for AVM 14: %s. The least version is %s with the prices of go-algorand %s", e.Version, e.Reason, Least, commit)
}

// Check returns a *TooOld if a node with the rules for AVM 14 has not the prices
// that the compiler works with. It lets the node simulate a small program and
// looks at the cost. The version alone does not tell, since a build between two
// releases has the number of the next one. Nothing is sent. The sender needs
// funds.
func Check(c context.Context, client *algod.Client, sender types.Address) error {
	want := uint64(0)
	for _, name := range hashes {
		price, err := avm.V14.Ops[name].Cost(nil, []avm.Size{{Known: true}})
		if err != nil {
			return err
		}
		want += uint64(price)
	}
	params, err := client.SuggestedParams().Do(c)
	if err != nil {
		return err
	}
	tx, err := transaction.MakeApplicationCreateTx(false, program, []byte("\x0e\x81\x01"), types.StateSchema{}, types.StateSchema{},
		nil, nil, nil, nil, params, sender, nil, types.Digest{}, [32]byte{}, types.Address{})
	if err != nil {
		return err
	}
	answer, err := client.SimulateTransaction(models.SimulateRequest{AllowEmptySignatures: true,
		TxnGroups: []models.SimulateRequestTransactionGroup{{Txns: []types.SignedTxn{{Txn: tx}}}}}).Do(c)
	reason := ""
	switch {
	case err != nil:
		return fmt.Errorf("cannot tell if the node is too old for AVM 14: %w", err)
	case len(answer.TxnGroups) != 1:
		return fmt.Errorf("cannot tell if the node is too old for AVM 14: it simulated %d groups", len(answer.TxnGroups))
	case answer.TxnGroups[0].FailureMessage != "":
		reason = "a small program for it fails with " + answer.TxnGroups[0].FailureMessage
	case answer.TxnGroups[0].AppBudgetConsumed > want+others:
		reason = fmt.Sprintf("five hashes cost %d units there, not %d", answer.TxnGroups[0].AppBudgetConsumed-others, want)
	default:
		return nil
	}
	version := "of an unknown version"
	if v, err := client.Versions().Do(c); err == nil {
		version = fmt.Sprintf("%d.%d.%d", v.Build.Major, v.Build.Minor, v.Build.BuildNumber)
	}
	return &TooOld{version, reason}
}

// Richest returns the account that got the most when a private network was
// made, a sender for Check.
func Richest(c context.Context, client *algod.Client) (best types.Address, err error) {
	genesis, err := client.GetGenesis().Do(c)
	if err != nil {
		return best, err
	}
	most := -1.0
	for _, a := range genesis.Alloc {
		if a.State == nil || slices.Contains([]string{genesis.Rwd, genesis.Fees}, a.Addr) {
			continue
		}
		if algo, _ := (*a.State)["algo"].(float64); algo > most {
			if best, err = types.DecodeAddress(a.Addr); err != nil {
				return best, err
			}
			most = algo
		}
	}
	if most < 0 {
		return best, fmt.Errorf("the genesis of the network gives nobody funds")
	}
	return best, nil
}

// Script is the call that gets the right node and names it for the tests.
func Script() string {
	if _, file, _, ok := runtime.Caller(0); ok {
		if script := filepath.Join(filepath.Dir(file), "..", "node.sh"); filepath.IsAbs(script) {
			if _, err := os.Stat(script); err == nil {
				return fmt.Sprintf(`eval "$(bash '%s')"`, script)
			}
		}
	}
	return `eval "$(tealtest/node.sh)" in a clone of TealGo`
}
