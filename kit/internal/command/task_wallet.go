package command

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/algorand/go-algorand-sdk/v2/types"
	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/kit/internal/keys"
	"github.com/AlgoNode/tealgo/kit/internal/txns"
)

func (a *app) walletCommand() *cobra.Command {
	var address string
	var words, force bool
	add := &cobra.Command{
		Use: "add [flags] ALIAS_NAME", Short: "Store an address, and its key if you want, under an alias", Args: exactly("ALIAS_NAME"),
		RunE: func(c *cobra.Command, args []string) error {
			if err := required(c, "address"); err != nil {
				return err
			}
			return a.addAlias(args[0], address, words, force)
		},
	}
	add.Flags().StringVarP(&address, "address", "a", "", "`ADDRESS` of the account [required]")
	add.Flags().BoolVarP(&words, "mnemonic", "m", false, "ask for the mnemonic with hidden input, and store the key")
	add.Flags().BoolVarP(&force, "force", "f", false, "replace an alias without a question")

	get := &cobra.Command{
		Use: "get [flags] ALIAS", Short: "Show the address of an alias", Args: exactly("ALIAS"),
		RunE: func(_ *cobra.Command, args []string) error {
			one, err := a.alias(args[0])
			if err != nil {
				return err
			}
			more := ""
			if one.Signs {
				more = " (with its private key)"
			}
			fmt.Fprintf(a.out, "Address for alias `%s`: %s%s\n", one.Name, one.Address, more)
			return nil
		},
	}
	list := &cobra.Command{
		Use: "list [flags]", Short: "List all aliases", Args: noArgs,
		RunE: func(*cobra.Command, []string) error { return a.listAliases() },
	}
	var sure bool
	remove := &cobra.Command{
		Use: "remove [flags] ALIAS", Short: "Remove an alias and its key", Args: exactly("ALIAS"),
		RunE: func(_ *cobra.Command, args []string) error {
			one, err := a.alias(args[0])
			if err != nil {
				return err
			}
			if err := a.removeAliases(sure, "Remove the alias "+one.Name+"?", one); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "Alias `%s` removed successfully.\n", one.Name)
			return nil
		},
	}
	remove.Flags().BoolVarP(&sure, "force", "f", false, "remove it without a question")
	reset := &cobra.Command{
		Use: "reset [flags]", Short: "Remove all aliases and their keys", Args: noArgs,
		RunE: func(*cobra.Command, []string) error {
			ring, err := a.ring()
			if err != nil {
				return err
			}
			all, err := ring.List()
			if err != nil {
				return err
			}
			if len(all) == 0 {
				a.note("Warning: No aliases available to reset.")
				return nil
			}
			if err := a.removeAliases(sure, fmt.Sprintf("Remove all %d aliases?", len(all)), all...); err != nil {
				return err
			}
			fmt.Fprintln(a.out, "All aliases have been cleared.")
			return nil
		},
	}
	reset.Flags().BoolVarP(&sure, "force", "f", false, "remove them without a question")
	return group("wallet", "Keep short aliases for addresses and accounts", add, get, list, a.backupCommand(), remove, reset)
}

// alias finds an account with a look at the key store.
func (a *app) alias(name string) (one keys.Account, err error) {
	ring, err := a.ring()
	if err != nil {
		return one, err
	}
	if one, err = ring.Find(name); errors.Is(err, keys.ErrNoAccount) {
		return one, fmt.Errorf("Alias `%s` does not exist.", txns.Text(name))
	} else if err != nil {
		return one, err
	}
	_, err = ring.Key(name)
	if one.Signs = err == nil; errors.Is(err, keys.ErrNoKey) {
		err = nil
	}
	return one, err
}

func (a *app) listAliases() error {
	ring, err := a.ring()
	if err != nil {
		return err
	}
	all, err := ring.List()
	if err != nil {
		return err
	}
	if len(all) == 0 {
		fmt.Fprintln(a.out, "You don't have any aliases stored yet. Create one using `tealgokit task wallet add`.")
		return nil
	}
	type row struct {
		Alias   string `json:"alias"`
		Address string `json:"address"`
		Key     bool   `json:"has_private_key"`
	}
	rows := make([]row, len(all))
	for i, one := range all {
		rows[i] = row{one.Name, one.Address.String(), one.Signs}
	}
	return a.json(rows)
}

// json writes a value as AlgoKit does.
func (a *app) json(v any) error {
	e := json.NewEncoder(a.out)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

func (a *app) addAlias(name, text string, words, force bool) error {
	address, err := types.DecodeAddress(text)
	if err != nil {
		return fmt.Errorf("`%s` is an invalid account address", txns.Text(text))
	}
	var key keys.Key
	if words {
		secret, err := a.secret("Mnemonic, 25 words")
		if err != nil {
			return err
		}
		if key, err = keys.FromMnemonic(secret); err != nil {
			return err
		}
		if key.Address() != address {
			return fmt.Errorf("this mnemonic is that of %s, not of %s. If the account was rekeyed, store the key under an alias of its own. The commands find it when they sign", key.Address(), address)
		}
	}
	return a.storeAlias(name, address, key, force)
}

// storeAlias adds an alias, or replaces one after a question.
func (a *app) storeAlias(name string, address types.Address, key keys.Key, force bool) error {
	ring, err := a.ring()
	if err != nil {
		return err
	}
	err = ring.Add(name, address, key)
	if errors.Is(err, keys.ErrTaken) {
		var old keys.Account
		if old, err = a.alias(name); err != nil {
			return err
		}
		var before keys.Key
		if old.Signs {
			if before, err = ring.Key(name); err != nil {
				return err
			}
		}
		if err := a.removeAliases(force, "Alias "+name+" exists. Replace it?", old); err != nil {
			return err
		}
		if err = ring.Add(name, address, key); err != nil {
			err = errors.Join(err, ring.Add(name, old.Address, before)) // as it was
		}
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Alias '%s' added successfully.\n", name)
	return nil
}

// leaving is the end of a question that removes aliases: which keys are lost.
func leaving(all ...keys.Account) (text string) {
	for _, one := range all {
		if one.Signs {
			text += fmt.Sprintf("\nThe key of %s leaves the key store, unless another alias has it. Without a copy of its mnemonic the account is lost. tealgokit task wallet backup %s shows it.", one.Address, one.Name)
		}
	}
	return text
}

// removeAliases asks and says which keys are lost.
func (a *app) removeAliases(force bool, question string, all ...keys.Account) error {
	ring, err := a.ring()
	if err != nil {
		return err
	}
	if err := a.consents(force, "--force", question+leaving(all...)); err != nil {
		return err
	}
	for _, one := range all {
		if err := ring.Remove(one.Name); err != nil {
			return err
		}
	}
	return nil
}
