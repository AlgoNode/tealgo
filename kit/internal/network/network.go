// Package network reads the environment files of a project and connects to the
// network that they name, as AlgoKit does.
package network

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/algod"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/indexer"
	"github.com/algorand/go-algorand-sdk/v2/types"
	"github.com/joho/godotenv"

	"github.com/AlgoNode/tealgo/kit/internal/txns"
)

// The names of networks that need no file.
const (
	Local   = "localnet"
	TestNet = "testnet"
	MainNet = "mainnet"
)

var token = strings.Repeat("a", 64)

// defaults are those of AlgoKit.
var defaults = map[string]map[string]string{
	Local: {
		"ALGOD_SERVER": "http://localhost", "ALGOD_PORT": "4001", "ALGOD_TOKEN": token,
		"INDEXER_SERVER": "http://localhost", "INDEXER_PORT": "8980", "INDEXER_TOKEN": token,
	},
	TestNet: {"ALGOD_SERVER": "https://testnet-api.algonode.cloud", "INDEXER_SERVER": "https://testnet-idx.algonode.cloud"},
	MainNet: {"ALGOD_SERVER": "https://mainnet-api.algonode.cloud", "INDEXER_SERVER": "https://mainnet-idx.algonode.cloud"},
}

// Default is the value of a variable that a network has without a file.
func Default(name, variable string) string { return defaults[name][variable] }

// genesis has the hashes of the public networks.
var genesis = map[string]string{
	"wGHE2Pwdvd7S12BL5FaOP20EGYesN73ktiC1qzkkit8=": MainNet,
	"SGO1GKSzyE7IEPItTxCByw9x8FmnrCDexi9/cOUJOiI=": TestNet,
	"mFgazF+2uRS1tMiL9dsj01hJGySEmPN28B/TjjvpVW0=": "betanet",
}

// Known reports whether a name belongs to a certain network.
func Known(name string) bool {
	return name == Local || slices.Contains(slices.Collect(maps.Values(genesis)), name)
}

