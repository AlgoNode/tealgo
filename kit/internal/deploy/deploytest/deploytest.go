// Package deploytest stands between a deployment and a node of a test: an
// indexer that reads the blocks of the node, and a gate before algod that writes
// down every request and can fail or pretend to be MainNet.
package deploytest

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/algod"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// Indexer answers what a deployment asks, from the blocks of a node. It gives
// one transaction at a time, so that whoever asks has to follow the pages.
type Indexer struct {
	URL string

	mu     sync.Mutex
	behind uint64
}

// Behind makes it miss the last rounds.
func (x *Indexer) Behind(rounds uint64) { x.mu.Lock(); x.behind = rounds; x.mu.Unlock() }

func StartIndexer(t testing.TB, node *algod.Client) *Indexer {
	x := &Indexer{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, err := node.Status().Do(context.Background())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		x.mu.Lock()
		last := status.LastRound - min(x.behind, status.LastRound)
		x.mu.Unlock()
		var answer any
		switch r.URL.Path {
		case "/health":
			answer = models.HealthCheck{Round: last, DbAvailable: true}
		case "/v2/transactions":
			answer, err = search(node, last, r.URL.Query())
		default:
			t.Errorf("the indexer of the test does not know %s", r.URL)
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(answer)
	}))
	t.Cleanup(server.Close)
	x.URL = server.URL
	return x
}

func search(node *algod.Client, last uint64, q url.Values) (found models.TransactionsResponse, err error) {
	prefix, err := base64.StdEncoding.DecodeString(q.Get("note-prefix"))
	if err != nil {
		return found, err
	}
	skip, _ := strconv.Atoi(q.Get("next"))
	found.CurrentRound = last
	n := 0
	for round := uint64(1); round <= last; round++ {
		block, err := node.Block(round).Do(context.Background())
		if err != nil {
			return found, err
		}
		for _, one := range block.Payset {
			tx := one.Txn
			if string(tx.Type) != q.Get("tx-type") || q.Get("address-role") != "sender" || tx.Sender.String() != q.Get("address") || !bytes.HasPrefix(tx.Note, prefix) {
				continue
			}
			if n++; n <= skip {
				continue
			}
			found.NextToken = strconv.Itoa(n)
			found.Transactions = []models.Transaction{{
				Sender: tx.Sender.String(), Note: tx.Note, ConfirmedRound: round, Type: string(tx.Type),
				CreatedApplicationIndex: uint64(one.ApplyData.ApplicationID),
				ApplicationTransaction: models.TransactionApplication{
					ApplicationId: uint64(tx.ApplicationID),
					OnCompletion:  map[types.OnCompletion]string{types.NoOpOC: "noop", types.UpdateApplicationOC: "update", types.DeleteApplicationOC: "delete"}[tx.OnCompletion],
				},
			}}
			return found, nil
		}
	}
	return found, nil
}

// Genesis has the hashes of the public networks.
var Genesis = map[string]string{
	"mainnet": "wGHE2Pwdvd7S12BL5FaOP20EGYesN73ktiC1qzkkit8=",
	"testnet": "SGO1GKSzyE7IEPItTxCByw9x8FmnrCDexi9/cOUJOiI=",
}

// Gate is algod as a deployment sees it.
type Gate struct {
	URL string

	mu      sync.Mutex
	network string
	leases  map[string]string // of the transactions that it took itself, or nil
	taken   []types.SignedTxn
	change  func(n int, params map[string]any)
	asked   int
	fail    func(n int) (forward bool, status int)
	sent    int
	log     bytes.Buffer
	last    string // the answer of the last simulation, or that of an empty group
}

// Pretend makes it a public network. It then takes no transaction, and gives the
// answer of the last simulation again.
func (g *Gate) Pretend(network string) {
	g.mu.Lock()
	g.network, g.leases = network, nil
	g.mu.Unlock()
}

// Take makes the public network of Pretend take transactions: it looks only at
// their leases, as the ledger does. Fail also counts for them.
func (g *Gate) Take() { g.mu.Lock(); g.leases, g.taken = map[string]string{}, nil; g.mu.Unlock() }

// Taken are the transactions that Take took.
func (g *Gate) Taken() []types.SignedTxn {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.taken)
}

