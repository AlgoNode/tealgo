// Package devnode finds the program algod, runs it as a private network with
// one node, and tells if a node is too old for AVM 14. The packages tealtest and
// tealgokit share it.
package devnode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/algod"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
)

// protocols has the consensus rules for each program version.
var protocols = map[int]string{
	13: "https://github.com/algorandfoundation/specs/tree/73c43b4a9699390884c51e2a9598d49e28373d10", // v43
	14: "future",
}

// Protocol names the consensus rules for a program version, or is empty.
func Protocol(version int) string { return protocols[version] }

// Find returns the program to run: the one that TEALGO_ALGOD names, or else the
// one that node.sh got, or else the one on the path. That of node.sh comes before
// the path, since an algod there is often the release for MainNet.
func Find() (string, error) {
	if name := os.Getenv("TEALGO_ALGOD"); name != "" {
		return exec.LookPath(name)
	}
	if home, err := os.UserHomeDir(); err == nil {
		if program, err := exec.LookPath(filepath.Join(home, ".cache", "tealgo", "algod")); err == nil {
			return program, nil
		}
	}
	return exec.LookPath("algod")
}

// Node is a running private network. The faucet has its funds.
type Node struct {
	Algod      *algod.Client
	URL, Token string
	Faucet     crypto.Account
	Stop       func() // can be called more than once
}

// Run starts a program in an empty directory with the consensus rules for a
// program version. The node makes a block for every group at once, listens on
// this machine only and looks for no peers. A transport turns the developer
// API on and carries all calls of the client.
func Run(program, dir string, version int, transport http.RoundTripper) (*Node, error) {
	n := &Node{Faucet: crypto.GenerateAccount()}
	pool, sink := crypto.GenerateAccount(), crypto.GenerateAccount()
	type grant struct {
		Addr  string         `json:"addr"`
		State map[string]any `json:"state"`
	}
	const algos = 1_000_000
	genesis := map[string]any{
		"id": "v1", "network": "tealtest", "proto": protocols[version], "devmode": true,
		"rwd": pool.Address.String(), "fees": sink.Address.String(),
		"alloc": []grant{
			{n.Faucet.Address.String(), map[string]any{"algo": 9_000_000_000 * algos}},
			{pool.Address.String(), map[string]any{"algo": algos, "onl": 2}},
			{sink.Address.String(), map[string]any{"algo": algos, "onl": 2}},
		},
	}
	config := map[string]any{"EndpointAddress": "127.0.0.1:0", "DNSBootstrapID": "", "GossipFanout": 0, "EnableDeveloperAPI": transport != nil}
	for file, v := range map[string]any{"genesis.json": genesis, "config.json": config} {
		text, err := json.Marshal(v)
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, file), text, 0o600)
		}
		if err != nil {
			return nil, err
		}
	}
	// The shell stops the node when its input ends, so also after a crash or
	// a timeout of this program.
	cmd := exec.Command("sh", "-c", `"$0" "$@" & read -r _; kill $! && wait $!`, program, "-d", dir, "-t", "false")
	var log strings.Builder
	cmd.Stdout, cmd.Stderr = &log, &log
	cmd.WaitDelay = 20 * time.Second
	var input io.Closer
	input, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		return nil, err
	}
	n.Stop = sync.OnceFunc(func() { input.Close(); cmd.Wait() })
	err = errors.New("no address")
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		address, _ := os.ReadFile(filepath.Join(dir, "algod.net"))
		token, _ := os.ReadFile(filepath.Join(dir, "algod.token"))
		if len(address) == 0 || len(token) == 0 {
			continue
		}
		n.URL, n.Token = "http://"+strings.TrimSpace(string(address)), strings.TrimSpace(string(token))
		if n.Algod, err = algod.MakeClientWithTransport(n.URL, n.Token, nil, transport); err != nil {
			break
		}
		if _, err = n.Algod.Status().Do(context.Background()); err == nil {
			return n, nil
		}
	}
	n.Stop()
	return nil, fmt.Errorf("%s did not start: %w\n%s", program, err, log.String())
}
