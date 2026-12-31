package command

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/fatih/color"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/kit/internal/network"
	"github.com/AlgoNode/tealgo/kit/internal/txns"
)

func alarm(text string) string { return color.New(color.FgRed, color.Bold).Sprint(text) }

// given are transactions on the command line or in a file.
type given struct{ file, text string }

func (g *given) add(c *cobra.Command, kind string) {
	c.Flags().StringVarP(&g.file, "file", "f", "", "`FILE` with one or more "+kind+" transactions, as goal clerk writes them")
	c.Flags().StringVarP(&g.text, "transaction", "t", "", "one "+kind+" transaction in `BASE64`")
}

func (g given) read(c *cobra.Command) (data []byte, err error) {
	if c.Flags().Changed("file") && c.Flags().Changed("transaction") {
		return nil, wrong("Illegal usage: 'transaction' is mutually exclusive with file.")
	}
	if g.text != "" {
		if data, err = base64.StdEncoding.DecodeString(strings.TrimSpace(g.text)); err != nil {
			err = errors.New("the transaction is not in base64")
		}
		return data, err
	}
	if data, err = os.ReadFile(g.file); err != nil {
		err = wrong("Invalid value for '--file' / '-f': %v", err)
	}
	return data, err
}

func (a *app) signCommand() *cobra.Command {
	var who, out string
	var force bool
	var from given
	var o consent
	c := &cobra.Command{
		Use: "sign [flags]", Short: "Sign one or more transactions",
		Long: "Shows each transaction as decoded from the bytes that are signed, asks, and signs. No network is\n" +
			"needed. Without --output the result goes to the output, for tealgokit task send.",
		Args: noArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := required(c, "account"); err != nil {
				return err
			}
			if from.file == "" && from.text == "" {
				return errors.New("name a file with --file, or one unsigned transaction in base64 with --transaction")
			}
			data, err := from.read(c)
			if err != nil {
				return err
			}
			return a.sign(who, data, out, force, o)
		},
	}
	c.Flags().StringVarP(&who, "account", "a", "", "`ADDRESS` or alias of the account that signs [required]")
	from.add(c, "unsigned")
	c.Flags().StringVarP(&out, "output", "o", "", "`FILE` for the signed transactions")
	c.Flags().BoolVar(&force, "force", false, "sign without a question")
	o.add(c)
	return c
}

func (a *app) sign(who string, data []byte, out string, force bool, o consent) error {
	ctx, stop := interruptible()
	defer stop()
	d, err := a.desk()
	if err != nil {
		return err
	}
	list, err := txns.Unsigned(data)
	if err != nil {
		return err
	}
	address, key, err := d.signer(ctx, who)
	if err != nil {
		return err
	}
	if err := d.show(ctx, list); err != nil {
		return err
	}
	foreign := false
	for i, t := range list {
		if from := t.Txn().Sender; from != address {
			foreign = true
			d.note("%s", alarm(fmt.Sprintf("Transaction %d is from %s. The key of %s signs for it only if it was rekeyed to that.", i+1, d.account(from), d.account(address))))
		}
	}
	if err := o.allow(list); err != nil {
		return err
	}
	if _, err := txns.Groups(list); err != nil {
		d.note("Other transactions belong to these: %v", err)
	}
	what := "Sign this as " + d.account(address) + "?"
	if len(list) > 1 {
		what = fmt.Sprintf("Sign these %d transactions as %s?", len(list), d.account(address))
	}
	what += d.gist(ctx, list)
	if foreign {
		what += "\nNot all of them are from this account."
	}
	if err := d.consents(force, "--force", what); err != nil {
		return err
	}
	var file []byte
	rows := make([]signedRow, len(list))
	for i, t := range list {
		s, err := t.Sign(key)
		if err != nil {
			return err
		}
		file = append(file, s.Bytes()...)
		rows[i] = signedRow{s.ID(), base64.StdEncoding.EncodeToString(s.Bytes())}
	}
	if out == "" {
		return a.json(rows)
	}
	if err := os.WriteFile(out, file, 0o644); err != nil {
		return err
	}
	path, err := filepath.Abs(out)
	fmt.Fprintf(a.out, "Signed transaction written to %s\n", path)
	return err
}

