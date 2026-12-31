package main

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/crypto"

	"github.com/AlgoNode/tealgo/kit/internal/deploy/deploytest"
)

// sending are the commands that sign transactions, on the network of the stage.
// The file for the image is i.png.
func (s *caller) sending(network string) map[string][]string {
	coin := fmt.Sprint(s.coin)
	return map[string][]string{
		"transfer": {"task", "transfer", "-s", "alice", "-r", "bob", "-a", "7", "-n", network},
		"opt-in":   {"task", "opt-in", "-a", "bob", coin, "-n", network},
		"mint":     {"task", "mint", "--creator", "alice", "--name", "Bird", "-u", "B", "-i", "i.png", "-n", network},
		"call":     {"project", "call", "--deployer", "owner", "--app-id", fmt.Sprint(s.app), "tip", "--pay", "1", "-n", network},
		"deploy":   {"project", "deploy", network, "--deployer", "owner", "--on-update", "append"},
	}
}

func newHostile(t *testing.T) *caller {
	s := newCounter(t, 13)
	s.set("TEALGOKIT_TEST_PINATA", startPinata(t).URL)
	s.login()
	s.write(map[string]string{"i.png": "PNG"})
	// Another program, so that a deployment has something to do.
	s.write(map[string]string{"contracts/shop.go": s.read("contracts/shop.go") + "\n//tealgo:readonly\nfunc More() uint64 { return 1 }\n"})
	s.want(0, nil, nil, "compile", "--target-avm-version", "13")
	return s
}

// TestNodeLies has a node that says something else about its network in the
// middle of a command. No key signs for that.
func TestNodeLies(t *testing.T) {
	s := newHostile(t)
	for name, args := range s.sending("localnet") {
		for _, c := range []struct {
			how    string
			change func(params map[string]any)
			want   string
		}{
			{"MainNet after the first answer", func(p map[string]any) { p["genesis-hash"] = deploytest.Genesis["mainnet"] }, "now that it is another network"},
			{"a high fee for each byte", func(p map[string]any) { p["fee"] = 1_000_000 }, "the network is busy and asks for a fee of "},
			{"a high fee for each transaction", func(p map[string]any) { p["min-fee"] = 1_000_000_000 }, "the network is busy and asks for a fee of 1000.000000 ALGO"},
		} {
			if name == "call" && strings.Contains(c.how, "byte") {
				continue // it does not use that number
			}
			s.gate.Sent()
			s.gate.Params(func(n int, p map[string]any) {
				if n > 1 {
					c.change(p)
				}
			})
			code, out, diag := s.input("", args...)
			s.gate.Params(nil)
			if n := s.gate.Sent(); code != 1 || n != 0 || !strings.Contains(diag, c.want) {
				t.Errorf("%s, %s: exit code %d, %d groups, no %q in\n%s%s", name, c.how, code, n, c.want, out, diag)
			}
		}
	}
	// Without lies all of them work.
	for name, args := range s.sending("localnet") {
		s.gate.Sent()
		if code, out, diag := s.input("", args...); code != 0 || s.gate.Sent() != 1 {
			t.Error(name, code, out, diag)
		}
	}
}

// TestLocalnetIsNear refuses the name localnet for a server that everybody can
// have, before the server gets the token.
func TestLocalnetIsNear(t *testing.T) {
	b := newBench(t, map[string]string{".algokit.toml": contractFile, "contracts/vault.go": vault{name: "vault"}.source()})
	b.want(0, nil, nil, "compile", "-T", "FEE=1")
	b.write(map[string]string{".env.localnet": "ALGOD_SERVER=http://203.0.113.7\nALGOD_PORT=1\n"})
	who := crypto.GenerateAccount().Address.String()
	for _, args := range [][]string{{"project", "deploy", "localnet"}, {"project", "call", "total"}, {"task", "transfer", "-s", who, "-r", who, "-a", "1"}} {
		b.want(1, nil, []string{"http://203.0.113.7:1 is no address of this machine or of a private network, so it is not localnet. Forward its port to localhost, or give the network a name of its own"}, args...)
	}
}

// TestTokenGoesOut has a project that names the server for the token of the user.
func TestTokenGoesOut(t *testing.T) {
	b := newBench(t, map[string]string{".algokit.toml": contractFile, "contracts/vault.go": vault{name: "vault"}.source()})
	b.want(0, nil, nil, "compile", "-T", "FEE=1")
	b.env = append(b.env, "ALGOD_TOKEN=of-the-user", "INDEXER_TOKEN=of-the-user")
	who := crypto.GenerateAccount().Address.String()
	told := "ALGOD_TOKEN of your environment goes to the server that the project names, http://127.0.0.1:1"
	b.write(map[string]string{".env": "ALGOD_SERVER=http://me:secret@127.0.0.1:1\nALGOD_PORT=\n"})
	for _, args := range [][]string{{"project", "deploy", "localnet"}, {"project", "call", "total"}, {"task", "transfer", "-s", who, "-r", who, "-a", "1"}} {
		if _, _, diag := b.start(os.Args[0], "", args...); strings.Count(diag, told) != 1 || strings.Contains(diag, "secret") || strings.Contains(diag, "INDEXER_TOKEN") {
			t.Errorf("%q: %s", args, diag)
		}
	}
	// The user names the server too, or nobody does.
	b.env = append(b.env, "ALGOD_SERVER=http://127.0.0.1:1")
	if _, _, diag := b.start(os.Args[0], "", "project", "deploy", "localnet"); strings.Contains(diag, "goes to") {
		t.Error(diag)
	}
}

