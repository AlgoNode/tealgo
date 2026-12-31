package command

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"slices"
	"strings"
	"time"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/common"
	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/kit/internal/keys"
	"github.com/AlgoNode/tealgo/kit/internal/network"
	"github.com/AlgoNode/tealgo/kit/internal/txns"
)

func taskCommand(a *app) *cobra.Command {
	return group("task", "Work with accounts, transactions and assets",
		a.walletCommand(), a.signCommand(), a.sendCommand(), a.transferCommand(), a.optInCommand(), a.optOutCommand(),
		a.mintCommand(), a.ipfsCommand(), a.nfdCommand(), a.vanityCommand(), a.analyzeCommand())
}

// oneOf refuses a value that is not in a list.
func oneOf(option, value string, all ...string) error {
	if slices.Contains(all, value) {
		return nil
	}
	return wrong("Invalid value for %s: '%s' is not one of '%s'.", option, value, strings.Join(all, "', '"))
}

// required names the options that a call has to have.
func required(c *cobra.Command, names ...string) error {
	for _, name := range names {
		if f := c.Flags().Lookup(name); !f.Changed {
			if f.Shorthand != "" {
				return wrong("Missing option '--%s' / '-%s'.", name, f.Shorthand)
			}
			return wrong("Missing option '--%s'.", name)
		}
	}
	return nil
}

// desk is one task on a network: the accounts of the user and what the node
// knows.
type desk struct {
	*app
	net    *network.Network // nil if the task needs none
	names  map[types.Address]string
	assets map[uint64]*asset // nil for one that does not exist
}

type asset struct {
	unit     string
	decimals uint32
	creator  types.Address
}

func (a *app) desk() (*desk, error) {
	d := &desk{app: a, names: map[types.Address]string{}, assets: map[uint64]*asset{}}
	ring, err := a.ring()
	if err != nil {
		return nil, err
	}
	all, err := ring.List()
	if err != nil {
		d.debug("no names for addresses: %v", err) // whoever needs a key gets the error
	}
	for _, one := range all {
		if d.names[one.Address] == "" || one.Signs {
			d.names[one.Address] = one.Name
		}
	}
	return d, nil
}

// networkFlag adds -n.
func networkFlag(c *cobra.Command, name *string) {
	c.Flags().StringVarP(name, "network", "n", network.Local, "`NETWORK`: "+strings.Join(networks, ", "))
}

// online connects to a network. As in project deploy the files .env and
// .env.NETWORK of the project can name another node for it, and the hash of the
// genesis tells whether that is the network.
func (d *desk) online(ctx context.Context, name string) error {
	if err := oneOf("'--network' / '-n'", name, networks...); err != nil {
		return err
	}
	p, _, err := d.project()
	if err != nil {
		return err
	}
	env, err := d.env(p, name)
	if err != nil {
		return err
	}
	d.net, err = network.Open(ctx, name, func(name string) string {
		if value, set := os.LookupEnv(name); set {
			return value
		}
		return env[name]
	})
	return err
}

// find returns the address of an alias, or an address as it is.
func (d *desk) find(who string) (types.Address, error) {
	if address, err := types.DecodeAddress(who); err == nil {
		return address, nil
	}
	ring, err := d.ring()
	if err != nil {
		return types.Address{}, err
	}
	one, err := ring.Find(who)
	if errors.Is(err, keys.ErrNoAccount) {
		return one.Address, fmt.Errorf("%s is no address and no alias. tealgokit task wallet list shows the aliases", txns.Text(who))
	}
	return one.Address, err
}

// signer returns an account and the key that signs for it now. If the account
// was rekeyed, that is another key, which can have any alias. Without a key it
// asks for the mnemonic.
func (d *desk) signer(ctx context.Context, who string) (address types.Address, key keys.Key, err error) {
	if address, err = d.find(who); err != nil {
		return address, key, err
	}
	auth := address
	if d.net != nil {
		info, err := d.net.Algod.AccountInformation(address.String()).Exclude([]string{"all"}).Do(ctx)
		if err != nil {
			return address, key, failure(err)
		}
		if info.AuthAddr != "" {
			if auth, err = types.DecodeAddress(info.AuthAddr); err != nil {
				return address, key, err
			}
			d.note("%s was rekeyed, %s signs for it", d.account(address), d.account(auth))
		}
	}
	alias := who != address.String()
	for _, name := range []string{who, d.names[auth]} {
		if name == "" || name == who && (!alias || auth != address) {
			continue
		}
		if key, err = d.key(name); err == nil || !errors.Is(err, keys.ErrNoKey) {
			return address, key, err
		}
	}
	if alias {
		if auth != address {
			return address, key, fmt.Errorf("the key of %s is needed. tealgokit task wallet add stores it", auth)
		}
		return address, key, fmt.Errorf("the alias %s has no private key", who)
	}
	words, err := d.secret(fmt.Sprintf("Mnemonic of %s, 25 words", auth))
	if err != nil {
		return address, key, err
	}
	if key, err = keys.FromMnemonic(words); err == nil && key.Address() != auth {
		err = fmt.Errorf("this mnemonic is that of %s, not of %s", key.Address(), auth)
	}
	return address, key, err
}

