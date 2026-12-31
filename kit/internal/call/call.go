package call

import (
	"bytes"
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/algod"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/AlgoNode/tealgo/kit/internal/txns"
)

// Call is one call of an application.
type Call struct {
	Algod  *algod.Client
	Params func(context.Context) (types.SuggestedParams, error) // of the network
	App    uint64
	Spec   *Spec
	Same   bool // whether the application runs the program of the build, so that the places of the errors count
	Method *Method
	Args   []any               // a value of the SDK for each argument that is no transaction
	Before []types.Transaction // for the others, in their order
	Action types.OnCompletion
	Sender types.Address
	Lease  [32]byte // of the call, or zero

	params types.SuggestedParams
	named  []references // of the call, and of the transactions after it
	budget int          // the least number of transactions after it
	fee    uint64       // of the group
}

// references are what a transaction names. The programs of a group share them.
type references struct {
	accounts     []string
	apps, assets []uint64
	boxes        []types.AppBoxReference
}

const (
	perCall   = 700 // cost that a call may have
	slots     = 8   // references of one transaction
	maxInner  = 256
	maxBudget = 320_000
)

// spare is a program for the transactions after the call, which only bring more
// budget and more references. Each one creates an application and deletes it at
// once.
var spare = []byte{10, 0x81, 1} // pushint 1

func (r references) len() int {
	return len(r.accounts) + len(r.apps) + len(r.assets) + len(r.boxes)
}

// with joins references. A call need not name its own application.
func (r references) with(more references, own uint64) references {
	r.accounts, r.apps, r.assets, r.boxes = slices.Clone(r.accounts), slices.Clone(r.apps), slices.Clone(r.assets), slices.Clone(r.boxes)
	for _, one := range more.accounts {
		if !slices.Contains(r.accounts, one) {
			r.accounts = append(r.accounts, one)
		}
	}
	for _, one := range more.apps {
		if one != own && !slices.Contains(r.apps, one) {
			r.apps = append(r.apps, one)
		}
	}
	for _, one := range more.assets {
		if !slices.Contains(r.assets, one) {
			r.assets = append(r.assets, one)
		}
	}
	for _, one := range more.boxes {
		if one.Name == nil || !slices.ContainsFunc(r.boxes, func(b types.AppBoxReference) bool {
			return b.AppID == one.AppID && bytes.Equal(b.Name, one.Name)
		}) {
			r.boxes = append(r.boxes, one)
		}
	}
	return r
}

// name puts references that belong together into the first transaction with room
// for all of them.
func (c *Call) name(more references) {
	for i := 0; ; i++ {
		if i == len(c.named) {
			c.named = append(c.named, references{})
		}
		own, room := uint64(0), slots
		if i == 0 {
			own = c.App
			for _, a := range c.Method.abi.Args {
				if a.IsReferenceArg() {
					room--
				}
			}
		}
		if r := c.named[i].with(more, own); r.len() <= room {
			c.named[i] = r
			return
		}
	}
}

// used names what a simulation found, and reports whether that is anything new.
// The holding of an asset, a local state and a box need two references in one
// transaction. That is why they come first.
func (c *Call) used(r models.SimulateUnnamedResourcesAccessed) bool {
	count := func() (n int) {
		for _, one := range c.named {
			n += one.len()
		}
		return n
	}
	before := count()
	who := func(address string) references {
		switch address {
		case c.Sender.String():
			return references{}
		case crypto.GetApplicationAddress(c.App).String():
			return references{apps: []uint64{c.App}}
		}
		return references{accounts: []string{address}}
	}
	for _, h := range r.AssetHoldings {
		c.name(who(h.Account).with(references{assets: []uint64{h.Asset}}, 0))
	}
	for _, l := range r.AppLocals {
		c.name(who(l.Account).with(references{apps: []uint64{l.App}}, 0))
	}
	for _, b := range r.Boxes {
		c.name(references{apps: []uint64{b.App}, boxes: []types.AppBoxReference{{AppID: b.App, Name: b.Name}}})
	}
	named := func(has func(references) bool) bool { return slices.ContainsFunc(c.named, has) }
	for _, a := range r.Accounts {
		if !named(func(r references) bool { return slices.Contains(r.accounts, a) }) {
			c.name(who(a))
		}
	}
	for _, id := range r.Apps {
		if !named(func(r references) bool { return slices.Contains(r.apps, id) }) {
			c.name(references{apps: []uint64{id}})
		}
	}
	for _, id := range r.Assets {
		if !named(func(r references) bool { return slices.Contains(r.assets, id) }) {
			c.name(references{assets: []uint64{id}})
		}
	}
	return count() > before
}

// after is the number of transactions that follow the call.
func (c *Call) after() int { return max(len(c.named)-1, c.budget) }

