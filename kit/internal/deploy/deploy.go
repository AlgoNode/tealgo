package deploy

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/common"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/AlgoNode/tealgo/kit/internal/keys"
	"github.com/AlgoNode/tealgo/kit/internal/network"
	"github.com/AlgoNode/tealgo/tealtest/devnode"
)

// The answers to a change, for on_update and on_schema_break.
const (
	Fail    = "fail"
	Append  = "append"
	Replace = "replace"
	Update  = "update"
)

// Answers lists them.
var Answers = []string{Fail, Append, Replace, Update}

// Order is what the user wants for one contract.
type Order struct {
	Build         *Build
	Version       string // of the application, only for the note
	OnUpdate      string
	OnSchemaBreak string
	App           uint64 // only this application, or zero
	Abandon       bool   // a replacement may lose what the application holds
	Create        *Call
	Update        *Call
	Delete        *Call
}

// App is an application of the creator. Programs and sizes are those that algod
// has now. The name is that of the last deployment, or empty.
type App struct {
	ID     uint64
	Name   string
	Round  uint64 // of the transaction that gave the name. Only the indexer tells both
	Params models.ApplicationParams
}

// note is what a deployment writes to its transaction, in the format of AlgoKit.
type note struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Deletable *bool  `json:"deletable,omitempty"`
	Updatable *bool  `json:"updatable,omitempty"`
}

const prefix = "ALGOKIT_DEPLOYER:j"

// The things that a plan can do.
const (
	Create  = "create"
	Nothing = "nothing"
)

// Plan is what happens to one contract.
type Plan struct {
	Order
	Do     string // Create, Update, Append, Replace or Nothing
	Target *App   // that it is about, for all but Create
	Named  []App  // all of that name
	Why    string
	Hints  []string
	Fee    uint64
	Lock   int64  // what the minimum balance of the creator grows by
	Fund   uint64 // that the dispenser has to pay to the creator
	Lost   string // what a replacement loses
	Keys   string // what the state of the target has too much or too little for the new programs
	Takes  int64  // from the balance that the creator can use
	again  int    // how many creations with the same lease were deleted since
	txns   []types.Transaction
}

// Stop is the error of a plan that must not go on. It says what to do.
type Stop struct{ text string }

func (s *Stop) Error() string { return s.text }

func stop(format string, args ...any) error { return &Stop{fmt.Sprintf(format, args...)} }

// Deployer deploys for one account on one network.
type Deployer struct {
	Net       *network.Network
	Sender    types.Address
	Key       keys.Key // of the sender or of the account that it was rekeyed to. Zero for a dry run
	Dispenser keys.Key // or zero
	Before    int64    // what earlier plans of the same call take from the balance
	signer    types.Address
}

// Ready checks that the key is the one that signs for the sender. It comes before
// everything else.
func (d *Deployer) Ready(ctx context.Context) error {
	account, err := d.Net.Algod.AccountInformation(d.Sender.String()).Exclude([]string{"all"}).Do(ctx)
	if err != nil {
		return fmt.Errorf("cannot read the account %s: %w", d.Sender, network.Plain(err))
	}
	if d.signer, err = types.DecodeAddress(cmp.Or(account.AuthAddr, d.Sender.String())); err != nil {
		return err
	}
	if !d.Key.Zero() && d.signer != d.Key.Address() {
		return stop("%s needs the key of %s, and this is the key of %s", d.Sender, d.signer, d.Key.Address())
	}
	return nil
}

