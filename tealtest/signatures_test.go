package tealtest_test

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/fill"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// The two signature programs of examples/testdata. Every attack must fail at the
// check that is there against it. Then each check is taken out of a copy of the
// source, and exactly the attacks that need it must pass.

// signs is a node with a signature program on it.
type signs struct {
	t       *testing.T
	node    *tealtest.Node
	options compiler.Options
	keys    map[types.Address]crypto.Account
	signed  map[types.Address]crypto.LogicSigAccount // these senders sign with a program
	hash    []byte
	n       *int
}

func newSigns(t *testing.T, version int, templates map[string]string) signs {
	node := tealtest.StartAVM(t, version)
	sp := must[types.SuggestedParams](t)(node.Algod.SuggestedParams().Do(context.Background()))
	return signs{t, node, compiler.Options{AVM: version, Templates: templates}, map[types.Address]crypto.Account{}, map[types.Address]crypto.LogicSigAccount{}, sp.GenesisHash, new(int)}
}

func (s signs) account(amount uint64) types.Address {
	a := s.node.Account(s.t, amount)
	s.keys[a.Address] = a
	return a.Address
}

// tx is a transaction with the lowest fee that differs from all others.
func (s signs) tx(kind types.TxType, sender types.Address) types.Transaction {
	*s.n++
	now := types.Round(s.node.Round(s.t))
	tx := types.Transaction{Type: kind, Header: types.Header{Sender: sender, Fee: 1000, FirstValid: now, LastValid: now + 500}}
	tx.Note = strconv.AppendInt(nil, int64(*s.n), 10)
	return tx
}

func (s signs) pay(from, to types.Address, amount types.MicroAlgos) types.Transaction {
	tx := s.tx(types.PaymentTx, from)
	tx.Receiver, tx.Amount = to, amount
	return tx
}

func (s signs) move(from, to types.Address, id types.AssetIndex, amount uint64) types.Transaction {
	tx := s.tx(types.AssetTransferTx, from)
	tx.AssetReceiver, tx.XferAsset, tx.AssetAmount = to, id, amount
	return tx
}

// send signs a group and simulates it, or really sends it if keep is set.
func (s signs) send(keep bool, group ...types.Transaction) error {
	s.t.Helper()
	group = slices.Clone(group)
	for i := range group {
		copy(group[i].GenesisHash[:], s.hash)
	}
	if len(group) > 1 {
		id := must[types.Digest](s.t)(crypto.ComputeGroupID(group))
		for i := range group {
			group[i].Group = id
		}
	}
	var raw []byte
	var request models.SimulateRequestTransactionGroup
	for _, tx := range group {
		stx := types.SignedTxn{Txn: tx}
		if ls, ok := s.signed[tx.Sender]; ok {
			stx.Lsig = ls.Lsig
		} else {
			_, one, err := crypto.SignTransaction(s.keys[tx.Sender].PrivateKey, tx)
			if err == nil {
				err = msgpack.Decode(one, &stx)
			}
			if err != nil {
				s.t.Fatal(err)
			}
		}
		request.Txns = append(request.Txns, stx)
		raw = append(raw, msgpack.Encode(stx)...)
	}
	if keep {
		_, err := s.node.Algod.SendRawTransaction(raw).Do(context.Background())
		return err
	}
	r, err := s.node.Algod.SimulateTransaction(models.SimulateRequest{TxnGroups: []models.SimulateRequestTransactionGroup{request}}).Do(context.Background())
	if err == nil && r.TxnGroups[0].FailureMessage != "" {
		err = errors.New(r.TxnGroups[0].FailureMessage)
	}
	return err
}

func (s signs) must(group ...types.Transaction) {
	s.t.Helper()
	if err := s.send(true, group...); err != nil {
		s.t.Fatal(err)
	}
}

var failedAt = regexp.MustCompile(`rejected by logic.*pc=(\d+)`)