// group builds the transactions. The call pays the fee of all.
func (c *Call) group(fee uint64) (*transaction.AtomicTransactionComposer, error) {
	if n := len(c.Before) + 1 + c.after(); n > transaction.MaxAtomicGroupSize {
		return nil, fmt.Errorf("the call needs %d transactions for its budget and its references, and a group has %d at most", n, transaction.MaxAtomicGroupSize)
	}
	atc, none := &transaction.AtomicTransactionComposer{}, transaction.EmptyTransactionSigner{}
	free := c.params
	free.FlatFee, free.Fee = true, 0
	paid := free
	paid.Fee = types.MicroAlgos(fee)
	add := func(tx types.Transaction, err error) error {
		if err != nil {
			return err
		}
		return atc.AddTransaction(transaction.TransactionWithSigner{Txn: tx, Signer: none})
	}
	mine := c.named[0]
	var err error
	if c.Method.Name == "" { // the composer has no bare calls
		err = add(transaction.MakeApplicationCallTxWithBoxes(c.App, nil, mine.accounts, mine.apps, mine.assets, mine.boxes, c.Action, nil, nil,
			types.StateSchema{}, types.StateSchema{}, 0, 0, paid, c.Sender, nil, types.Digest{}, c.Lease, types.Address{}))
	} else {
		args, before := slices.Clone(c.Args), c.Before
		for i, a := range c.Method.Args {
			if a.Transaction() {
				tx := before[0]
				tx.Fee, before = 0, before[1:]
				args = slices.Insert(args, i, any(transaction.TransactionWithSigner{Txn: tx, Signer: none}))
			}
		}
		err = atc.AddMethodCall(transaction.AddMethodCallParams{
			AppID: c.App, Method: c.Method.abi, MethodArgs: args, Sender: c.Sender, SuggestedParams: paid, OnComplete: c.Action, Signer: none, Lease: c.Lease,
			ForeignAccounts: mine.accounts, ForeignApps: mine.apps, ForeignAssets: mine.assets, BoxReferences: mine.boxes,
		})
	}
	for i := 1; i <= c.after() && err == nil; i++ {
		var r references
		if i < len(c.named) {
			r = c.named[i]
		}
		err = add(transaction.MakeApplicationCallTxWithBoxes(0, nil, r.accounts, r.apps, r.assets, r.boxes, types.DeleteApplicationOC, spare, spare,
			types.StateSchema{}, types.StateSchema{}, 0, 0, free, c.Sender, []byte{byte(i)}, types.Digest{}, [32]byte{}, types.Address{}))
	}
	return atc, err
}

var errNoResult = errors.New("the node gave no result for the simulation")

func (c *Call) simulate(ctx context.Context, fee uint64, open bool) (r models.SimulateTransactionGroupResult, err error) {
	atc, err := c.group(fee)
	if err != nil {
		return r, err
	}
	request := models.SimulateRequest{AllowEmptySignatures: true, FixSigners: true}
	if open {
		request.AllowUnnamedResources, request.ExtraOpcodeBudget = true, maxBudget
	}
	defer func() { // the composer trusts the node that there is a result for each transaction
		if recover() != nil {
			err = errNoResult
		}
	}()
	got, err := atc.Simulate(ctx, c.Algod, request)
	if err != nil {
		return r, err
	}
	if groups := got.SimulateResponse.TxnGroups; len(groups) != 1 || len(groups[0].TxnResults) <= len(c.Before) {
		return r, errNoResult
	}
	r = got.SimulateResponse.TxnGroups[0]
	if r.FailureMessage != "" {
		return r, c.explain(r.FailureMessage, r.TxnResults)
	}
	return r, nil
}

