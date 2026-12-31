package command

import (
	"fmt"
	"slices"
	"strings"

	"github.com/cli/browser"
	"github.com/spf13/cobra"
)

var networks = []string{"localnet", "testnet", "mainnet"}

// explorer is the address of Lora. The name of a network follows.
const explorer = "https://lora.algokit.io/"

func exploreCommand(a *app) *cobra.Command {
	return &cobra.Command{
		Use: "explore [" + strings.Join(networks, "|") + "]", Short: "Show a network in the explorer Lora", ValidArgs: networks,
		Args: func(c *cobra.Command, args []string) error {
			if len(args) > 1 {
				return noArgs(c, args[1:])
			}
			if len(args) == 1 && !slices.Contains(networks, args[0]) {
				return wrong("Invalid value: '%s' is not one of '%s'.", args[0], strings.Join(networks, "', '"))
			}
			return nil
		},
		RunE: func(_ *cobra.Command, args []string) error { return a.explore(append(args, networks[0])[0]) },
	}
}

func (a *app) explore(network string) error {
	url := explorer + network
	fmt.Fprintln(a.out, url)
	if network == networks[0] {
		a.note("Lora looks for a local network at the ports of AlgoKit, so not at those of --port-offset.")
	}
	browser.Stdout, browser.Stderr = a.err, a.err
	if err := browser.OpenURL(url); err != nil {
		return fmt.Errorf("cannot open a browser: %w", err)
	}
	return nil
}