// reason is the text of the check that refused, "false" for a program that
// returned it, or the error of the ledger.
func reason(c *tealtest.Contract, err error) string {
	at := failedAt.FindStringSubmatch(err.Error())
	if at == nil {
		if strings.Contains(err.Error(), "rejected by logic") {
			return "false"
		}
		return err.Error()
	}
	var m struct {
		Instructions []struct {
			PC      [2]int
			Message string
		}
	}
	if json.Unmarshal(c.Files["program.map.json"], &m) != nil {
		return err.Error()
	}
	for _, in := range m.Instructions {
		if strconv.Itoa(in.PC[0]) == at[1] {
			return in.Message
		}
	}
	return err.Error()
}

// attack is a group that the program must refuse, with the text of the check that
// does it. A copy of the source has instead in place of check. It must take the
// group, so nothing else in the program stops it.
type attack struct {
	name, reason   string
	check, instead string
	group          []types.Transaction
}

// refuses wants every attack to fail at its own check.
func (s signs) refuses(c *tealtest.Contract, attacks []attack) {
	s.t.Helper()
	for _, a := range attacks {
		if err := s.send(false, a.group...); err == nil {
			s.t.Errorf("WRONG %s is accepted", a.name)
		} else if got := reason(c, err); got != a.reason {
			s.t.Errorf("WRONG %s is refused with %q, not %q", a.name, got, a.reason)
		}
	}
}

// copies takes out one check at a time. The function build makes the copy ready
// and gives the attacks on it. Those that need the check must pass, while all
// others still fail.
func (s signs) copies(attacks []attack, build func(a attack) []attack) {
	s.t.Helper()
	done := map[[2]string]bool{}
	for _, a := range attacks {
		copied := [2]string{a.check, a.instead}
		if done[copied] {
			continue
		}
		done[copied] = true
		for _, b := range build(a) {
			err := s.send(false, b.group...)
			if needs := b.check == a.check && b.instead == a.instead; needs && err != nil {
				s.t.Errorf("WRONG without %s, %s is still refused: %v", a.check, b.name, err)
			} else if !needs && err == nil {
				s.t.Errorf("WRONG without %s, %s is accepted", a.check, b.name)
			}
		}
	}
}

// changed builds the source with one text in place of another. The compiler would
// refuse most of these copies, so the directive has to allow the risks.
func (s signs) changed(file, old, text, allow string) *tealtest.Contract {
	s.t.Helper()
	source := string(must[[]byte](s.t)(os.ReadFile(file)))
	if old != "" {
		if strings.Count(source, old) != 1 {
			s.t.Fatalf("%q is not once in %s", old, file)
		}
		source = strings.Replace(source, old, text, 1)
		source = regexp.MustCompile(`(?m)^//tealgo:sign \w+$`).ReplaceAllString(source, "$0 "+allow)
	}
	path := filepath.Join(s.t.TempDir(), filepath.Base(file))
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		s.t.Fatal(err)
	}
	return tealtest.BuildWith(s.t, path, s.options)
}

// both runs a test on a private node for each AVM version.
func both(t *testing.T, use func(t *testing.T, version int)) {
	for _, version := range []int{13, 14} {
		t.Run(fmt.Sprint("AVM", version), func(t *testing.T) {
			t.Parallel()
			use(t, version)
		})
	}
}

