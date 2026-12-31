package command

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strconv"
	"strings"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/types"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/AlgoNode/tealgo/kit/internal/build"
	"github.com/AlgoNode/tealgo/kit/internal/call"
	"github.com/AlgoNode/tealgo/kit/internal/deploy"
	"github.com/AlgoNode/tealgo/kit/internal/keys"
	"github.com/AlgoNode/tealgo/kit/internal/network"
	"github.com/AlgoNode/tealgo/kit/internal/txns"
)

// calling has the options of project call.
type calling struct {
	network, path, contract string
	project, sender         string
	app                     uint64
	pay                     []string
	transfer                []string
	optIn, closeOut         bool
	json, again             bool
	deployment              // how the deployer is found, and dry, yes, ci
}

func (a *app) callCommand() *cobra.Command {
	o := &calling{}
	c := &cobra.Command{
		Use: "call [flags] [METHOD [ARG...]]", Short: "Call a method of a deployed contract",
		Long: "Calls a method of a contract that project deploy deployed. The node simulates the call first, which finds\n" +
			"the boxes, accounts, assets and applications that it uses, its fee and more budget if it needs that.\n" +
			"A readonly method is only simulated: it costs nothing and needs no key. Without METHOD it is a bare call.\n\n" +
			"ARG is a number, true, false, a text, an address or the name of an account. Bytes are 0x and hex digits,\n" +
			"b64: and base64, or str: and a text. A list is JSON, and so is a struct, such as '{\"Name\": \"x\", \"Price\": 5}'.\n" +
			"A payment or an asset transfer that the method takes comes from --pay and --transfer.",
		Example: "  tealgokit project call deposit --pay 5\n  tealgokit project call -n testnet balance alice --json",
		RunE: func(c *cobra.Command, args []string) error {
			o.ci = o.ci || os.Getenv("CI") != ""
			a.quiet = o.ci
			ctx, stop := interruptible()
			defer stop()
			return a.call(ctx, o, args)
		},
	}
	f := c.Flags()
	f.SortFlags = false
	f.StringVarP(&o.network, "network", "n", network.Local, "`NETWORK`, as for project deploy")
	f.StringVarP(&o.path, "path", "P", "", "directory of the project")
	f.StringVarP(&o.project, "project-name", "p", "", "the project of the workspace")
	f.StringVar(&o.contract, "contract", "", "`NAME` of the contract, if the project has several")
	f.Uint64Var(&o.app, "app-id", 0, "`ID` of the application, instead of the one that the deployer has")
	f.StringVar(&o.deployer, "deployer", "", "`NAME` of the account in the key store that deployed")
	f.StringVarP(&o.sender, "sender", "s", "", "`ADDRESS` or alias of the account that calls, the deployer if there is none")
	f.StringArrayVar(&o.pay, "pay", nil, "`ALGOS` to pay to the application before the call, such as 2.5")
	f.StringArrayVar(&o.transfer, "transfer", nil, "`ASSET=AMOUNT` to send to the application before the call, in whole units such as 1234=2.5")
	f.BoolVar(&o.optIn, "opt-in", false, "the call also opts the account in to the application")
	f.BoolVar(&o.closeOut, "close-out", false, "the call also ends the opt-in and deletes the local state")
	f.BoolVar(&o.dry, "dry-run", false, "simulate the call and send nothing")
	f.BoolVar(&o.yes, "yes", false, yesFlag)
	f.BoolVar(&o.again, "again", false, againFlag)
	f.BoolVar(&o.ci, "ci", false, "ask nothing")
	f.BoolVar(&o.json, "json", false, "write the answer as JSON")
	return c
}

// called is what --json writes.
type called struct {
	Network     string `json:"network"`
	Contract    string `json:"contract"`
	App         uint64 `json:"application"`
	Method      string `json:"method"`
	Sender      string `json:"sender"`
	Sent        bool   `json:"sent"`
	Transaction string `json:"transaction,omitempty"`
	*call.Answer
	Error  string `json:"error,omitempty"`
	Logged string `json:"logged,omitempty"`
}