// Env returns the variables for a network, or for none if the name is empty: of
// .env.NAME, of .env and the defaults, in this order. What the environment has
// already comes first and is not in the result, so that it can be added to it.
func Env(dir, name string) (map[string]string, error) {
	all := map[string]string{}
	maps.Copy(all, defaults[name])
	files := []string{".env"}
	if name != "" {
		if strings.ContainsAny(name, `/\`) {
			return nil, fmt.Errorf("%q cannot be the name of a network", name)
		}
		files = append(files, ".env."+name)
	}
	for _, file := range files {
		path := filepath.Join(dir, file)
		values, err := godotenv.Read(path)
		if errors.Is(err, fs.ErrNotExist) {
			if file != ".env" && defaults[name] == nil {
				return nil, fmt.Errorf("no such file: %s", path)
			}
			continue
		}
		if err != nil {
			// The text of the error can have a value from the file.
			return nil, fmt.Errorf("%s cannot be read as an environment file", path)
		}
		maps.Copy(all, values)
	}
	maps.DeleteFunc(all, func(name, _ string) bool { _, set := os.LookupEnv(name); return set })
	return all, nil
}

// Network is a network that answers.
type Network struct {
	Name     string // mainnet, testnet or betanet by the hash of its genesis, localnet for one on this machine, else the given name
	Public   bool
	Genesis  types.Digest // of the first answer, for all that follows
	URL      string       // of algod, which can have a secret, so print At
	Protocol string       // the consensus rules
	Algod    *algod.Client
	Indexer  *indexer.Client // or nil
	get      func(string) string
}

// Open connects to algod. The hash of the genesis tells which network it is, and
// a name that contradicts it is an error.
func Open(ctx context.Context, name string, get func(string) string) (*Network, error) {
	n := &Network{Name: name, get: get}
	var err error
	if n.URL, err = n.address("ALGOD"); err != nil {
		return nil, err
	}
	if n.URL == "" {
		return nil, errors.New("there is no ALGOD_SERVER. Name a network, such as localnet, or write the variable to .env.NETWORK")
	}
	if name == Local { // before it gets the token
		if err := near(ctx, n.URL); err != nil {
			return nil, err
		}
	}
	if n.Algod, err = algod.MakeClient(n.URL, get("ALGOD_TOKEN")); err != nil {
		return nil, err
	}
	at, err := n.address("INDEXER")
	if err != nil {
		return nil, err
	}
	if at != "" {
		if n.Indexer, err = indexer.MakeClient(at, get("INDEXER_TOKEN")); err != nil {
			return nil, err
		}
	}
	sp, err := n.Algod.SuggestedParams().Do(ctx)
	if err != nil {
		if text := Plain(err).Error(); strings.HasPrefix(text, "HTTP 401") || strings.HasPrefix(text, "HTTP 403") {
			return nil, fmt.Errorf("%s refuses the call, look at ALGOD_TOKEN: %s", n.At(), text)
		}
		if name == Local {
			return nil, fmt.Errorf("no answer from %s, see tealgokit localnet start: %w", n.At(), Plain(err))
		}
		return nil, fmt.Errorf("no answer from %s: %w", n.At(), Plain(err))
	}
	if copy(n.Genesis[:], sp.GenesisHash) != len(n.Genesis) || len(sp.GenesisHash) != len(n.Genesis) {
		return nil, fmt.Errorf("%s does not name the genesis of its network", n.At())
	}
	n.Protocol = sp.ConsensusVersion
	real := Named(n.Genesis)
	n.Public = real != ""
	switch {
	case real != "" && Known(name) && name != real:
		return nil, fmt.Errorf("%s is %s and not %s, by the hash of its genesis. Look at ALGOD_SERVER", n.At(), real, name)
	case real != "":
		n.Name = real
	case Known(name) && name != Local:
		return nil, fmt.Errorf("%s is not %s, by the hash of its genesis. Look at ALGOD_SERVER", n.At(), name)
	case name == "" && n.Here():
		n.Name = Local
	case name == "" && Known(sp.GenesisID):
		n.Name = strconv.Quote(sp.GenesisID) // it says so, and it is not
	case name == "":
		n.Name = txns.Text(sp.GenesisID)
	}
	return n, nil
}

// address joins server and port. An error never shows the text, which can have a
// password.
func (n *Network) address(of string) (string, error) {
	server, port := n.get(of+"_SERVER"), n.get(of+"_PORT")
	if server == "" {
		return "", nil
	}
	at, err := url.Parse(server)
	if err != nil || at.Host == "" || at.Scheme != "http" && at.Scheme != "https" {
		return "", fmt.Errorf("%s_SERVER is no address such as http://localhost", of)
	}
	if port != "" {
		at.Host = net.JoinHostPort(at.Hostname(), port)
	}
	return strings.TrimSuffix(at.String(), "/"), nil
}

// At is the address of algod without what can be secret: user, path and query.
func (n *Network) At() string { return At(n.URL) }

// At is an address without what can be a secret.
func At(server string) string {
	at, err := url.Parse(server)
	if err != nil {
		return ""
	}
	return at.Scheme + "://" + at.Host
}

// Plain takes the address out of an error of a call, and the line end that some
// servers write behind their text.
func Plain(err error) error {
	var failed *url.Error
	if errors.As(err, &failed) {
		return failed.Err
	}
	if err == nil {
		return nil
	}
	if text := err.Error(); text != strings.TrimSpace(text) {
		return errors.New(strings.TrimSpace(text))
	}
	return err
}

// Here reports whether algod runs on this machine and is of no public network.
func (n *Network) Here() bool {
	at, err := url.Parse(n.URL)
	if err != nil || n.Public {
		return false
	}
	ip := net.ParseIP(at.Hostname())
	return at.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
}
