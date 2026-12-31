// Package devnodetest has a fake algod for tests of what happens on an old node.
package devnodetest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/crypto"
)

// Units that the program of devnode.Check consumes on two versions of algod.
const (
	Old   = 366 // 5.1.0
	Right = 67
)

// Node answers what devnode.Check asks, as algod 5.1.0 does in a new network with
// the future rules. Each simulated group consumes the units, or it fails.
type Node struct {
	Units     int
	Failure   string
	Simulated atomic.Int32 // groups
}

func (n *Node) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	var answer any
	switch q.URL.Path {
	case "/v2/status":
		answer = map[string]any{"last-round": 0}
	case "/v2/transactions/params":
		answer = map[string]any{"consensus-version": "future", "genesis-hash": make([]byte, 32), "genesis-id": "v1", "min-fee": 1000}
	case "/versions":
		answer = map[string]any{"build": map[string]any{"major": 5, "minor": 1, "build_number": 0}}
	case "/genesis":
		answer = map[string]any{"proto": "future", "devmode": true,
			"alloc": []any{map[string]any{"addr": crypto.GenerateAccount().Address.String(), "state": map[string]any{"algo": 1_000_000}}}}
	case "/v2/transactions/simulate":
		n.Simulated.Add(1)
		answer = map[string]any{"txn-groups": []any{map[string]any{"app-budget-consumed": n.Units, "failure-message": n.Failure}}}
	default:
		http.Error(w, "the fake node has no "+q.URL.Path, http.StatusNotFound)
		return
	}
	json.NewEncoder(w).Encode(answer)
}

// Start serves the node until the test ends and returns its address, such as
// 127.0.0.1:4001.
func (n *Node) Start(t testing.TB) string {
	s := httptest.NewServer(n)
	t.Cleanup(s.Close)
	return strings.TrimPrefix(s.URL, "http://")
}

// Program writes a program algod that leads to the node at an address.
func Program(t testing.TB, dir, address string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake algod is a shell script")
	}
	program := filepath.Join(dir, "algod")
	text := fmt.Sprintf("#!/bin/sh\n[ \"$1\" = -v ] && echo 5.1.0. && exit\nprintf %s >\"$2/algod.net\"\nprintf token >\"$2/algod.token\"\nexec sleep 60\n", address)
	if err := os.WriteFile(program, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	return program
}