// Apps returns the applications that the sender created and that still exist, the
// oldest first.
func (d *Deployer) Apps(ctx context.Context) ([]App, error) {
	account, err := d.Net.Algod.AccountInformation(d.Sender.String()).Do(ctx)
	if err != nil {
		return nil, fmt.Errorf("cannot read the account %s: %w", d.Sender, network.Plain(err))
	}
	var apps []App
	for _, a := range account.CreatedApps {
		apps = append(apps, App{ID: a.Id, Params: a.Params})
	}
	slices.SortFunc(apps, func(a, b App) int { return cmp.Compare(a.ID, b.ID) })
	if len(apps) == 0 {
		return nil, nil
	}
	if d.Net.Indexer == nil {
		return nil, stop("%s has %d applications, and without an indexer nobody knows their names. Set INDEXER_SERVER", d.Sender, len(apps))
	}
	if err := d.wait(ctx, account.Round); err != nil {
		return nil, err
	}
	for next := ""; ; {
		found, err := d.Net.Indexer.SearchForTransactions().AddressString(d.Sender.String()).AddressRole("sender").
			TxType("appl").NotePrefix([]byte(prefix)).NextToken(next).Do(ctx)
		if err != nil {
			return nil, fmt.Errorf("cannot read the earlier deployments from the indexer: %w", network.Plain(err))
		}
		slices.SortStableFunc(found.Transactions, func(a, b models.Transaction) int { return cmp.Compare(a.ConfirmedRound, b.ConfirmedRound) })
		for _, tx := range found.Transactions {
			id := tx.CreatedApplicationIndex
			if tx.ApplicationTransaction.OnCompletion == "update" {
				id = tx.ApplicationTransaction.ApplicationId
			}
			at := slices.IndexFunc(apps, func(a App) bool { return a.ID == id })
			var n note
			text, ok := bytes.CutPrefix(tx.Note, []byte(prefix))
			if id == 0 || at < 0 || !ok || tx.Sender != d.Sender.String() || json.Unmarshal(text, &n) != nil {
				continue
			}
			apps[at].Name, apps[at].Round = n.Name, tx.ConfirmedRound
		}
		if next = found.NextToken; next == "" || len(found.Transactions) == 0 {
			return apps, nil
		}
	}
}

// Patience is how long the indexer may be behind algod.
var Patience = 20 * time.Second

func (d *Deployer) wait(ctx context.Context, round uint64) error {
	for end := time.Now().Add(Patience); ; time.Sleep(200 * time.Millisecond) {
		health, err := d.Net.Indexer.HealthCheck().Do(ctx)
		if err != nil {
			return fmt.Errorf("no answer from the indexer, which knows the names of the applications: %w", network.Plain(err))
		}
		if health.Round >= round {
			return nil
		}
		if time.Now().After(end) {
			return stop("the indexer is at round %d and algod at %d, so it may not know the last deployment yet. Try again later", health.Round, round)
		}
	}
}