func (d *desk) account(a types.Address) string {
	if name := d.names[a]; name != "" {
		return a.String() + " (" + name + ")"
	}
	return a.String()
}

// asset returns the values of an asset, or nil if there is none.
func (d *desk) asset(ctx context.Context, id uint64) (*asset, error) {
	if p, known := d.assets[id]; known || d.net == nil {
		return p, nil
	}
	got, err := d.net.Algod.GetAssetByID(id).Do(ctx)
	if absent := (common.NotFound{}); errors.As(err, &absent) {
		d.assets[id] = nil
		return nil, nil
	} else if err != nil {
		return nil, failure(err)
	}
	if got.Params.Decimals > types.AssetMaxNumberOfDecimals {
		return nil, fmt.Errorf("the node says that asset %d has %d decimals, and the ledger takes %d at most", id, got.Params.Decimals, types.AssetMaxNumberOfDecimals)
	}
	p := &asset{unit: got.Params.UnitName, decimals: uint32(got.Params.Decimals)}
	if p.creator, err = types.DecodeAddress(got.Params.Creator); err != nil {
		return nil, err
	}
	d.assets[id] = p
	return p, nil
}

func (d *desk) words(ctx context.Context) txns.Names {
	return txns.Names{
		Account: func(a types.Address) string { return d.names[a] },
		Asset: func(id uint64) (string, uint32, bool) {
			p, err := d.asset(ctx, id)
			if err != nil || p == nil {
				return "", 0, false
			}
			return p.unit, p.decimals, true
		},
		Network: func(genesis types.Digest) string { return networkTitle(network.Named(genesis)) },
	}
}

// show writes transactions to the terminal, with what is dangerous first.
func (d *desk) show(ctx context.Context, all []*txns.Tx) error {
	names := d.words(ctx)
	for i, t := range all {
		text, err := t.Show(names)
		if err != nil {
			return err
		}
		d.note("Transaction %d of %d: %s", i+1, len(all), t.Brief(names))
		for _, line := range t.Alarms(names) {
			d.note("  %s", alarm(line))
		}
		d.note("%s", text)
	}
	return nil
}

// consent has what the user agreed to with options.
type consent struct {
	yes, close, rekey bool
	again             bool   // the ledger may take the same a second time
	most              uint64 // that a transaction may cost, or zero for the limit of network
}

func (o *consent) add(c *cobra.Command) {
	c.Flags().BoolVar(&o.close, "allow-close", false, "allow a transaction that closes an account or an asset holding")
	c.Flags().BoolVar(&o.rekey, "allow-rekey", false, "allow a transaction that gives another key the right to sign")
}

const againFlag = "send it although the same was sent in the last 100 rounds, which are about 5 minutes"

// ask adds the options of a command that makes its transactions itself.
func (o *consent) ask(c *cobra.Command) {
	c.Flags().BoolVar(&o.yes, "yes", false, yesFlag)
	c.Flags().BoolVar(&o.again, "again", false, againFlag)
}

// allow refuses what needs an option of its own.
func (o consent) allow(all []*txns.Tx) error {
	for i, t := range all {
		if t.Closes() && !o.close {
			return fmt.Errorf("transaction %d closes an account or a holding, see above. If you want that, say --allow-close", i+1)
		}
		if t.Rekeys() && !o.rekey {
			return fmt.Errorf("transaction %d gives another key the right to sign, see above. If you want that, say --allow-rekey", i+1)
		}
	}
	return nil
}

const yesFlag = "the answer to all questions, also for MainNet"

