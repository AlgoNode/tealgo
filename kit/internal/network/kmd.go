package network

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"

	"github.com/algorand/go-algorand-sdk/v2/client/kmd"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/AlgoNode/tealgo/kit/internal/keys"
)

// Deployer is the wallet of KMD whose first account deploys on a local network.
// AlgoKit makes and uses the same one.
const Deployer = "DEPLOYER"

// wallets opens the KMD of a local network, which has the port after that of
// algod.
func (n *Network) wallets() (client kmd.Client, err error) {
	if !n.Here() {
		return client, errors.New("only a network on this machine has a KMD with accounts to take")
	}
	at, err := url.Parse(n.URL)
	if err != nil {
		return client, err
	}
	port := n.get("KMD_PORT")
	if port == "" {
		p, err := strconv.Atoi(at.Port())
		if err != nil {
			return client, errors.New("there is no KMD_PORT")
		}
		port = strconv.Itoa(p + 1)
	}
	return kmd.MakeClient("http://"+net.JoinHostPort(at.Hostname(), port), cmp.Or(n.get("KMD_TOKEN"), n.get("ALGOD_TOKEN")))
}

// ErrNoWallet is the error if the local network has no wallet of that name yet.
var ErrNoWallet = errors.New("the wallet is not there yet")

// Account returns the key of the first account of a wallet without a password.
func (n *Network) Account(wallet string) (key keys.Key, err error) {
	client, err := n.wallets()
	if err != nil {
		return key, err
	}
	all, err := client.ListWallets()
	if err != nil {
		return key, fmt.Errorf("no answer from KMD: %w", Plain(err))
	}
	for _, w := range all.Wallets {
		if w.Name != wallet {
			continue
		}
		open, err := client.InitWalletHandle(w.ID, "")
		if err != nil {
			return key, fmt.Errorf("the wallet %s has a password", wallet)
		}
		defer client.ReleaseWalletHandle(open.WalletHandleToken)
		list, err := client.ListKeys(open.WalletHandleToken)
		if err != nil {
			return key, err
		}
		if len(list.Addresses) == 0 {
			return key, fmt.Errorf("the wallet %s has no account", wallet)
		}
		exported, err := client.ExportKey(open.WalletHandleToken, "", list.Addresses[0])
		if err != nil {
			return key, err
		}
		return keys.FromPrivate(exported.PrivateKey)
	}
	return key, ErrNoWallet
}

// NewAccount makes a wallet with one account and moves an amount there from the
// richest account that KMD has.
func (n *Network) NewAccount(ctx context.Context, wallet string, amount uint64) (key keys.Key, err error) {
	client, err := n.wallets()
	if err != nil {
		return key, err
	}
	made, err := client.CreateWallet(wallet, "", kmd.DefaultWalletDriver, types.MasterDerivationKey{})
	if err != nil {
		return key, err
	}
	open, err := client.InitWalletHandle(made.Wallet.ID, "")
	if err != nil {
		return key, err
	}
	defer client.ReleaseWalletHandle(open.WalletHandleToken)
	if _, err := client.GenerateKey(open.WalletHandleToken); err != nil {
		return key, err
	}
	if key, err = n.Account(wallet); err != nil {
		return key, err
	}
	return key, n.Fund(ctx, key.Address(), amount)
}

// Fund pays from the richest account that KMD has.
func (n *Network) Fund(ctx context.Context, to types.Address, amount uint64) error {
	client, err := n.wallets()
	if err != nil {
		return err
	}
	all, err := client.ListWallets()
	if err != nil {
		return err
	}
	var from, handle string
	var most uint64
	for _, w := range all.Wallets {
		open, err := client.InitWalletHandle(w.ID, "")
		if err != nil {
			continue // it has a password
		}
		defer client.ReleaseWalletHandle(open.WalletHandleToken)
		list, err := client.ListKeys(open.WalletHandleToken)
		if err != nil {
			return err
		}
		for _, address := range list.Addresses {
			info, err := n.Algod.AccountInformation(address).Exclude([]string{"all"}).Do(ctx)
			if err != nil {
				return err
			}
			if address != to.String() && info.Amount > most {
				from, handle, most = address, open.WalletHandleToken, info.Amount
			}
		}
	}
	if most < amount {
		return errors.New("no account of KMD has enough funds")
	}
	sp, err := n.Params(ctx)
	if err != nil {
		return err
	}
	tx, err := transaction.MakePaymentTxn(from, to.String(), amount, nil, "", sp)
	if err != nil {
		return err
	}
	if err := n.Check(MaxFee, tx); err != nil {
		return err
	}
	signed, err := client.SignTransaction(handle, "", tx)
	if err != nil {
		return err
	}
	id, err := n.Algod.SendRawTransaction(signed.SignedTransaction).Do(ctx)
	if err != nil {
		return err
	}
	_, err = transaction.WaitForConfirmation(n.Algod, id, 20, ctx)
	return err
}