func TestDepositAddress(t *testing.T) {
	const file = examples + "depositaddress.go"
	both(t, func(t *testing.T, version int) {
		s := newSigns(t, version, nil)
		owner, stranger, issuer := s.account(10_000_000), s.account(10_000_000), s.account(10_000_000)
		coin := func() types.AssetIndex {
			tx := s.tx(types.AssetConfigTx, issuer)
			tx.AssetParams = types.AssetParams{Total: 1_000_000, Manager: issuer, Clawback: issuer}
			copy(tx.GenesisHash[:], s.hash)
			s.must(tx)
			info, _, err := s.node.Algod.PendingTransactionInformation(crypto.TransactionIDString(tx)).Do(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			return types.AssetIndex(info.AssetIndex)
		}
		usdc, other := coin(), coin()
		s.must(s.move(owner, owner, usdc, 0))
		s.must(s.move(stranger, stranger, usdc, 0))
		s.must(s.move(issuer, stranger, usdc, 50))
		s.options.Templates = map[string]string{"USDC": fmt.Sprint(usdc), "RECEIVER": owner.String()}
		customer := func(n byte) []byte { return []byte{0, 0, 0, 0, 0, 0, 0, n} }

		// sponsor is the first transaction, which pays the fees of n members.
		sponsor := func(from types.Address, n int, note []byte) types.Transaction {
			tx := s.pay(from, from, 0)
			tx.Fee = types.MicroAlgos(1000 * n)
			if note != nil {
				tx.Note = note
			}
			return tx
		}
		free := func(tx types.Transaction, change func(*types.Transaction)) types.Transaction {
			tx.Fee = 0
			if change != nil {
				change(&tx)
			}
			return tx
		}
		// open is the account of a customer with some Algos, after its opt-in.
		open := func(c *tealtest.Contract, customer string) types.Address {
			u := must[*fill.Unfilled](t)(fill.Open(c.Files["manifest.json"], c.Files["program.unfilled"]))
			filled := must[*fill.Filled](t)(u.Fill(map[string]string{"CUSTOMER": customer}))
			ls := must[crypto.LogicSigAccount](t)(crypto.MakeLogicSigAccountEscrowChecked(filled.Program, nil))
			at := must[types.Address](t)(ls.Address())
			s.signed[at] = ls
			s.node.Pay(t, at, 1_000_000)
			s.must(sponsor(stranger, 2, nil), free(s.move(at, at, usdc, 0), nil))
			s.must(s.move(issuer, at, usdc, 100))
			return at
		}

		c := s.changed(file, "", "", "")
		at := open(c, "7")

		attacks := func(at types.Address) []attack {
			const sponsored = "lsig.SponsoredNoRekey()"
			toOwner := func(change func(*types.Transaction)) types.Transaction {
				return free(s.move(at, owner, usdc, 5), change)
			}
			drained := free(s.move(at, owner, usdc, 0), func(tx *types.Transaction) { tx.AssetCloseTo = owner })
			keyreg := free(s.tx(types.KeyRegistrationTx, at), nil)
			claw := free(s.move(at, owner, usdc, 5), func(tx *types.Transaction) { tx.AssetSender = stranger })
			return []attack{
				{"rekey", "rekeys the account", sponsored, "lsig.MaxFee(0)\nAssert(txn.GroupIndex > 0)",
					[]types.Transaction{sponsor(stranger, 2, nil), toOwner(func(tx *types.Transaction) { tx.RekeyTo = stranger })}},
				{"the address pays the fee", "fee too high", sponsored, "lsig.NoRekey()\nAssert(txn.GroupIndex > 0)",
					[]types.Transaction{sponsor(stranger, 1, nil), toOwner(func(tx *types.Transaction) { tx.Fee = 1000 })}},
				{"the address burns its money", "fee too high", sponsored, "lsig.NoRekey()\nAssert(txn.GroupIndex > 0)",
					[]types.Transaction{sponsor(stranger, 1, nil), toOwner(func(tx *types.Transaction) { tx.Fee = 700_000 })}},
				{"first in the group", "first in the group", sponsored, "lsig.NoRekey()\nlsig.MaxFee(0)",
					[]types.Transaction{toOwner(nil), sponsor(stranger, 2, nil)}},
				{"close to a stranger", "closes the account", "lsig.CloseOnlyTo(receiver)", "",
					[]types.Transaction{sponsor(owner, 3, customer(7)), drained, free(s.pay(at, at, 0), func(tx *types.Transaction) { tx.CloseRemainderTo = stranger })}},
				{"asset close to a stranger", "closes the asset holding", "lsig.AssetCloseOnlyTo(receiver)", "",
					[]types.Transaction{sponsor(owner, 2, customer(7)), toOwner(func(tx *types.Transaction) { tx.AssetCloseTo = stranger })}},
				{"asset close by a stranger", "only the receiver closes", `Assert(Group(0).Sender == receiver, "only the receiver closes")`, "",
					[]types.Transaction{sponsor(stranger, 2, customer(7)), drained}},
				{"close by a stranger", "only the receiver closes", `Assert(Group(0).Sender == receiver, "only the receiver closes")`, "",
					[]types.Transaction{sponsor(stranger, 3, customer(7)), drained, free(s.pay(at, at, 0), func(tx *types.Transaction) { tx.CloseRemainderTo = owner })}},
				{"close with the order for another address", "closes another address", `Assert(Group(0).Note == Itob(customer), "closes another address")`, "",
					[]types.Transaction{sponsor(owner, 2, customer(8)), drained}},
				{"Algos without a close", "Algos leave with the close only", `Assert(txn.Amount == 0, "Algos leave with the close only")`, "",
					[]types.Transaction{sponsor(stranger, 2, nil), free(s.pay(at, stranger, 1000), nil)}},
				{"opt-in to another asset", "wrong asset", `Assert(txn.XferAsset == usdc, "wrong asset")`, "",
					[]types.Transaction{sponsor(stranger, 2, nil), free(s.move(at, at, other, 0), nil)}},
				{"clawback from somebody", "clawback", `Assert(txn.AssetSender == Zero(), "clawback")`, "",
					[]types.Transaction{sponsor(stranger, 2, nil), claw}},
				{"asset to a stranger", "wrong receiver", `Assert(txn.AssetReceiver == receiver || txn.AssetReceiver == txn.Sender, "wrong receiver")`, "",
					[]types.Transaction{sponsor(stranger, 2, nil), free(s.move(at, stranger, usdc, 5), nil)}},
				{"another kind", "false", "Reject()", "Assert(true)",
					[]types.Transaction{sponsor(stranger, 2, nil), keyreg}},
			}
		}
		// The issuer may name the address as the clawback of the asset.
		clawback := func(at types.Address) {
			tx := s.tx(types.AssetConfigTx, issuer)
			tx.ConfigAsset, tx.AssetParams = usdc, types.AssetParams{Manager: issuer, Clawback: at}
			s.must(tx)
		}
		clawback(at)
		s.refuses(c, attacks(at))
		s.copies(attacks(at), func(a attack) []attack {
			at := open(s.changed(file, a.check, a.instead, "allow=rekey,close,asset-close,fee,group"), "7")
			clawback(at)
			return attacks(at)
		})

		// What everybody may do: send it on, for two customers in one group too.
		at2 := open(c, "8")
		s.must(sponsor(stranger, 2, nil), free(s.move(at, owner, usdc, 60), nil))
		if at == at2 {
			t.Fatal("two customers have one address")
		}
		s.must(sponsor(stranger, 3, nil), free(s.move(at, owner, usdc, 40), nil), free(s.move(at2, owner, usdc, 100), nil))
		if got := s.node.Units(t, owner, uint64(usdc)); got != 200 {
			t.Error("the receiver has", got)
		}
		if a, b := s.node.Balance(t, at), s.node.Balance(t, at2); a != 1_000_000 || b != 1_000_000 {
			t.Error("a deposit address paid", a, b)
		}
		// The receiver closes the holding and the account with one order.
		before := s.node.Balance(t, owner)
		s.must(sponsor(owner, 3, customer(7)),
			free(s.move(at, owner, usdc, 0), func(tx *types.Transaction) { tx.AssetCloseTo = owner }),
			free(s.pay(at, owner, 0), func(tx *types.Transaction) { tx.CloseRemainderTo = owner }))
		if got := s.node.Balance(t, owner); got != before-3000+1_000_000 || s.node.Balance(t, at) != 0 {
			t.Error("the close gave", got-before)
		}
	})
}

func TestSubscription(t *testing.T) {
	const file, amount, period = examples + "subscription.go", 3_000_000, 1_500
	const risks = "allow=rekey,close,fee,group"
	both(t, func(t *testing.T, version int) {
		s := newSigns(t, version, nil)
		payer, receiver, stranger := s.account(100_000_000), s.account(1_000_000), s.account(1_000_000)
		s.options.Templates = map[string]string{"RECEIVER": receiver.String(), "AMOUNT": fmt.Sprint(amount), "PERIOD": fmt.Sprint(period), "LAST": "2500",
			"NETWORK": "0x" + hex.EncodeToString(s.hash)}
		sign := func(c *tealtest.Contract) {
			s.signed[payer] = must[crypto.LogicSigAccount](t)(crypto.MakeLogicSigAccountDelegated(c.Files["program.bin"], nil, s.keys[payer].PrivateKey))
		}
		leaseOf := func(amount uint64) [32]byte {
			terms := binary.BigEndian.AppendUint64(append([]byte("subscription"), receiver[:]...), amount)
			return sha256.Sum256(binary.BigEndian.AppendUint64(terms, period))
		}
		lease := leaseOf(amount)
		// due is the payment of the period that the next round is in.
		due := func(change func(*types.Transaction)) types.Transaction {
			tx := s.pay(payer, receiver, amount)
			tx.FirstValid = types.Round((s.node.Round(t) + 1) / period * period)
			tx.LastValid, tx.Lease = tx.FirstValid+1000, lease
			if change != nil {
				change(&tx)
			}
			return tx
		}
		one := func(name, reason, check, instead string, change func(*types.Transaction)) attack {
			return attack{name, reason, check, instead, []types.Transaction{due(change)}}
		}
		const same, leased = `Assert(txn.Amount == amount, "wrong amount")`, `return txn.Lease == Hash(sha256, "subscription"+AddressBytes(receiver)+Itob(amount)+Itob(period))`
		attacks := func() []attack {
			return []attack{
				one("rekey", "rekeys the account", "lsig.NoRekey()", "", func(tx *types.Transaction) { tx.RekeyTo = receiver }),
				one("close", "closes the account", "lsig.NoClose()", "", func(tx *types.Transaction) { tx.CloseRemainderTo = receiver }),
				one("high fee", "fee too high", "lsig.MaxFee(maxFee)", "", func(tx *types.Transaction) { tx.Fee = 10_001 }),
				one("another receiver", "wrong receiver", `Assert(txn.Receiver == receiver, "wrong receiver")`, "", func(tx *types.Transaction) { tx.Receiver = stranger }),
				one("more", "wrong amount", same, "", func(tx *types.Transaction) { tx.Amount++ }),
				one("less", "wrong amount", same, "", func(tx *types.Transaction) { tx.Amount-- }),
				one("other rounds", "no start of a period", `Assert(txn.FirstValid%period == 0, "no start of a period")`, "", func(tx *types.Transaction) { tx.FirstValid++; tx.LastValid++ }),
				// After this one the lease is free again within the period.
				one("short window", "wrong window", `Assert(txn.LastValid == txn.FirstValid+window, "wrong window")`, "", func(tx *types.Transaction) { tx.LastValid -= 500 }),
				one("no lease", "false", leased, "return true", func(tx *types.Transaction) { tx.Lease = [32]byte{} }),
				one("another lease", "false", leased, "return true", func(tx *types.Transaction) { tx.Lease[0]++ }),
			}
		}
		c := s.changed(file, "", "", "")
		sign(c)
		s.refuses(c, attacks())
		s.copies(attacks(), func(a attack) []attack {
			sign(s.changed(file, a.check, a.instead, risks))
			return attacks()
		})
		// A signature for another network.
		here := s.options.Templates["NETWORK"]
		s.options.Templates["NETWORK"] = "0x" + strings.Repeat("00", 32)
		foreign := []attack{one("another network", "another network", `Assert(global.GenesisHash == network, "another network")`, "", nil)}
		elsewhere := s.changed(file, "", "", "")
		sign(elsewhere)
		s.refuses(elsewhere, foreign)
		s.copies(foreign, func(a attack) []attack {
			sign(s.changed(file, a.check, a.instead, risks))
			return foreign
		})
		s.options.Templates["NETWORK"] = here

		sign(c)
		coin := due(nil)
		coin.Type, coin.PaymentTxnFields = types.AssetTransferTx, types.PaymentTxnFields{}
		coin.XferAsset, coin.AssetReceiver = 1, payer
		if err := s.send(false, coin); err == nil || !strings.Contains(err.Error(), "rejected by logic") {
			t.Error("a transfer of an asset:", err)
		}

		replay := func(when string, group ...types.Transaction) {
			t.Helper()
			if err := s.send(true, group...); err == nil || !strings.Contains(err.Error(), "lease") {
				t.Errorf("WRONG a second payment %s: %v", when, err)
			}
		}
		replay("in the same group", due(nil), due(nil))
		s.must(due(nil), s.pay(stranger, stranger, 0)) // in a group with others
		replay("in the same period", due(nil))
		// The same terms with a later end do not pay twice, other terms pay too.
		s.options.Templates["LAST"] = "9000"
		sign(s.changed(file, "", "", ""))
		replay("of a longer subscription", due(nil))
		s.options.Templates["LAST"], s.options.Templates["AMOUNT"] = "2500", "1000000"
		sign(s.changed(file, "", "", ""))
		s.must(due(func(tx *types.Transaction) { tx.Amount, tx.Lease = 1_000_000, leaseOf(1_000_000) }))
		s.options.Templates["AMOUNT"] = fmt.Sprint(amount)
		sign(c)
		s.node.UntilRound(t, period)
		s.must(due(func(tx *types.Transaction) { tx.Fee = 10_000 }))
		replay("in the next period", due(nil))
		if got := s.node.Balance(t, receiver); got != 1_000_000+2*amount+1_000_000 {
			t.Error("the receiver has", got)
		}
		s.node.UntilRound(t, 2*period)
		const until = `Assert(txn.LastValid <= last, "the subscription has ended")`
		late := []attack{one("after the last round", "the subscription has ended", until, "", nil)}
		s.refuses(c, late)
		s.copies(late, func(a attack) []attack {
			sign(s.changed(file, a.check, a.instead, risks))
			return late
		})
	})
}

// The first program of the chapter pays once and leaves nothing behind that
// somebody who has seen the secret can burn with fees.
func TestDocumentedEscrow(t *testing.T) {
	page := string(must[[]byte](t)(os.ReadFile("../docs/TealGo.md")))
	_, source, _ := strings.Cut(page, "```go\n//tealgo:lsig\npackage escrow\n")
	source, _, found := strings.Cut(source, "```\n")
	if !found {
		t.Fatal("no example")
	}
	file := filepath.Join(t.TempDir(), "escrow.go")
	if err := os.WriteFile(file, []byte("//tealgo:lsig\npackage escrow\n"+source), 0o600); err != nil {
		t.Fatal(err)
	}
	both(t, func(t *testing.T, version int) {
		secret := []byte("open sesame")
		lock := sha256.Sum256(secret)
		s := newSigns(t, version, nil)
		receiver, stranger := s.account(1_000_000), s.account(1_000_000)
		s.options.Templates = map[string]string{"RECEIVER": receiver.String(), "LOCK": "0x" + hex.EncodeToString(lock[:])}
		open := func(c *tealtest.Contract, secret []byte) types.Address {
			ls := must[crypto.LogicSigAccount](t)(crypto.MakeLogicSigAccountEscrowChecked(c.Files["program.bin"], [][]byte{secret}))
			at := must[types.Address](t)(ls.Address())
			s.signed[at] = ls
			return at
		}
		c := s.changed(file, "", "", "")
		at := open(c, secret)
		s.node.Pay(t, at, 2_000_000)
		payout := func(change func(*types.Transaction)) types.Transaction {
			tx := s.pay(at, receiver, 0)
			tx.CloseRemainderTo = receiver
			if change != nil {
				change(&tx)
			}
			return tx
		}
		for name, change := range map[string]func(*types.Transaction){
			"burns fees":        func(tx *types.Transaction) { tx.CloseRemainderTo = types.Address{} },
			"high fee":          func(tx *types.Transaction) { tx.Fee = 10_001 },
			"rekey":             func(tx *types.Transaction) { tx.RekeyTo = stranger },
			"close to another":  func(tx *types.Transaction) { tx.CloseRemainderTo = stranger },
			"amount to another": func(tx *types.Transaction) { tx.Receiver, tx.Amount = stranger, 1 },
		} {
			if err := s.send(false, payout(change)); err == nil || !strings.Contains(err.Error(), "rejected by logic") {
				t.Errorf("WRONG %s: %v", name, err)
			}
		}
		open(c, []byte("guess"))
		if err := s.send(false, payout(nil)); err == nil || !strings.Contains(err.Error(), "rejected by logic") {
			t.Error("WRONG another secret:", err)
		}
		open(c, secret)
		s.must(payout(nil))
		if a, b := s.node.Balance(t, at), s.node.Balance(t, receiver); a != 0 || b != 3_000_000-1000 {
			t.Error("the account has", a, "and the receiver", b)
		}
	})
}

// Consensus v43 takes a signature with arguments that the program does not read,
// the one of AVM 14 does not. The rule belongs to the network and not to the
// version of the program. Nobody signs the arguments, so whoever sees the
// transaction can add some, and it keeps its number.
func TestSignatureExtraArguments(t *testing.T) {
	const source = "//tealgo:lsig\npackage p\n//tealgo:sign pay\nfunc Approve(used uint64, ignored bytes) bool {\n" +
		"\treturn txn.RekeyTo == Zero() && txn.CloseRemainderTo == Zero() && txn.Fee <= 1000 && used == 5\n}\n"
	path := filepath.Join(t.TempDir(), "p.go")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ network, program int }{{13, 13}, {14, 13}, {14, 14}} {
		s := newSigns(t, c.network, nil)
		program := tealtest.BuildWith(t, path, compiler.Options{AVM: c.program}).Files["program.bin"]
		payer := s.account(10_000_000)
		for _, delegated := range []bool{false, true} {
			five := binary.BigEndian.AppendUint64(nil, 5)
			for _, a := range []struct {
				name     string
				args     [][]byte
				v43, v14 string // what the node says
			}{
				{"both", [][]byte{five, []byte("x")}, "", ""},
				{"the ignored one empty", [][]byte{five, {}}, "", ""},
				{"none for the ignored one", [][]byte{five}, "rejected by logic", "rejected by logic"},
				{"one more", [][]byte{five, {}, []byte("more")}, "", "arg[2] of 3 was not accessed"},
				{"an empty one more", [][]byte{five, {}, {}}, "", "arg[2] of 3 was not accessed"},
			} {
				var ls crypto.LogicSigAccount
				if delegated {
					ls = must[crypto.LogicSigAccount](t)(crypto.MakeLogicSigAccountDelegated(program, a.args, s.keys[payer].PrivateKey))
				} else {
					ls = must[crypto.LogicSigAccount](t)(crypto.MakeLogicSigAccountEscrowChecked(program, a.args))
				}
				from := must[types.Address](t)(ls.Address())
				if !delegated {
					s.node.Pay(t, from, 1_000_000)
				}
				s.signed[from] = ls
				want := a.v43
				if c.network == 14 {
					want = a.v14
				}
				err := s.send(true, s.pay(from, from, 0))
				if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
					t.Errorf("network of AVM %d, program for %d, delegated %t, %s: %v, want %q", c.network, c.program, delegated, a.name, err, want)
				}
			}
			delete(s.signed, payer)
		}
	}
}