// signedRow is the form in which sign gives a transaction to send.
type signedRow struct {
	ID      string `json:"transaction_id"`
	Content string `json:"content"`
}

func (a *app) sendCommand() *cobra.Command {
	var name string
	var from given
	var o consent
	c := &cobra.Command{
		Use: "send [flags]", Short: "Send signed transactions",
		Long: "Sends signed transactions of a file, of the option --transaction, or of tealgokit task sign in a\n" +
			"pipe. Transactions of one group go together.",
		Args: noArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := oneOf("'--network' / '-n'", name, networks...); err != nil {
				return err // before it waits for the input
			}
			var data []byte
			var err error
			switch {
			case from.file != "" || from.text != "":
				data, err = from.read(c)
			case !isatty.IsTerminal(os.Stdin.Fd()):
				data, err = piped(os.Stdin)
			default:
				err = errors.New("name a file with --file, or one signed transaction in base64 with --transaction, or pipe the output of tealgokit task sign to this command")
			}
			if err != nil {
				return err
			}
			return a.send(data, name, o)
		},
	}
	from.add(c, "signed")
	networkFlag(c, &name)
	c.Flags().BoolVar(&o.yes, "yes", false, yesFlag)
	o.add(c)
	return c
}

// piped reads what sign wrote.
func piped(in io.Reader) ([]byte, error) {
	text, err := io.ReadAll(io.LimitReader(in, 64<<20))
	if err != nil {
		return nil, err
	}
	var rows []signedRow
	if json.Unmarshal(text, &rows) != nil || len(rows) == 0 {
		return nil, errors.New("there is no --file and no --transaction, and the input is not the output of tealgokit task sign")
	}
	var data []byte
	for i, row := range rows {
		one, err := base64.StdEncoding.DecodeString(row.Content)
		if err != nil {
			return nil, fmt.Errorf("transaction %d of the input is not in base64", i+1)
		}
		data = append(data, one...)
	}
	return data, nil
}

func (a *app) send(data []byte, name string, o consent) error {
	ctx, stop := interruptible()
	defer stop()
	list, err := txns.Signed(data)
	if err != nil {
		return err
	}
	groups, err := txns.Groups(list)
	if err != nil {
		return err
	}
	d, err := a.desk()
	if err != nil {
		return err
	}
	if err := d.online(ctx, name); err != nil {
		return err
	}
	closes, public := false, false
	for i, t := range list {
		if hash := t.Txn().GenesisHash; hash != d.net.Genesis {
			return fmt.Errorf("transaction %d is for %s, not for %s. Nothing was sent", i+1, cmp.Or(d.words(ctx).Network(hash), "another network"), networkTitle(d.net.Name))
		}
		if err := t.Verify(); err != nil {
			return fmt.Errorf("transaction %d: %w. Nothing was sent", i+1, err)
		}
		closes, public = closes || t.Closes(), public || network.OnMainNet(t.Txn())
	}
	if public || closes || o.allow(list) != nil {
		if err := d.show(ctx, list); err != nil {
			return err
		}
		if err := o.allow(list); err != nil {
			return err
		}
		if err := d.consents(o.yes, "--yes", d.question(ctx, list)); err != nil {
			return err
		}
	}
	for i, g := range groups {
		if len(groups) > 1 {
			fmt.Fprintf(a.out, "\nSending %d/%d\n", i+1, len(groups))
		}
		if err := d.submit(ctx, g, false); err != nil {
			if i > 0 {
				err = fmt.Errorf("%w\nThe first %d were sent", err, i)
			}
			return err
		}
		for _, t := range g {
			fmt.Fprintf(a.out, "Transaction successfully sent with txid: %s\nCheck transaction status at: %s\n", t.ID(), d.link("transaction", t.ID()))
		}
	}
	return nil
}