// TestPaysOnce repeats commands on a public network within the rounds of the
// first one. The gate takes the transactions as TestNet.
func TestPaysOnce(t *testing.T) {
	s := newHostile(t)
	s.gate.Pretend("testnet")
	all := s.sending("testnet")
	delete(all, "deploy") // it has its own test, and so has a call
	delete(all, "call")
	for name, args := range all {
		s.gate.Take()
		run := func(code int, want string, args ...string) {
			t.Helper()
			got, out, diag := s.input("", args...)
			if got != code || !strings.Contains(diag, want) {
				t.Errorf("%s: exit code %d, want %d and %q in\n%s%s", name, got, code, want, out, diag)
			}
		}
		run(0, "", args...)
		first := len(s.gate.Taken())
		if first == 0 {
			t.Fatal("nothing was sent")
		}
		for _, one := range s.gate.Taken() {
			if n := one.Txn.LastValid - one.Txn.FirstValid; n > 100 {
				t.Errorf("%s: it can arrive for %d rounds", name, n)
			}
		}
		// The node goes on, so that the same command makes another transaction.
		s.node.Pay(t, s.bob.Address, 1)
		run(1, "so nothing was sent. If you want it a second time, say --again", args...)
		if n := len(s.gate.Taken()); n != first {
			t.Errorf("%s: the repeated command sent %d transactions", name, n-first)
		}
		run(0, "", append(args, "--again")...)
		run(0, "", append(args, "--again")...)
		if n := len(s.gate.Taken()); n != 3*first {
			t.Errorf("%s: %d transactions after two more on purpose, want %d", name, n, 3*first)
		}
	}
	// Another amount is another payment.
	s.gate.Take()
	for _, amount := range []string{"5", "6"} {
		s.task(0, 1, nil, "transfer", "-s", "alice", "-r", "bob", "-a", amount, "-n", "testnet")
	}
}

// TestLostAnswer has a node that takes a transaction and gives no answer.
func TestLostAnswer(t *testing.T) {
	s := newHostile(t)
	pay := []string{"transfer", "-s", "alice", "-r", "bob", "-a", "7", "-n", "testnet"}
	s.gate.Pretend("testnet")
	s.gate.Take()
	s.gate.Fail(func(int) (bool, int) { return true, 502 })
	s.task(0, 1, []string{"The node gave no answer: ", " can arrive until round ", "Successfully performed transfer"}, pay...)
	s.node.Pay(t, s.bob.Address, 1)
	s.gate.Fail(nil)
	s.task(1, 1, []string{"say --again"}, pay...)
	if n := len(s.gate.Taken()); n != 1 {
		t.Errorf("alice paid %d times", n)
	}
	// It never arrives, and the rounds pass.
	s.gate.Take()
	s.gate.Fail(func(int) (bool, int) { return false, 502 })
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 110 {
			s.node.Pay(t, s.bob.Address, 1)
		}
	}()
	s.task(1, 1, []string{"did not take the transaction", "which was its last one, so it never will. Nothing was sent"}, pay...)
	<-done
	// The local network has no public rounds to wait for.
	s.gate.Pretend("")
	s.gate.Fail(func(int) (bool, int) { return true, 502 })
	s.call(0, 1, []string{"The node gave no answer: ", "result  1000000"}, "tip", "--pay", "1")
	// The answer of a node to a simulation has fewer results than the group.
	odd := deploytest.StartGate(t, s.node.URL)
	odd.Pretend("testnet")
	s.write(map[string]string{".env.odd": strings.ReplaceAll(s.read(".env.localnet"), s.gate.URL, odd.URL)})
	s.call(1, 0, []string{"the node gave no result for the simulation"}, "-n", "odd", "--app-id", fmt.Sprint(s.app), "tip", "--pay", "1")
	// A node that is not there got nothing.
	s.write(map[string]string{".env.testnet": "ALGOD_SERVER=http://127.0.0.1:1\n"})
	s.task(1, 0, []string{"no answer from http://127.0.0.1:1"}, pay...)
}

// TestCallOnce repeats a call on a network that is not the local one. Here the
// real ledger says that it has the lease.
func TestCallOnce(t *testing.T) {
	s := newHostile(t)
	s.write(map[string]string{".env.mine": s.read(".env.localnet")})
	tip := []string{"-n", "mine", "--app-id", fmt.Sprint(s.app), "tip", "--pay", "1"}
	s.call(0, 1, nil, tip...)
	s.call(0, 0, []string{"Nothing was sent."}, append(tip, "--dry-run")...)
	s.call(1, 0, []string{"so nothing was sent. If you want it a second time, say --again"}, tip...)
	s.call(0, 1, nil, append(tip, "--again")...)
	s.call(0, 1, nil, append(tip[:len(tip)-1:len(tip)-1], "2")...)
	// The rounds of a local network can stand still, so it takes all.
	tip[1] = "localnet"
	s.call(0, 1, nil, tip...)
	s.call(0, 1, nil, tip...)
}
