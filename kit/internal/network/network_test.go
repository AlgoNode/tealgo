package network

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnv(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	env := func(name string) map[string]string {
		t.Helper()
		all, err := Env(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		return all
	}
	t.Setenv("X_PROCESS", "")
	if all := env("testnet"); all["ALGOD_SERVER"] != "https://testnet-api.algonode.cloud" || all["ALGOD_TOKEN"] != "" {
		t.Error(all)
	}
	if all := env(""); len(all) != 0 {
		t.Error(all)
	}
	write(".env", "ALGOD_SERVER=general\nALGOD_PORT=1\nX_PROCESS=file\n")
	write(".env.localnet", "export ALGOD_SERVER='of the network'\n")
	all := env("localnet")
	if all["ALGOD_SERVER"] != "of the network" || all["ALGOD_PORT"] != "1" || all["INDEXER_PORT"] != "8980" {
		t.Error(all)
	}
	if _, in := all["X_PROCESS"]; in {
		t.Error("a file replaces an empty variable of the environment")
	}
	write(".env.bad", "PASSWORD=\"hunter2\n")
	for name, want := range map[string]string{"none": "no such file", "../x": "cannot be the name", "bad": "cannot be read"} {
		if _, err := Env(dir, name); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "hunter2") {
			t.Error(name, err)
		}
	}
}

func TestOpen(t *testing.T) {
	hash := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"genesis-hash": hash, "genesis-id": "own-v1", "consensus-version": "future", "min-fee": 1000})
	}))
	defer server.Close()
	open := func(name, address string) (*Network, error) {
		return Open(context.Background(), name, func(v string) string { return map[string]string{"ALGOD_SERVER": address}[v] })
	}
	for _, c := range []struct{ name, network, want string }{
		{"", "", Local}, {Local, "", Local}, {"mine", "", "mine"}, {MainNet, "", "is not mainnet"}, {TestNet, "", "is not testnet"},
		{"", MainNet, MainNet}, {"mine", MainNet, MainNet}, {MainNet, MainNet, MainNet}, {Local, MainNet, "is mainnet and not localnet"},
		{TestNet, MainNet, "is mainnet and not testnet"}, {MainNet, TestNet, "is testnet and not mainnet"}, {TestNet, TestNet, TestNet},
	} {
		hash = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
		for one, name := range genesis {
			if name == c.network {
				hash = one
			}
		}
		n, err := open(c.name, server.URL)
		if err != nil {
			if !strings.Contains(err.Error(), c.want) {
				t.Error(c, err)
			}
			continue
		}
		if n.Name != c.want || n.Public != (c.network != "") || n.Here() == n.Public {
			t.Errorf("%v: %+v", c, n)
		}
	}
	// The address can have a password or a key. No error shows it.
	for _, address := range []string{"hunter2", "ftp://hunter2", "http://user:hunter2@127.0.0.1:1/hunter2?key=hunter2", "http://a b hunter2"} {
		if _, err := open(Local, address); err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Error(err)
		}
	}
	if _, err := open("", ""); err == nil || !strings.Contains(err.Error(), "there is no ALGOD_SERVER") {
		t.Error(err)
	}
	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "invalid token", http.StatusForbidden) }))
	defer closed.Close()
	if _, err := open("mine", closed.URL); err == nil || err.Error() != closed.URL+" refuses the call, look at ALGOD_TOKEN: HTTP 403: invalid token" {
		t.Errorf("%q", err)
	}
	if err := Plain(nil); err != nil {
		t.Error(err)
	}
	if err := Plain(errors.New("x")); err.Error() != "x" {
		t.Error(err)
	}
}