// propose turns new transactions into one group, shows them and asks if they
// need a yes: on MainNet and to close something. Then it signs.
func (d *desk) propose(ctx context.Context, key keys.Key, o consent, all ...types.Transaction) ([]*txns.Tx, error) {
	if len(all) > 1 {
		var err error
		if all, err = transaction.AssignGroupID(all, ""); err != nil {
			return nil, err
		}
	}
	list := make([]*txns.Tx, len(all))
	for i, tx := range all {
		var err error
		if list[i], err = txns.New(tx); err != nil {
			return nil, err
		}
	}
	if err := d.net.Check(cmp.Or(o.most, network.MaxFee), all...); err != nil {
		return nil, err
	}
	closes := slices.ContainsFunc(list, (*txns.Tx).Closes)
	if network.OnMainNet(all...) || closes {
		if err := d.show(ctx, list); err != nil {
			return nil, err
		}
		if err := d.consents(o.yes, "--yes", d.question(ctx, list)); err != nil {
			return nil, err
		}
	}
	for i, t := range list {
		var err error
		if list[i], err = t.Sign(key); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// question names the network and what each transaction does.
func (d *desk) question(ctx context.Context, all []*txns.Tx) string {
	what := "Send this to "
	if len(all) > few {
		what = fmt.Sprintf("Send these %d transactions to ", len(all))
	}
	return what + networkTitle(d.net.Name) + "?" + d.gist(ctx, all)
}

// few transactions fit into a question. The details of more are above it.
const few = 4

func (d *desk) gist(ctx context.Context, all []*txns.Tx) (text string) {
	names := d.words(ctx)
	var danger []string
	for i, t := range all {
		alarms := t.Alarms(names)
		if len(all) <= few {
			text += "\n" + strings.Join(append([]string{t.Brief(names)}, alarms...), "\n")
		} else if len(alarms) > 0 {
			danger = append(danger, fmt.Sprint(i+1))
		}
	}
	if len(all) > few {
		text = "\nThe list above has the amount and the receiver of each one."
	}
	if len(danger) > 0 {
		text += "\nREAD THE WARNINGS of transaction " + strings.Join(danger, ", ")
	}
	return text
}

func networkTitle(name string) string {
	return cmp.Or(map[string]string{network.MainNet: "MainNet", network.TestNet: "TestNet", network.Local: "LocalNet"}[name], name)
}

// lease lets the ledger take what the user wants once: until the last round of the
// first transaction it refuses another one with the same lease. So a command that
// is repeated after a lost answer does not pay twice. With again, or on a local
// network, whose rounds can stand still, the lease is another one each time.
func (d *desk) lease(again bool, what ...any) (lease [32]byte) {
	if again || d.net.Name == network.Local {
		rand.Read(lease[:])
		return lease
	}
	text := "tealgokit"
	for _, one := range what {
		if tx, ok := one.(types.Transaction); ok { // without what the node says
			tx.Fee, tx.FirstValid, tx.LastValid, tx.GenesisID, tx.GenesisHash, tx.Group = 0, 0, 0, "", types.Digest{}, types.Digest{}
			one = msgpack.Encode(tx)
		}
		text += fmt.Sprintf(" %q", fmt.Append(nil, one))
	}
	return sha512.Sum512_256([]byte(text))
}

// repeats is the text of the ledger for a lease that it has already.
const repeats = "overlapping lease"

var errRepeated = fmt.Errorf("the ledger has the same from the last %d rounds, which are about 5 minutes, so nothing was sent. If you want it a second time, say --again", network.Window)

// submit sends one group and waits until the ledger has it. Without an answer to
// the sending it waits too, because the transactions can be on their way. Those
// that are ours have a lease of this program.
func (d *desk) submit(ctx context.Context, group []*txns.Tx, ours bool) error {
	var data []byte
	for _, t := range group {
		data = append(data, t.Bytes()...)
	}
	last := group[len(group)-1]
	id, end := last.ID(), uint64(last.Txn().LastValid)
	_, err := d.net.Algod.SendRawTransaction(data).Do(ctx)
	var refused common.BadRequest
	var dial *net.OpError
	switch {
	case err == nil:
	case errors.As(err, &refused) && ours && (strings.Contains(refused.Message, repeats) || strings.Contains(refused.Message, "already in ledger")):
		return errRepeated
	case errors.As(err, &refused) && strings.Contains(refused.Message, "txn dead"):
		return fmt.Errorf("the transaction is too old now, so nothing was sent. Run the command again: %w", failure(err))
	case errors.As(err, &refused):
		return failure(err)
	case errors.As(err, &dial) && dial.Op == "dial":
		return fmt.Errorf("no answer from %s, so nothing was sent: %w", d.net.At(), failure(err))
	default:
		d.note("The node gave no answer: %v. The transaction %s can arrive until round %d. Waiting for that", failure(err), id, end)
	}
	patience := 10 * time.Minute
	if d.net.Name == network.Local { // its rounds can stand still
		patience = 15 * time.Second
	}
	limit, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	status, err := d.net.Algod.Status().Do(limit)
	if err == nil {
		wait := uint64(0)
		if end > status.LastRound {
			wait = end - status.LastRound
		}
		_, err = transaction.WaitForConfirmation(d.net.Algod, id, wait+1, limit)
	}
	if err == nil {
		return nil
	}
	if now, failed := d.net.Algod.Status().Do(ctx); failed == nil && now.LastRound > end && ctx.Err() == nil {
		return fmt.Errorf("the ledger did not take the transaction %s until round %d, which was its last one, so it never will. Nothing was sent: %w", id, end, failure(err))
	}
	return fmt.Errorf("nobody knows yet whether the transaction %s arrived: %w. It can until round %d. Look at %s before you try again", id, failure(err), end, d.link("transaction", id))
}

// link is the page of the explorer.
func (d *desk) link(kind string, id any) string {
	name := d.net.Name
	if !slices.Contains(networks, name) {
		name = network.Local
	}
	return fmt.Sprintf("%s%s/%s/%v", explorer, name, kind, id)
}

// failure is the message of a node without the rest of its answer.
func failure(err error) error {
	var refused common.BadRequest
	if errors.As(err, &refused) {
		text := refused.Message
		var body struct{ Message string }
		if json.Unmarshal([]byte(text), &body) == nil && body.Message != "" {
			text = body.Message
		}
		return errors.New(txns.Text(strings.TrimSpace(text)))
	}
	return network.Plain(err)
}

// interruptible ends with Ctrl-C.
func interruptible() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}
