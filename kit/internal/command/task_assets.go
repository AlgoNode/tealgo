package command

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"slices"
	"strconv"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/common"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/kit/internal/txns"
)

const maxGroup = 16

func (a *app) transferCommand() *cobra.Command {
	var from, to, name string
	var asset, amount uint64
	var whole bool
	var o consent
	c := &cobra.Command{
		Use: "transfer [flags]", Short: "Send Algos or units of an asset to another account", Args: noArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := required(c, "sender", "receiver", "amount"); err != nil {
				return err
			}
			ctx, stop := interruptible()
			defer stop()
			return a.transfer(ctx, from, to, name, asset, amount, whole, o)
		},
	}
	f := c.Flags()
	f.StringVarP(&from, "sender", "s", "", "`ADDRESS` or alias of the sender [required]")
	f.StringVarP(&to, "receiver", "r", "", "`ADDRESS` or alias of the receiver [required]")
	f.Uint64Var(&asset, "asset", 0, "`ID` of the asset, 0 for Algos")
	f.Uint64Var(&asset, "id", 0, "the same")
	f.Uint64VarP(&amount, "amount", "a", 0, "`AMOUNT` in the smallest unit, such as microALGO [required]")
	f.BoolVar(&whole, "whole-units", false, "the amount is in whole Algos or units")
	networkFlag(c, &name)
	o.ask(c)
	return c
}

func (a *app) transfer(ctx context.Context, from, to, name string, asset, amount uint64, whole bool, o consent) error {
	d, err := a.desk()
	if err != nil {
		return err
	}
	receiver, err := d.find(to)
	if err != nil {
		return err
	}
	if _, err := d.find(from); err != nil {
		return err
	}
	if err := d.online(ctx, name); err != nil {
		return err
	}
	decimals, err := d.decimals(ctx, asset)
	if err != nil {
		return err
	}
	if whole {
		for range decimals {
			high, low := bits.Mul64(amount, 10)
			if high != 0 {
				return errors.New("the amount is too large")
			}
			amount = low
		}
	}
	if asset != 0 {
		if held, err := d.holding(ctx, receiver, asset); err != nil {
			return err
		} else if held == nil {
			return fmt.Errorf("%s has not opted in to asset %d, so it cannot receive it. tealgokit task opt-in does that", d.account(receiver), asset)
		}
	}
	sender, key, err := d.signer(ctx, from)
	if err != nil {
		return err
	}
	sp, err := d.net.Params(ctx)
	if err != nil {
		return failure(err)
	}
	tx, err := moves(sender.String(), receiver.String(), asset, amount, sp)
	if err != nil {
		return err
	}
	tx.Lease = d.lease(o.again, tx)
	signed, err := d.propose(ctx, key, o, tx)
	if err != nil {
		return err
	}
	if err := d.submit(ctx, signed, true); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Successfully performed transfer. See details at %s\n", d.link("transaction", signed[0].ID()))
	return nil
}

// decimals of an asset, or of Algos if it is 0.
func (d *desk) decimals(ctx context.Context, asset uint64) (uint32, error) {
	if asset == 0 {
		return 6, nil
	}
	p, err := d.asset(ctx, asset)
	if err != nil {
		return 0, err
	}
	if p == nil {
		return 0, fmt.Errorf("there is no asset %d on %s", asset, networkTitle(d.net.Name))
	}
	return p.decimals, nil
}

// moves makes a payment, or a transfer of an asset if it is not 0.
func moves(from, to string, asset, amount uint64, sp types.SuggestedParams) (types.Transaction, error) {
	if asset == 0 {
		return transaction.MakePaymentTxn(from, to, amount, nil, "", sp)
	}
	return transaction.MakeAssetTransferTxn(from, to, amount, nil, sp, "", asset)
}

// holding returns what an account has of an asset, or nil if it has not opted in.
func (d *desk) holding(ctx context.Context, address types.Address, asset uint64) (*models.AssetHolding, error) {
	got, err := d.net.Algod.AccountAssetInformation(address.String(), asset).Do(ctx)
	if absent := (common.NotFound{}); errors.As(err, &absent) {
		return nil, nil
	}
	return &got.AssetHolding, failure(err)
}

// ids reads the asset IDs of a call, each once.
func ids(args []string) (all []uint64, err error) {
	for _, arg := range args {
		id, err := strconv.ParseUint(arg, 10, 64)
		if err != nil || id == 0 {
			return nil, wrong("Invalid value for 'ASSET_IDS': '%s' is not the ID of an asset.", arg)
		}
		if !slices.Contains(all, id) {
			all = append(all, id)
		}
	}
	return all, nil
}

func (a *app) optInCommand() *cobra.Command {
	var who, name string
	var o consent
	c := &cobra.Command{
		Use: "opt-in [flags] ASSET_IDS...", Short: "Let an account receive assets",
		Long: "Opts the account in to assets, which it needs before it can receive them. Each one raises its\n" +
			"minimum balance by 0.1 ALGO.",
		Args: atLeast("ASSET_IDS..."),
		RunE: func(c *cobra.Command, args []string) error {
			if err := required(c, "account"); err != nil {
				return err
			}
			assets, err := ids(args)
			if err != nil {
				return err
			}
			return a.opt(who, name, o, func(ctx context.Context, d *desk, address types.Address, sp types.SuggestedParams) (txs []types.Transaction, err error) {
				for _, id := range assets {
					if p, err := d.asset(ctx, id); err != nil {
						return nil, err
					} else if p == nil {
						return nil, fmt.Errorf("there is no asset %d on %s", id, networkTitle(d.net.Name))
					}
					held, err := d.holding(ctx, address, id)
					if err != nil {
						return nil, err
					}
					if held != nil {
						d.note("The account has opted in to asset %d already", id)
						continue
					}
					tx, err := transaction.MakeAssetAcceptanceTxn(address.String(), nil, sp, id)
					if err != nil {
						return nil, err
					}
					txs = append(txs, tx)
				}
				return txs, nil
			}, "opt-in")
		},
	}
	c.Flags().StringVarP(&who, "account", "a", "", "`ADDRESS` or alias of the account [required]")
	networkFlag(c, &name)
	o.ask(c)
	return c
}

