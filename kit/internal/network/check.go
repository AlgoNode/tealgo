package network

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/AlgoNode/tealgo/kit/internal/txns"
)

// Window is how many rounds a transaction can wait. It is short, because nobody
// knows during that time whether it arrives.
const Window = 100

// The most that a transaction may cost, in microAlgos. The node names the fee, so
// it cannot name the limit. A call pays for up to 272 transactions.
const (
	MaxFee     = 100_000
	MaxCallFee = 500_000
)

// Params asks the node for the values of a new transaction. The genesis has to be
// the one of the first answer, because the network was named after that.
func (n *Network) Params(ctx context.Context) (types.SuggestedParams, error) {
	sp, err := n.Algod.SuggestedParams().Do(ctx)
	if err != nil {
		return sp, err
	}
	if string(sp.GenesisHash) != string(n.Genesis[:]) {
		return sp, fmt.Errorf("%s said first that it is %s, and now that it is another network. Nothing was sent. Do not use this server", n.At(), n.Name)
	}
	if sp.MinFee > MaxFee {
		return sp, busy(sp.MinFee)
	}
	sp.LastRoundValid = sp.FirstRoundValid + Window
	return sp, nil
}

func busy(fee uint64) error {
	return fmt.Errorf("the network is busy and asks for a fee of %s. Try again later", txns.Algos(fee))
}

// Check looks at transactions before they are signed: each is for this network,
// and no fee is above a limit, which is MaxFee or MaxCallFee.
func (n *Network) Check(limit uint64, all ...types.Transaction) error {
	for _, tx := range all {
		if tx.GenesisHash != n.Genesis {
			return fmt.Errorf("a transaction is for another network than %s, so nothing was signed", n.Name)
		}
		if uint64(tx.Fee) > limit {
			return busy(uint64(tx.Fee))
		}
	}
	return nil
}

// OnMainNet reports whether one of the transactions counts on MainNet. The bytes
// that are signed say it, and not the node.
func OnMainNet(all ...types.Transaction) bool {
	for _, tx := range all {
		if Named(tx.GenesisHash) == MainNet {
			return true
		}
	}
	return false
}

// shared are the addresses of carriers and of Tailscale, which are no public ones.
var shared = net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// forwarded is the end of the names under which GitHub Codespaces shows a port of
// the codespace to its user.
const forwarded = ".app.github.dev"

// near reports whether an address can be that of a local network: this machine, a
// private address, the name of a container, or a name for one of those. A name
// that nobody knows is no error here, because the call to it fails.
func near(ctx context.Context, address string) error {
	at, err := url.Parse(address)
	if err != nil {
		return errors.New("this is no address")
	}
	private := func(ip net.IP) bool {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || shared.Contains(ip)
	}
	host := strings.ToLower(strings.TrimSuffix(at.Hostname(), "."))
	if ip := net.ParseIP(host); ip != nil {
		if private(ip) {
			return nil
		}
	} else if !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, forwarded) {
		return nil
	} else {
		found, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		public := false
		for _, one := range found {
			public = public || !private(one.IP)
		}
		if err != nil || !public {
			return nil
		}
	}
	return fmt.Errorf("%s://%s is no address of this machine or of a private network, so it is not localnet. Forward its port to localhost, or give the network a name of its own with a file .env.NAME", at.Scheme, at.Host)
}
