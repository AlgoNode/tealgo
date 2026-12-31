//go:build goavm_m0

package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	tx "github.com/algorand/go-algorand/data/transactions"
	"github.com/algorand/go-algorand/protocol"
)

// Neither the optimizer nor the program version may change what any test above
// observes. M1_OTHER is plain for the records of the same tests on programs
// without the optimizer, and v13 for AVM 13 under consensus v43.
func TestOtherRecords(t *testing.T) {
	other := os.Getenv("M1_OTHER")
	dir := os.Getenv("M0_OUT") + "-" + other
	files, e := filepath.Glob(filepath.Join(dir, "*.json"))
	check(t, e)
	// These tests read their own programs, log the budget that is left, buy some
	// or keep applications with programs of the same build. The model of the factory
	// compares those with their own builds.
	skip := []string{"TestM1LedgerFields.json", "TestM1TransactionInputs.json", "TestM1Budget.json", "TestM1BudgetFees.json", "TestM1BudgetLimits.json", "TestM1Factory.json", "TestM1LongestJoin.json"}
	// These put both programs, their addresses or new random keys into each group
	// or the ledger.
	fresh := []string{"M1-argkinds.json", "M1-escrow.json", "M1-quantum.json", "M1-swap.json", "M1-work.json", "TestM1InnerDepth.json", "TestM1Literals.json", "TestM1Logged.json", "TestM1RSA.json", "TestM1ECDSA.json", "TestM1Ed25519.json", "TestM1CreatedInGroup.json", "TestM1ForeignState.json", "TestM1RemoteLife.json", "TestM1RemoteAnswers.json", "TestM1RemoteCalls.json", "TestM1RemoteGroup.json", "TestM1Usage.json", "TestM1Widths.json", "TestM1Fixed.json", "M1-puya-fixed.json"}
	if other == "v13" {
		fresh = append(fresh, "TestM1InnerApps.json", "TestM1InnerCalls.json")
	}
	groups, plain, small := 0, 0, 0
	for _, file := range files {
		if slices.Contains(skip, filepath.Base(file)) {
			continue
		}
		var pair [2][]record
		for i, dir := range []string{dir, os.Getenv("M0_OUT")} {
			data, e := os.ReadFile(filepath.Join(dir, filepath.Base(file)))
			check(t, e)
			// Comparisons with an original program save two runs.
			var runs []run
			if json.Unmarshal(data, &runs) == nil && len(runs) > 0 && runs[0].Arm != "" {
				pair[i] = runs[1].Steps
				continue
			}
			check(t, json.Unmarshal(data, &pair[i]))
		}
		a, b := pair[0], pair[1]
		if other == "v13" { // consensus v43 has no such rule
			b = slices.DeleteFunc(b, func(r record) bool { return strings.HasSuffix(r.Name, " was not accessed") })
		}
		if len(a) != len(b) || len(a) == 0 {
			t.Fatalf("%s: %d and %d groups", file, len(a), len(b))
		}
		for i := range a {
			groups, plain, small = groups+1, plain+a[i].Cost, small+b[i].Cost
			// Helper programs that a contract creates begin with the version. A contract
			// that it embeds is another program in each build.
			embeds := filepath.Base(file) == "TestM1Literals.json"
			if other == "v13" || embeds {
				for _, r := range []*record{&a[i], &b[i]} {
					for j, data := range r.Result.Effects {
						var effect tx.ApplyData
						check(t, protocol.Decode(data, &effect))
						unversioned(effect.EvalDelta.InnerTxns, embeds)
						r.Result.Effects[j] = protocol.Encode(&effect)
					}
				}
			}
			if slices.Contains(fresh, filepath.Base(file)) {
				for _, r := range []*record{&a[i], &b[i]} {
					r.Inputs, r.Result.Before, r.Result.After = nil, "", ""
				}
			}
			// Too long an operand stops AVM 13 itself, before the check that stops AVM 14.
			if other == "v13" && filepath.Base(file) == "TestM1Late.json" && a[i].Result.Outcome == "trap" && b[i].Result.Outcome == "trap" {
				a[i].Result.Site, b[i].Result.Site = "", ""
			}
			if a[i].Name != b[i].Name || !reflect.DeepEqual(a[i].Inputs, b[i].Inputs) || !reflect.DeepEqual(a[i].Result, b[i].Result) {
				t.Errorf("%s %s: %+v as %s, %+v by default", filepath.Base(file), a[i].Name, a[i].Result, other, b[i].Result)
			}
		}
	}
	if len(files) < 25 {
		t.Fatal("records are missing:", len(files))
	}
	what := map[string]string{"plain": "without the optimizer and %d with it", "v13": "under AVM 13 and %d under AVM 14"}[other]
	t.Logf("%d groups behave the same, total cost %d "+what, groups, plain, small)
}

// unversioned clears the version of each program, or the whole program.
func unversioned(inners []tx.SignedTxnWithAD, whole bool) {
	for i := range inners {
		for _, program := range [][]byte{inners[i].Txn.ApprovalProgram, inners[i].Txn.ClearStateProgram} {
			if len(program) > 0 {
				program[0] = 0
			}
		}
		if whole {
			inners[i].Txn.ApprovalProgram, inners[i].Txn.ClearStateProgram = nil, nil
		}
		unversioned(inners[i].EvalDelta.InnerTxns, whole)
	}
}