// decide says what to do, from nothing but its arguments.
func decide(o Order, apps []App) (*Plan, error) {
	b, p := o.Build, &Plan{Order: o, Do: Create, Why: "the account has no application of this name"}
	for _, a := range apps {
		if a.Name == b.Name {
			p.Named = append(p.Named, a)
		}
	}
	if o.App != 0 {
		at := slices.IndexFunc(apps, func(a App) bool { return a.ID == o.App })
		if at < 0 {
			return nil, stop("this account did not create the application %d, or it is deleted. Deploy with the account that made it", o.App)
		}
		if name := apps[at].Name; name != b.Name {
			return nil, stop("the application %d was deployed as %q and not as %q", o.App, name, b.Name)
		}
		p.Target = &apps[at]
	} else if len(p.Named) > 0 {
		p.Target = &p.Named[len(p.Named)-1]
	}
	if p.Target == nil {
		for _, a := range apps {
			if a.Name == "" && bytes.Equal(a.Params.ApprovalProgram, b.Approval) && bytes.Equal(a.Params.ClearStateProgram, b.Clear) {
				p.Hints = append(p.Hints, fmt.Sprintf("the application %d has the same programs, but it was not deployed under a name", a.ID))
			}
		}
		return p, nil
	}
	t := p.Target
	global, local := t.Params.GlobalStateSchema, t.Params.LocalStateSchema
	var grown []string
	grow := func(what string, has, needs uint64) bool {
		if needs > has {
			grown = append(grown, fmt.Sprintf("%s: %d instead of %d", what, needs, has))
		}
		return needs > has
	}
	grow("global numbers", global.NumUint, b.Global.NumUint)
	grow("global byte values", global.NumByteSlice, b.Global.NumByteSlice)
	grow("extra program pages", t.Params.ExtraProgramPages, b.Pages)
	fixed := grow("local numbers", local.NumUint, b.Local.NumUint)
	fixed = grow("local byte values", local.NumByteSlice, b.Local.NumByteSlice) || fixed

	same := bytes.Equal(t.Params.ApprovalProgram, b.Approval) && bytes.Equal(t.Params.ClearStateProgram, b.Clear)
	option, answer := "on-update", cmp.Or(o.OnUpdate, Fail)
	switch {
	case len(grown) > 0:
		option, answer = "on-schema-break", cmp.Or(o.OnSchemaBreak, Fail)
		p.Why = "the application needs more room for " + strings.Join(grown, ", ")
	case same:
		p.Do, p.Why = Nothing, "the programs are the same and the sizes fit"
		return p, nil
	default:
		p.Why = "the programs differ"
		if constants(t.Params.ApprovalProgram, b.Approval) && (bytes.Equal(t.Params.ClearStateProgram, b.Clear) || constants(t.Params.ClearStateProgram, b.Clear)) {
			p.Why += " only in constants: values of templates, texts or keys of the state"
		}
	}
	missing, unknown, err := b.state(t.Params.GlobalState)
	if err != nil {
		return nil, err
	}
	var differs []string
	if len(unknown) > 0 {
		know := "do not know"
		if b.partial {
			know = "may not know, since they compute keys"
		}
		differs = append(differs, "it has the keys "+strings.Join(unknown, ", ")+", which the new programs "+know)
	}
	if len(missing) > 0 {
		differs = append(differs, "it does not have the keys "+strings.Join(missing, ", ")+" of the new programs")
	}
	p.Keys = strings.Join(differs, ", and ")
	var ids []string
	for _, a := range p.Named {
		ids = append(ids, fmt.Sprint(a.ID))
	}
	ways := "update changes it in place, append makes a second one, replace deletes it and makes a new one"
	if fixed {
		ways = "append makes a second one, replace deletes it and makes a new one"
	}
	if len(unknown) > 0 && answer == Fail {
		p.Why += ". The global state differs too: " + p.Keys
	}
	switch {
	case answer == Fail:
		return p, stop("%s (application %d). Choose with --%s: %s", p.Why, t.ID, option, ways)
	case answer == Update && fixed:
		return p, stop("%s (application %d), and the ledger never changes the sizes of local state. Choose another --%s: %s", p.Why, t.ID, option, ways)
	case answer != Append && len(p.Named) > 1 && o.App == 0:
		return p, stop("this account has %d applications named %s (%s), so name the one to %s with --app-id", len(p.Named), b.Name, strings.Join(ids, ", "), answer)
	}
	p.Do = answer
	return p, nil
}

// Plan decides and lets the node try it without a trace. With an error of the
// type Stop the plan tells how far it came, or is nil.
func (d *Deployer) Plan(ctx context.Context, o Order, apps []App) (*Plan, error) {
	if d.Net.Protocol == devnode.Protocol(13) && o.Build.AVM > 13 {
		return nil, stop("%s runs AVM 13 and does not take programs for AVM %d. Build it with --target-avm-version 13", d.Net.Name, o.Build.AVM)
	}
	p, err := decide(o, apps)
	if err != nil || p.Do == Nothing {
		return p, err
	}
	if p.Do == Replace {
		if err := d.holdings(ctx, p); err != nil {
			return p, err
		}
	}
	for ; ; p.again++ {
		if err := d.prepare(ctx, p); err != nil {
			return p, err
		}
		err := d.simulate(ctx, p)
		if !errors.Is(err, errLease) {
			return p, err
		}
		// The ledger has an earlier creation with this lease. If its application
		// is not there, somebody deleted it, and a new one is no second one.
		now, err := d.Apps(ctx)
		if err != nil {
			return p, err
		}
		seen, err := decide(o, now)
		if seen == nil {
			return p, err
		}
		if p.again == network.Window || !slices.EqualFunc(seen.Named, p.Named, func(a, b App) bool { return a.ID == b.ID }) {
			return p, stop("another deployment of %s has just made it. Run the command again to see it", o.Build.Name)
		}
	}
}

// errLease is the error if the ledger still has a transaction with the lease.
var errLease = errors.New("the lease is taken")