func (a *app) call(ctx context.Context, o *calling, args []string) error {
	if o.optIn && o.closeOut {
		return wrong("--opt-in and --close-out exclude each other.")
	}
	var only []string
	if o.project != "" {
		only = []string{o.project}
	}
	all, err := a.contracts(o.path, only)
	if err != nil {
		return err
	}
	if len(all) > 1 {
		return wrong("There are %d contract projects here. Name one with --project-name.", len(all))
	}
	p := all[0]
	only = nil
	if o.contract != "" {
		only = []string{o.contract}
	}
	builds, err := a.deployable(p, only, true)
	if err != nil {
		return err
	}
	if len(builds) > 1 {
		var names []string
		for _, b := range builds {
			names = append(names, b.Name)
		}
		return wrong("The project has the contracts %s. Name one with --contract.", strings.Join(names, ", "))
	}
	c, err := chosen(builds[0], o, args)
	if err != nil {
		return err
	}
	if !c.Method.ReadOnly { // a call that is sent does not take the word of the manifest
		if builds, err = a.deployable(p, []string{builds[0].Name}, false); err != nil {
			return err
		}
		if c, err = chosen(builds[0], o, args); err != nil {
			return err
		}
	}
	b := builds[0]
	d, err := a.desk()
	if err != nil {
		return err
	}
	if c.Args, err = c.Values(args[min(1, len(args)):], func(who string) (string, error) {
		address, err := d.find(who)
		return address.String(), err
	}); err != nil {
		return wrong("%v", err)
	}

	env, err := a.env(p, o.network)
	if err != nil {
		return err
	}
	get := func(name string) string { return cmp.Or(os.Getenv(name), env[name]) }
	if d.net, err = network.Open(ctx, o.network, get); err != nil {
		return err
	}
	c.Algod, c.Params = d.net.Algod, d.net.Params
	o.dry = o.dry || c.Method.ReadOnly
	if step, err := splitCommand(p.Deployment(o.network).Command); err == nil && itself(step) && o.deployer == "" {
		file, _, err := own(p, step[3:], &pflag.FlagSet{}, nil)
		if err != nil {
			return err
		}
		if o.deployer = file.deployer; o.deployer != "" {
			a.note("The deployer is %s, from %s", o.deployer, build.Show(p.File()))
		}
	}
	key, err := d.parties(ctx, o, c, b, get)
	if err != nil {
		return err
	}
	if c.Before, err = d.before(ctx, c, o); err != nil {
		return err
	}
	if !o.dry {
		what := []any{c.App, c.Action, c.Method.Signature(), fmt.Sprintf("%q", args)}
		for _, tx := range c.Before {
			what = append(what, tx)
		}
		c.Lease = d.lease(o.again, what...)
	}

	out := called{Network: d.net.Name, Contract: b.Name, App: c.App, Method: cmp.Or(c.Method.Name, "bare call"), Sender: c.Sender.String()}
	err = d.perform(ctx, c, o, key, &out)
	if !o.json {
		return err
	}
	if err != nil {
		out.Error = err.Error()
		if failed := (*call.Failure)(nil); errors.As(err, &failed) {
			out.Logged = failed.Logged
		}
	}
	return errors.Join(a.json(out), err)
}

// chosen reads the interface of a build and finds the method.
func chosen(b *deploy.Build, o *calling, args []string) (*call.Call, error) {
	spec, err := call.Read(b.Dir, b.Files)
	if err != nil {
		return nil, err
	}
	c := &call.Call{Spec: spec}
	switch {
	case o.optIn:
		c.Action = types.OptInOC
	case o.closeOut:
		c.Action = types.CloseOutOC
	}
	if err := c.Choose(args); err != nil {
		return nil, wrong("%v", err)
	}
	return c, nil
}