func (a *app) optOutCommand() *cobra.Command {
	var who, name string
	var every bool
	var o consent
	c := &cobra.Command{
		Use: "opt-out [flags] [ASSET_IDS]...", Short: "Close the holdings of assets that an account has none of",
		Long: "Closes holdings with a balance of zero, which frees 0.1 ALGO of the minimum balance for each.\n" +
			"It asks first.",
		RunE: func(c *cobra.Command, args []string) error {
			if err := required(c, "account"); err != nil {
				return err
			}
			if len(args) == 0 && !every {
				return wrong("asset_ids or --all must be specified")
			}
			if len(args) > 0 && every {
				return wrong("asset_ids and --all exclude each other")
			}
			assets, err := ids(args)
			if err != nil {
				return err
			}
			return a.opt(who, name, o, func(ctx context.Context, d *desk, address types.Address, sp types.SuggestedParams) ([]types.Transaction, error) {
				return d.optOut(ctx, address, sp, assets, every)
			}, "opt-out")
		},
	}
	c.Flags().StringVarP(&who, "account", "a", "", "`ADDRESS` or alias of the account [required]")
	c.Flags().BoolVar(&every, "all", false, "all assets with a balance of zero")
	networkFlag(c, &name)
	o.ask(c)
	return c
}

func (d *desk) optOut(ctx context.Context, address types.Address, sp types.SuggestedParams, assets []uint64, every bool) (txs []types.Transaction, err error) {
	if every {
		for next := ""; ; {
			page, err := d.net.Algod.AccountAssetsInformation(address.String()).Next(next).Do(ctx)
			if err != nil {
				return nil, failure(err)
			}
			for _, one := range page.AssetHoldings {
				if one.AssetHolding.Amount == 0 {
					assets = append(assets, one.AssetHolding.AssetId)
				}
			}
			if next = page.NextToken; next == "" {
				break
			}
		}
	}
	for _, id := range assets {
		p, err := d.asset(ctx, id)
		if err != nil {
			return nil, err
		}
		if p != nil && p.creator == address {
			if every {
				continue
			}
			return nil, fmt.Errorf("the account made asset %d, so it cannot opt out of it", id)
		}
		held, err := d.holding(ctx, address, id)
		switch {
		case err != nil:
			return nil, err
		case held == nil:
			return nil, fmt.Errorf("%s has not opted in to asset %d", d.account(address), id)
		case held.Amount > 0:
			unit, decimals := "", uint32(0)
			if p != nil {
				unit, decimals = p.unit, p.decimals
			}
			return nil, fmt.Errorf("%s has %s %s of asset %d. Transfer them first, because they would be lost", d.account(address), txns.Units(held.Amount, decimals), txns.Text(unit), id)
		}
		// The rest of a holding goes to the creator. If the asset is gone, there
		// is none, and the ledger wants any other account.
		to := types.Address{1}
		if p != nil {
			to = p.creator
		}
		tx, err := transaction.MakeAssetTransferTxn(address.String(), to.String(), 0, nil, sp, to.String(), id)
		if err != nil {
			return nil, err
		}
		txs = append(txs, tx)
	}
	return txs, nil
}

// opt sends the transactions of an opt-in or an opt-out, up to 16 in a group.
func (a *app) opt(who, name string, o consent, plan func(context.Context, *desk, types.Address, types.SuggestedParams) ([]types.Transaction, error), what string) error {
	ctx, stop := interruptible()
	defer stop()
	d, err := a.desk()
	if err != nil {
		return err
	}
	address, err := d.find(who)
	if err != nil {
		return err
	}
	if err := d.online(ctx, name); err != nil {
		return err
	}
	sp, err := d.net.Params(ctx)
	if err != nil {
		return failure(err)
	}
	txs, err := plan(ctx, d, address, sp)
	if err != nil {
		return err
	}
	if len(txs) == 0 {
		a.note("There is nothing to do.")
		return nil
	}
	_, key, err := d.signer(ctx, who)
	if err != nil {
		return err
	}
	for part := range slices.Chunk(txs, maxGroup) {
		sp, err := d.net.Params(ctx) // the part before took its rounds
		if err != nil {
			return failure(err)
		}
		var all []any
		for i := range part {
			part[i].FirstValid, part[i].LastValid = sp.FirstRoundValid, sp.LastRoundValid
			all = append(all, part[i])
		}
		part[0].Lease = d.lease(o.again, all...)
		signed, err := d.propose(ctx, key, o, part...)
		if err != nil {
			return err
		}
		if err := d.submit(ctx, signed, true); err != nil {
			return err
		}
		for _, t := range signed {
			fmt.Fprintf(a.out, "Successfully performed %s of asset %d. See details at %s\n", what, t.Txn().XferAsset, d.link("transaction", t.ID()))
		}
	}
	return nil
}