// holdings stops a replacement that would lose what the application owns.
func (d *Deployer) holdings(ctx context.Context, p *Plan) error {
	address := crypto.GetApplicationAddress(p.Target.ID).String()
	a, err := d.Net.Algod.AccountInformation(address).Exclude([]string{"all"}).Do(ctx)
	if err != nil {
		return fmt.Errorf("cannot read the account of the application: %w", network.Plain(err))
	}
	var all []string
	if a.Amount > 0 {
		all = append(all, Algos(a.Amount))
	}
	for _, one := range []struct {
		n    uint64
		what string
	}{{a.TotalAssetsOptedIn, "assets"}, {a.TotalCreatedAssets, "assets of its own"}, {a.TotalCreatedApps, "applications of its own"}, {a.TotalBoxes, "boxes"}} {
		if one.n > 0 {
			all = append(all, fmt.Sprintf("%d %s", one.n, one.what))
		}
	}
	if p.Lost = strings.Join(all, ", "); p.Lost != "" && !p.Abandon {
		return stop("the application %d holds %s, and nobody could reach that after the deletion. Take it out first, or give it up with --abandon", p.Target.ID, p.Lost)
	}
	return nil
}

// locked is what an application adds to the minimum balance of its creator.
func locked(pages uint64, global types.StateSchema) int64 {
	return int64(100_000*(1+pages) + 28_500*global.NumUint + 50_000*global.NumByteSlice)
}

func schema(s models.ApplicationStateSchema) types.StateSchema {
	return types.StateSchema{NumUint: s.NumUint, NumByteSlice: s.NumByteSlice}
}

// prepare makes the transactions with their fees.
func (d *Deployer) prepare(ctx context.Context, p *Plan) error {
	sp, err := d.Net.Params(ctx)
	if err != nil {
		return network.Plain(err)
	}
	b := p.Build
	p.txns, p.Fee, p.Lock, p.Fund = nil, 0, 0, 0

	yes, no := b.may("UpdateApplication", "UPDATABLE"), b.may("DeleteApplication", "DELETABLE")
	text, err := json.Marshal(note{b.Name, p.Version, &no, &yes})
	if err != nil {
		return err
	}
	label := append([]byte(prefix), text...)

	// transact makes one transaction. Its fee is a minimum for each program byte
	// beyond the free ones too, see PerByteTxnSurcharge of the ledger.
	transact := func(app uint64, action string, given *Call, note []byte, change func(*types.Transaction)) error {
		does, args, err := b.call(action, given)
		if err != nil {
			return &Stop{err.Error()}
		}
		codes := map[string]types.OnCompletion{"NoOp": types.NoOpOC, "OptIn": types.OptInOC, "CloseOut": types.CloseOutOC, "UpdateApplication": types.UpdateApplicationOC, "DeleteApplication": types.DeleteApplicationOC}
		tx := types.Transaction{Type: types.ApplicationCallTx, Header: types.Header{
			Sender: d.Sender, FirstValid: sp.FirstRoundValid, LastValid: sp.LastRoundValid, GenesisID: sp.GenesisID, Note: note,
		}}
		copy(tx.GenesisHash[:], sp.GenesisHash)
		tx.ApplicationID, tx.OnCompletion, tx.ApplicationArgs = types.AppIndex(app), codes[does], args
		if change != nil {
			change(&tx)
		}
		const free, signature = 4 * 2048, 100
		least := max(sp.MinFee, 1000)
		extra := max(0, len(tx.ApprovalProgram)+len(tx.ClearStateProgram)-free)
		// The ledger counts those bytes as written to boxes. Each reference, also
		// one to no box, allows 2,048 of them.
		tx.BoxReferences = make([]types.BoxReference, (extra+2047)/2048)
		tx.Fee = types.MicroAlgos(max(least, uint64(sp.Fee)*uint64(len(msgpack.Encode(tx))+signature)) + (least*uint64(extra)*100+999_999)/1_000_000)
		if err := d.Net.Check(network.MaxFee, tx); err != nil {
			return &Stop{err.Error()}
		}
		p.Fee += uint64(tx.Fee)
		p.txns = append(p.txns, tx)
		return nil
	}
	programs := func(tx *types.Transaction) { tx.ApprovalProgram, tx.ClearStateProgram = b.Approval, b.Clear }

	if p.Do == Replace {
		if err := transact(p.Target.ID, "DeleteApplication", p.Delete, nil, nil); err != nil {
			return err
		}
		p.Lock -= locked(p.Target.Params.ExtraProgramPages, schema(p.Target.Params.GlobalStateSchema))
	}
	if p.Do == Update {
		t := p.Target
		err = transact(t.ID, "UpdateApplication", p.Order.Update, label, func(tx *types.Transaction) {
			programs(tx)
			pages, global := max(t.Params.ExtraProgramPages, b.Pages), schema(t.Params.GlobalStateSchema)
			global.NumUint, global.NumByteSlice = max(global.NumUint, b.Global.NumUint), max(global.NumByteSlice, b.Global.NumByteSlice)
			if pages != t.Params.ExtraProgramPages || global != schema(t.Params.GlobalStateSchema) {
				tx.ExtraProgramPages, tx.GlobalStateSchema = uint32(pages), global
				p.Lock = locked(pages, global) - locked(t.Params.ExtraProgramPages, schema(t.Params.GlobalStateSchema))
			}
		})
	} else {
		err = transact(0, create, p.Order.Create, label, func(tx *types.Transaction) {
			programs(tx)
			tx.ExtraProgramPages, tx.GlobalStateSchema, tx.LocalStateSchema = uint32(b.Pages), b.Global, b.Local
			// The ledger takes no second transaction with this lease until the
			// first one is too old. So two deployments at the same time, or one
			// after a lost connection, make one application.
			var ids []uint64
			for _, a := range p.Named {
				ids = append(ids, a.ID)
			}
			tx.Lease = sha512.Sum512_256(fmt.Appendf(nil, "tealgokit create %q %d %d", b.Name, ids, p.again))
		})
		p.Lock += locked(b.Pages, b.Global)
	}
	if err != nil {
		return err
	}

	account, err := d.Net.Algod.AccountInformation(d.Sender.String()).Exclude([]string{"all"}).Do(ctx)
	if err != nil {
		return network.Plain(err)
	}
	short := int64(max(account.MinBalance, 100_000)) + d.Before + p.Lock + int64(p.Fee) - int64(account.Amount)
	p.Takes = p.Lock + int64(p.Fee)
	if short <= 0 {
		return nil
	}
	if d.Dispenser.Zero() {
		return stop("%s has %s and needs %s more", d.Sender, Algos(account.Amount), Algos(uint64(short)))
	}
	p.Fund = uint64(short)
	p.Takes -= short
	flat := sp
	flat.FlatFee, flat.Fee = true, types.MicroAlgos(max(sp.MinFee, 1000, uint64(sp.Fee)*300))
	pay, err := transaction.MakePaymentTxn(d.Dispenser.Address().String(), d.Sender.String(), p.Fund, nil, "", flat)
	if err != nil {
		return err
	}
	if err := d.Net.Check(network.MaxFee, pay); err != nil {
		return &Stop{err.Error()}
	}
	p.Fee += uint64(pay.Fee)
	p.txns = append([]types.Transaction{pay}, p.txns...)
	return nil
}

