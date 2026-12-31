package tealtest_test

import (
	"encoding/binary"
	"fmt"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/fill"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// One build makes an account for each customer on the network. Each pays only
// with its own program, and the node takes no program without its value.
func TestFilledPrograms(t *testing.T) {
	for _, version := range []int{13, 14} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			node := tealtest.StartAVM(t, version)
			sponsor, treasury := node.Account(t, 10_000_000), node.Account(t, 1_000_000).Address
			c := tealtest.BuildWith(t, "testdata/deposit.go", compiler.Options{AVM: version, Templates: map[string]string{"TREASURY": treasury.String()}})
			u := must[*fill.Unfilled](t)(fill.Open(c.Files["manifest.json"], c.Files["program.unfilled"]))
			type account struct {
				program []byte
				address types.Address
				note    []byte
			}
			var all []account
			for _, customer := range []uint64{4711, 4712} {
				f := must[*fill.Filled](t)(u.Fill(map[string]string{"CUSTOMER": fmt.Sprint(customer)}))
				a := account{f.Program, must[types.Address](t)(types.DecodeAddress(f.Address)), binary.BigEndian.AppendUint64(nil, customer)}
				if crypto.LogicSigAddress(types.LogicSig{Logic: f.Program}) != a.address {
					t.Fatal(f.Address, "is not the address of the program")
				}
				if got := must[map[string]string](t)(u.Values(f.Program)); got["CUSTOMER"] != fmt.Sprint(customer) {
					t.Fatal(got)
				}
				node.Pay(t, a.address, 1_000_000)
				all = append(all, a)
			}
			if all[0].address == all[1].address {
				t.Fatal("two customers have one address")
			}
			send := func(from types.Address, program, note []byte) error {
				var group transaction.AtomicTransactionComposer
				paid := node.Payment(t, sponsor, sponsor.Address, 0)
				paid.Txn.Fee = 2000
				tx := node.Payment(t, sponsor, treasury, 1000)
				tx.Txn.Sender, tx.Txn.Fee, tx.Txn.Note = from, 0, note
				// No check of a client may stand in front of the node.
				tx.Signer = lsigSigner{program}
				if err := group.AddTransaction(paid); err != nil {
					t.Fatal(err)
				}
				if err := group.AddTransaction(tx); err != nil {
					t.Fatal(err)
				}
				_, err := group.Execute(node.Algod, t.Context(), 4)
				return err
			}
			before := node.Balance(t, treasury)
			for i, a := range all {
				if err := send(a.address, a.program, a.note); err != nil {
					t.Fatal(i, err)
				}
				other := all[1-i]
				if err := send(a.address, other.program, a.note); err == nil {
					t.Error("the program of another customer pays")
				}
				if err := send(a.address, a.program, other.note); err == nil || !strings.Contains(err.Error(), "rejected by logic") {
					t.Error("the note of another customer:", err)
				}
			}
			if paid := node.Balance(t, treasury) - before; paid != 2000 {
				t.Error("paid", paid)
			}
			// Somebody took the unfilled program for a finished one.
			unfilled := c.Files["program.unfilled"]
			by := crypto.LogicSigAddress(types.LogicSig{Logic: unfilled})
			node.Pay(t, by, 1_000_000)
			if err := send(by, unfilled, make([]byte, 8)); err == nil || !strings.Contains(err.Error(), "LogicSig.Logic version too new") {
				t.Error("an unfilled program:", err)
			}
		})
	}
}

// TestGuideFill is the example for one account per customer in signatures.md.
func TestGuideFill(t *testing.T) {
	files := tealtest.Build(t, "testdata/deposit.go", map[string]string{"TREASURY": types.Address{1}.String()}).Files
	p, err := fill.Open(files["manifest.json"], files["program.unfilled"])
	if err != nil {
		t.Fatal(err)
	}
	one, err := p.Fill(map[string]string{"CUSTOMER": "4711"})
	if err != nil {
		t.Fatal(err)
	}
	// one.Program signs for the account one.Address.
	if of := crypto.LogicSigAddress(types.LogicSig{Logic: one.Program}).String(); of != one.Address {
		t.Error(one.Address, of)
	}
}

// lsigSigner signs with a program alone.
type lsigSigner struct{ program []byte }

func (s lsigSigner) SignTransactions(group []types.Transaction, at []int) (out [][]byte, err error) {
	for _, i := range at {
		_, signed, err := crypto.SignLogicSigTransaction(types.LogicSig{Logic: s.program}, group[i])
		if err != nil {
			return nil, err
		}
		out = append(out, signed)
	}
	return out, nil
}

func (s lsigSigner) Equals(transaction.TransactionSigner) bool { return false }