// ledger answers for the network of Take.
func (g *Gate) ledger(w http.ResponseWriter, r *http.Request, body []byte, n int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.Method == http.MethodGet {
		id := path.Base(r.URL.Path)
		for _, one := range g.taken {
			if crypto.TransactionIDString(one.Txn) == id {
				w.Header().Set("Content-Type", "application/msgpack")
				w.Write(msgpack.Encode(models.PendingTransactionResponse{ConfirmedRound: 1, AssetIndex: 1, Transaction: one}))
				return
			}
		}
		http.NotFound(w, r)
		return
	}
	forward, status := true, 0
	if g.fail != nil {
		forward, status = g.fail(n)
	}
	d := msgpack.NewLenientDecoder(bytes.NewReader(body))
	id := ""
	for forward {
		var one types.SignedTxn
		if d.Decode(&one) != nil || one.Txn.Type == "" {
			break
		}
		id = crypto.TransactionIDString(one.Txn)
		lease := fmt.Sprintf("%s %x", one.Txn.Sender, one.Txn.Lease)
		if one.Txn.Lease != ([32]byte{}) && g.leases[lease] != "" {
			message := fmt.Sprintf("TransactionPool.Remember: transaction %s: transaction %s using an overlapping lease", id, id)
			if g.leases[lease] == id {
				message = "TransactionPool.Remember: transaction already in ledger: " + id
			}
			http.Error(w, `{"message":"`+message+`"}`, http.StatusBadRequest)
			return
		}
		g.leases[lease], g.taken = id, append(g.taken, one)
	}
	if status != 0 {
		http.Error(w, "the gate of the test", status)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"txId": id})
}

// Params changes the nth answer about the values of a new transaction, as a
// hostile node would.
func (g *Gate) Params(change func(n int, params map[string]any)) {
	g.mu.Lock()
	g.change, g.asked = change, 0
	g.mu.Unlock()
}

// Fail decides about the nth group that arrives: whether the node gets it, and
// the status of the answer if it is not zero.
func (g *Gate) Fail(how func(n int) (forward bool, status int)) {
	g.mu.Lock()
	g.fail, g.sent = how, 0
	g.mu.Unlock()
}

// Sent is how many groups arrived since the last call of Fail or of this.
func (g *Gate) Sent() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := g.sent
	g.sent = 0
	return n
}

// Log is all that the gate received.
func (g *Gate) Log() string { g.mu.Lock(); defer g.mu.Unlock(); return g.log.String() }

func StartGate(t testing.TB, node string) *Gate {
	at, err := url.Parse(node)
	if err != nil {
		t.Fatal(err)
	}
	g := &Gate{last: `{"last-round":1,"version":2,"txn-groups":[{"txn-results":[]}]}`}
	proxy := httputil.NewSingleHostReverseProxy(at)
	proxy.ModifyResponse = func(r *http.Response) error {
		g.mu.Lock()
		network, change := g.network, g.change
		if r.Request.URL.Path == "/v2/transactions/params" {
			g.asked++
		}
		n := g.asked
		g.mu.Unlock()
		if network == "" && strings.HasSuffix(r.Request.URL.Path, "/simulate") && r.StatusCode == http.StatusOK {
			text, err := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(text))
			g.mu.Lock()
			g.last = string(text)
			g.mu.Unlock()
			return err
		}
		if network == "" && change == nil || r.Request.URL.Path != "/v2/transactions/params" {
			return nil
		}
		var params map[string]any
		if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
			return err
		}
		if network != "" {
			params["genesis-hash"], params["genesis-id"] = Genesis[network], network+"-v1.0"
		}
		if change != nil {
			change(n, params)
		}
		text, err := json.Marshal(params)
		r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(text)), int64(len(text))
		r.Header.Set("Content-Length", strconv.Itoa(len(text)))
		return err
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.Header.Del("Accept-Encoding") // so that the gate can read the answer
		g.mu.Lock()
		g.log.WriteString(r.Method + " " + r.URL.String() + "\n")
		g.log.Write(body)
		network, last, fail, sends := g.network, g.last, g.fail, r.Method == http.MethodPost && r.URL.Path == "/v2/transactions"
		if sends {
			g.sent++
		}
		n := g.sent
		g.mu.Unlock()
		g.mu.Lock()
		takes := g.leases != nil
		g.mu.Unlock()
		switch {
		case takes && (sends || strings.HasPrefix(r.URL.Path, "/v2/transactions/pending/")):
			g.ledger(w, r, body, n)
		case sends && network != "":
			http.Error(w, "this is a test, not "+network, http.StatusBadRequest)
		case network != "" && strings.HasSuffix(r.URL.Path, "/simulate"):
			io.WriteString(w, last)
		case sends && fail != nil:
			forward, status := fail(n)
			if status == 0 {
				proxy.ServeHTTP(w, r)
				return
			}
			if forward {
				proxy.ServeHTTP(httptest.NewRecorder(), r)
			}
			http.Error(w, "the gate of the test", status)
		default:
			proxy.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(server.Close)
	g.URL = server.URL
	return g
}

// Locked is the minimum balance of an account and its number of applications.
func Locked(t testing.TB, node *algod.Client, who types.Address) (balance, apps uint64) {
	t.Helper()
	a, err := node.AccountInformation(who.String()).Do(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return a.MinBalance, a.TotalCreatedApps
}

// Holds is what the account of an application has.
func Holds(t testing.TB, node *algod.Client, app uint64) uint64 {
	t.Helper()
	a, err := node.AccountInformation(crypto.GetApplicationAddress(app).String()).Do(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return a.Amount
}