// OnMainNet reports whether the transactions of the plan count on MainNet.
func (p *Plan) OnMainNet() bool { return network.OnMainNet(p.txns...) }

func (p *Plan) group() ([]types.Transaction, error) {
	all := slices.Clone(p.txns)
	if len(all) < 2 {
		return all, nil
	}
	return transaction.AssignGroupID(all, "")
}

// simulate runs the transactions on the node without signatures and without an
// effect.
func (d *Deployer) simulate(ctx context.Context, p *Plan) error {
	group, err := p.group()
	if err != nil {
		return err
	}
	var signed []types.SignedTxn
	for _, tx := range group {
		one := types.SignedTxn{Txn: tx}
		if tx.Sender == d.Sender && d.signer != d.Sender {
			one.AuthAddr = d.signer
		}
		signed = append(signed, one)
	}
	result, err := d.Net.Algod.SimulateTransaction(models.SimulateRequest{
		AllowEmptySignatures: true, TxnGroups: []models.SimulateRequestTransactionGroup{{Txns: signed}},
	}).Do(ctx)
	if err != nil {
		return fmt.Errorf("the node cannot simulate it: %w", network.Plain(err))
	}
	if len(result.TxnGroups) != 1 {
		return errors.New("the node gave no result for the simulation")
	}
	failed := result.TxnGroups[0]
	if failed.FailureMessage == "" {
		return nil
	}
	if strings.Contains(failed.FailureMessage, "overlapping lease") {
		return errLease
	}
	what := "the creation"
	if len(failed.FailedAt) > 0 && failed.FailedAt[0] < uint64(len(group)) {
		switch tx := group[failed.FailedAt[0]]; {
		case tx.Type == types.PaymentTx:
			what = "the payment of the dispenser"
		case tx.OnCompletion == types.UpdateApplicationOC:
			what = fmt.Sprintf("the update of the application %d", p.Target.ID)
		case tx.OnCompletion == types.DeleteApplicationOC:
			what = fmt.Sprintf("the deletion of the application %d", p.Target.ID)
		}
	}
	hint := ""
	if p.Do == Update {
		hint = ". If its program takes no update, append makes a second application"
	}
	if p.Do == Replace {
		hint = ". If its program takes no deletion, append makes a second application"
	}
	return stop("%s would fail, so nothing is sent%s. The node says: %s", what, hint, failed.FailureMessage)
}