// parties finds the application and who calls it, with the key if something is
// sent.
func (d *desk) parties(ctx context.Context, o *calling, c *call.Call, b *deploy.Build, get func(string) string) (key keys.Key, err error) {
	c.App = o.app
	// Somebody who names the application and only reads needs no deployer.
	if c.App == 0 || o.sender == "" && !c.Method.ReadOnly {
		// The first look does not ask for the key and makes no account.
		find := o.deployment
		find.dry = true
		who, err := d.deployerOf(ctx, d.net, &find, get)
		if err != nil {
			return key, err
		}
		if who == nil {
			return key, fmt.Errorf("nothing is deployed on %s yet, see tealgokit project deploy", networkTitle(d.net.Name))
		}
		if c.App == 0 {
			if c.App, err = theApp(ctx, who, b.Name, networkTitle(d.net.Name)); err != nil {
				return key, err
			}
		}
		if o.sender == "" && !o.dry {
			if who.Key.Zero() {
				find.dry = false
				if who, err = d.deployerOf(ctx, d.net, &find, get); err != nil {
					return key, err
				}
			}
			if err := who.Ready(ctx); err != nil {
				return key, err
			}
		}
		c.Sender, key = who.Sender, who.Key
	}
	app, err := d.net.Algod.GetApplicationByID(c.App).Do(ctx)
	if err != nil {
		return key, fmt.Errorf("cannot read the application %d: %w", c.App, failure(err))
	}
	if c.Same = bytes.Equal(app.Params.ApprovalProgram, b.Approval); !c.Same {
		d.note("warning: application %d runs another program than the build in %s, so its methods can differ", c.App, build.Show(b.Dir))
	}
	switch {
	case o.sender != "" && o.dry:
		c.Sender, err = d.find(o.sender)
	case o.sender != "":
		c.Sender, key, err = d.signer(ctx, o.sender)
	case c.Sender.IsZero():
		c.Sender, err = types.DecodeAddress(app.Params.Creator)
	}
	return key, err
}

// theApp finds the application by the name that project deploy recorded.
func theApp(ctx context.Context, who *deploy.Deployer, name, at string) (id uint64, err error) {
	apps, err := who.Apps(ctx)
	if err != nil {
		return 0, err
	}
	for _, one := range apps {
		if one.Name != name {
			continue
		}
		if id != 0 {
			return 0, fmt.Errorf("%s has %s more than once, such as the applications %d and %d. Name one with --app-id", who.Sender, name, id, one.ID)
		}
		id = one.ID
	}
	if id == 0 {
		return 0, fmt.Errorf("%s has not deployed %s to %s. See tealgokit project deploy, or name the application with --app-id", who.Sender, name, at)
	}
	return id, nil
}

// before makes the payments and transfers that the method takes.
func (d *desk) before(ctx context.Context, c *call.Call, o *calling) (all []types.Transaction, err error) {
	sp, err := d.net.Params(ctx)
	if err != nil {
		return nil, failure(err)
	}
	to := crypto.GetApplicationAddress(c.App).String()
	pay, transfer := o.pay, o.transfer
	for _, a := range c.Method.Args {
		option, asset, text := "", uint64(0), ""
		switch {
		case !a.Transaction():
			continue
		case (a.Type == "pay" || a.Type == "txn") && len(pay) > 0:
			option, text, pay = "--pay", pay[0], pay[1:]
		case (a.Type == "axfer" || a.Type == "txn") && len(transfer) > 0:
			id, amount, _ := strings.Cut(transfer[0], "=")
			if asset, err = strconv.ParseUint(id, 10, 64); err != nil || asset == 0 {
				return nil, wrong("Invalid value for '--transfer': '%s' is not ASSET=AMOUNT.", transfer[0])
			}
			option, text, transfer = "--transfer", amount, transfer[1:]
		case a.Type == "pay" || a.Type == "axfer" || a.Type == "txn":
			return nil, wrong("%s takes the transaction %s. Say %s.", c.Method.Name, a.Name, map[string]string{"pay": "--pay", "axfer": "--transfer", "txn": "--pay or --transfer"}[a.Type])
		default:
			return nil, fmt.Errorf("%s takes the transaction %s of the type %s, which this command cannot make. Call it with a client", c.Method.Name, a.Name, a.Type)
		}
		decimals, err := d.decimals(ctx, asset)
		if err != nil {
			return nil, err
		}
		amount, ok := units(text, decimals)
		if !ok {
			return nil, wrong("Invalid value for '%s': '%s' is no amount with %d decimals at most.", option, text, decimals)
		}
		tx, err := moves(c.Sender.String(), to, asset, amount, sp)
		if err != nil {
			return nil, err
		}
		all = append(all, tx)
	}
	if len(pay)+len(transfer) > 0 {
		return nil, wrong("%s takes no such transaction, so %s would be lost. It is %s", cmp.Or(c.Method.Name, "A bare call"), strings.Join(append(pay, transfer...), " and "), c.Method.Usage())
	}
	return all, nil
}