// Try lets the node simulate the call until it has all that it needs, and
// returns the answer. A method that only reads needs nothing more.
func (c *Call) Try(ctx context.Context) (*Answer, error) {
	var err error
	if c.params, err = c.Params(ctx); err != nil {
		return nil, err
	}
	account, err := c.Algod.AccountInformation(c.Sender.String()).Exclude([]string{"all"}).Do(ctx)
	if err != nil {
		return nil, err
	}
	have := account.Amount - min(account.Amount, account.MinBalance)
	for _, tx := range c.Before {
		have -= min(have, uint64(tx.Amount))
	}
	// These rounds pay for as many inner transactions as there can be.
	most := min(have, (maxInner+transaction.MaxAtomicGroupSize)*c.params.MinFee)
	c.name(references{})
	var r models.SimulateTransactionGroupResult
	for more := true; more; {
		if r, err = c.simulate(ctx, most, true); err != nil {
			return nil, err
		}
		more = c.used(r.UnnamedResourcesAccessed)
		for _, one := range r.TxnResults {
			more = c.used(one.UnnamedResourcesAccessed) || more
		}
	}
	answer := c.Read(r.TxnResults[len(c.Before)].TxnResult)
	if c.Method.ReadOnly {
		return answer, nil
	}
	known := c.after()
	if own := r.AppBudgetAdded - maxBudget; r.AppBudgetConsumed > own {
		c.budget = known + int((r.AppBudgetConsumed-own+perCall-1)/perCall)
	}
	// A reference without a name lets a call read and write more bytes of boxes.
	for range r.UnnamedResourcesAccessed.ExtraBoxRefs {
		c.name(references{boxes: make([]types.AppBoxReference, 1)})
	}
	// The use of the group is in millionths of the least fee. A node that does not
	// tell it charges by the number of transactions.
	use := max(r.GroupUsage, 1e6*(uint64(len(r.TxnResults))+inner(r.TxnResults)))
	use += 1e6 * uint64(c.after()-known)
	c.fee = (use*c.params.MinFee + 1e6 - 1) / 1e6
	answer.Fee, answer.Transactions = c.fee, use/1e6
	_, err = c.simulate(ctx, c.fee, false)
	return answer, err
}

func inner(all []models.SimulateTransactionResult) (n uint64) {
	var count func([]models.PendingTransactionResponse)
	count = func(all []models.PendingTransactionResponse) {
		for _, one := range all {
			n++
			count(one.InnerTxns)
		}
	}
	for _, one := range all {
		count(one.TxnResult.InnerTxns)
	}
	return n
}

// Transactions returns the group after Try, without signatures and without the
// identifier of a group.
func (c *Call) Transactions() ([]types.Transaction, error) {
	atc, err := c.group(c.fee)
	if err != nil {
		return nil, err
	}
	all, err := atc.BuildGroup()
	if err != nil {
		return nil, err
	}
	txs := make([]types.Transaction, len(all))
	for i, one := range all {
		txs[i] = one.Txn
		txs[i].Group = types.Digest{}
	}
	return txs, nil
}

// Answer is what a call gave.
type Answer struct {
	Fee          uint64          `json:"fee"`
	Transactions uint64          `json:"transactions"` // with the inner ones
	Result       json.RawMessage `json:"result,omitempty"`
	Events       []Seen          `json:"events"`
	Logs         []string        `json:"logs"` // the others
}

// returned stands before the result in the log, by ARC-4.
var returned = []byte{0x15, 0x1f, 0x7c, 0x75}

// Read reads the log of a call.
func (c *Call) Read(r models.PendingTransactionResponse) *Answer {
	a := &Answer{Events: []Seen{}, Logs: []string{}}
	for i, log := range r.Logs {
		if data, ok := bytes.CutPrefix(log, returned); ok && i == len(r.Logs)-1 && c.Method.Returns.Type != "void" {
			var err error
			if a.Result, err = c.Spec.decode(c.Method.Returns, data); err == nil {
				continue
			}
		}
		if e := c.Spec.event(log); e != nil {
			a.Events = append(a.Events, *e)
			continue
		}
		a.Logs = append(a.Logs, "0x"+hex.EncodeToString(log))
	}
	return a
}

// Failure is an error of a program.
type Failure struct {
	Text   string // of the interface, or empty
	Logged string // the code that the program logged before it failed, by ARC-65
	Node   string // what the node says
}

func (f *Failure) Error() string {
	code := ""
	if f.Logged != "" {
		code = " (" + f.Logged + ")"
	}
	return "the call fails: " + cmp.Or(f.Text, f.Node) + code
}

var place = regexp.MustCompile(`app=(\d+), pc=(\d+)`)

// explain finds the text of an error at the place where the program stopped.
func (c *Call) explain(text string, all []models.SimulateTransactionResult) error {
	f := &Failure{Node: txns.Text(text)}
	for _, at := range place.FindAllStringSubmatch(text, -1) {
		if !c.Same || at[1] != fmt.Sprint(c.App) {
			continue
		}
		for _, one := range c.Spec.SourceInfo.Approval.SourceInfo {
			if slices.ContainsFunc(one.PC, func(pc int) bool { return fmt.Sprint(pc) == at[2] }) {
				f.Text = one.ErrorMessage
			}
		}
	}
	var last func(models.PendingTransactionResponse)
	last = func(one models.PendingTransactionResponse) {
		if n := len(one.Logs); n > 0 && bytes.HasPrefix(one.Logs[n-1], []byte("ERR:")) {
			f.Logged = txns.Text(string(one.Logs[n-1])) // another program can write anything
		}
		for _, one := range one.InnerTxns {
			last(one)
		}
	}
	for _, one := range all {
		last(one.TxnResult)
	}
	return f
}