// changed reports whether another plan for the same contract does the same to
// the same.
func (p *Plan) changed(now *Plan) bool {
	state := func(p *Plan) string {
		text := p.Do + p.Lost
		for _, a := range p.Named {
			text += fmt.Sprintf(" %d %x %x", a.ID, sha512.Sum512(a.Params.ApprovalProgram), sha512.Sum512(a.Params.ClearStateProgram))
		}
		return text
	}
	return state(p) != state(now)
}

// Run does what a plan says and returns the application. It plans again before,
// since a question can wait for hours.
func (d *Deployer) Run(ctx context.Context, p *Plan) (id uint64, tx string, err error) {
	if p.Do == Nothing {
		return p.Target.ID, "", nil
	}
	apps, err := d.Apps(ctx)
	if err != nil {
		return 0, "", err
	}
	now, err := d.Plan(ctx, p.Order, apps)
	if err != nil {
		return 0, "", err
	}
	if p.changed(now) {
		return 0, "", stop("%s changed on the network in the meantime, so nothing is sent. Run the command again", p.Build.Name)
	}
	group, err := now.group()
	if err != nil {
		return 0, "", err
	}
	if err := d.Net.Check(network.MaxFee, group...); err != nil {
		return 0, "", err
	}
	if network.OnMainNet(group...) != p.OnMainNet() {
		return 0, "", errors.New("the network is another one than in the plan, so nothing is sent")
	}
	var raw []byte
	for _, one := range group {
		key := d.Key
		if one.Type == types.PaymentTx {
			key = d.Dispenser
		}
		name, signed, err := key.Sign(one)
		if err != nil {
			return 0, "", err
		}
		raw, tx = append(raw, signed...), name // the last one creates or updates
	}
	last := uint64(group[0].LastValid)
	_, err = d.Net.Algod.SendRawTransaction(raw).Do(ctx)
	var refused common.BadRequest
	switch {
	case err == nil:
	case errors.As(err, &refused) && strings.Contains(refused.Message, "overlapping lease"):
		return 0, "", stop("another deployment of %s has just made it. Run the command again to see it", p.Build.Name)
	case errors.As(err, &refused) && !strings.Contains(refused.Message, "already in ledger"):
		return 0, "", fmt.Errorf("the node refused the transaction, so nothing happened: %w", network.Plain(err))
	}
	unknown := func(err error) error {
		return fmt.Errorf("nobody knows yet whether the transaction %s arrived: %w. It can until round %d. Run the command again after that round, and it goes on from what is there", tx, network.Plain(err), last)
	}
	limit, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	done, err := transaction.WaitForConfirmation(d.Net.Algod, tx, network.Window+2, limit)
	if err != nil {
		return 0, tx, unknown(err)
	}
	if id = done.ApplicationIndex; p.Do == Update {
		id = p.Target.ID
	}
	made, err := d.Net.Algod.GetApplicationByID(id).Do(ctx)
	if err != nil {
		return id, tx, fmt.Errorf("the transaction %s is done, but the application %d cannot be read: %w", tx, id, network.Plain(err))
	}
	if !bytes.Equal(made.Params.ApprovalProgram, p.Build.Approval) || !bytes.Equal(made.Params.ClearStateProgram, p.Build.Clear) {
		return id, tx, fmt.Errorf("the application %d has other programs than the build", id)
	}
	return id, tx, nil
}

// Algos writes an amount of microAlgos.
func Algos(n uint64) string {
	text := fmt.Sprintf("%d.%06d", n/1_000_000, n%1_000_000)
	return strings.TrimSuffix(strings.TrimRight(text, "0"), ".") + " ALGO"
}