// units reads an amount with a decimal point.
func units(text string, decimals uint32) (uint64, bool) {
	if strings.Trim(text, "0123456789.") != "" {
		return 0, false
	}
	amount, ok := new(big.Rat).SetString(text)
	if !ok {
		return 0, false
	}
	amount.Mul(amount, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)))
	return amount.Num().Uint64(), amount.IsInt() && amount.Num().IsUint64()
}

// perform simulates the call, sends it and shows the answer.
func (d *desk) perform(ctx context.Context, c *call.Call, o *calling, key keys.Key, out *called) error {
	say := func(format string, args ...any) {
		if !o.json {
			fmt.Fprintf(d.out, format+"\n", args...)
		}
	}
	say("%s of %s, application %d on %s, as %s", out.Method, out.Contract, out.App, networkTitle(out.Network), d.account(c.Sender))
	answer, err := c.Try(ctx)
	if err != nil && !c.Method.ReadOnly && strings.Contains(err.Error(), repeats) {
		return errRepeated
	}
	if err != nil {
		return plain(err)
	}
	group, err := c.Transactions()
	if err != nil {
		return err
	}
	if !c.Method.ReadOnly {
		names := d.words(ctx)
		for _, tx := range group[:len(c.Before)] {
			t, err := txns.New(tx)
			if err != nil {
				return err
			}
			say("  before  %s", t.Brief(names))
		}
		say("  fee     %s for %d transaction%s", deploy.Algos(answer.Fee), answer.Transactions, map[bool]string{true: "s"}[answer.Transactions != 1])
	}
	if !o.dry {
		signed, err := d.propose(ctx, key, consent{yes: o.yes, most: network.MaxCallFee}, group...)
		if err != nil {
			return err
		}
		out.Transaction = signed[len(c.Before)].ID() // also if nobody knows whether it arrives
		if err := d.submit(ctx, signed, true); err != nil {
			return err
		}
		out.Sent = true
		info, _, err := d.net.Algod.PendingTransactionInformation(out.Transaction).Do(ctx)
		if err != nil {
			return fmt.Errorf("%s was sent and is in the ledger, but its answer cannot be read: %w", out.Transaction, failure(err))
		}
		fee, n := answer.Fee, answer.Transactions
		answer = c.Read(models.PendingTransactionResponse(info))
		answer.Fee, answer.Transactions = fee, n
	}
	out.Answer = answer
	for _, e := range answer.Events {
		say("event   %s %s", e.Name, e.Args)
	}
	for _, log := range answer.Logs {
		say("log     %s", log)
	}
	if answer.Result != nil {
		say("result  %s", answer.Result)
	}
	switch {
	case out.Sent:
		say("transaction %s", d.link("transaction", out.Transaction))
	case !c.Method.ReadOnly:
		say("Nothing was sent.")
	}
	return nil
}

// plain is the message of a call or of the node.
func plain(err error) error {
	if failed := (*call.Failure)(nil); errors.As(err, &failed) {
		return err
	}
	return failure(err)
}
