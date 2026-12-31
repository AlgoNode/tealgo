package tealtest_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/AlgoNode/tealgo/tealtest/devnode"
	"github.com/AlgoNode/tealgo/tealtest/devnode/devnodetest"
)

// stopped runs a test that must not go on and returns what it says.
func stopped(t *testing.T, test func(testing.TB)) string {
	t.Helper()
	f := &fatal{failing: failing{TB: t}}
	done := make(chan bool)
	go func() {
		defer close(done)
		test(f)
	}()
	<-done
	f.end()
	return f.text
}

type fatal struct {
	failing
	text string
}

func (f *fatal) Fatalf(format string, args ...any) {
	f.text = fmt.Sprintf(format, args...)
	runtime.Goexit()
}
func (f *fatal) Fatal(args ...any) { f.Fatalf("%s", fmt.Sprint(args...)) }

func TestOldNode(t *testing.T) {
	start := func(version int) func(testing.TB) {
		return func(t testing.TB) { tealtest.StartAVM(t, version) }
	}
	t.Setenv("TEALGO_LOCALNET", "")
	node := &devnodetest.Node{Units: devnodetest.Old}
	old := node.Start(t)
	program := devnodetest.Program(t, t.TempDir(), old)
	t.Setenv("TEALGO_ALGOD", program)
	want := program + " is algod 5.1.0, which is too old for AVM 14: five hashes cost 355 units there, not 56. The least version is " + devnode.Least + " with"
	if text := stopped(t, start(14)); !strings.HasPrefix(text, want) || !strings.Contains(text, "tealtest/node.sh')\"\n") {
		t.Errorf("%s\nwant %s", text, want)
	}
	if text := stopped(t, start(13)); text != "" || node.Simulated.Load() != 1 {
		t.Errorf("AVM 13 must run on it, without the check: %d, %s", node.Simulated.Load(), text)
	}

	// The same node in a container of the user.
	t.Setenv("TEALGO_LOCALNET", "http://"+old)
	want = strings.Replace(want, program, "TEALGO_LOCALNET=http://"+old, 1)
	if text := stopped(t, start(14)); !strings.HasPrefix(text, want) || !strings.Contains(text, "tealgokit localnet start") {
		t.Errorf("%s\nwant %s", text, want)
	}
	t.Setenv("TEALGO_LOCALNET", "")

	// An even older one does not know the version of the program. Lower prices
	// than those of the compiler do no harm.
	for _, c := range []struct {
		units         int
		failure, want string
	}{{0, "program version 14 greater than max supported", "a small program for it fails with program version 14 greater"}, {devnodetest.Right, "", ""}, {60, "", ""}, {68, "", "57 units there, not 56"}} {
		node := &devnodetest.Node{Units: c.units, Failure: c.failure}
		t.Setenv("TEALGO_ALGOD", devnodetest.Program(t, t.TempDir(), node.Start(t)))
		if text := stopped(t, start(14)); !strings.Contains(text, c.want) || (text == "") != (c.want == "") {
			t.Errorf("%d units: %q, want %q", c.units, text, c.want)
		}
	}
}

// TestFindNode looks at the order in which a node is found, and at the least
// version and commit in the message against the real node and its script.
func TestFindNode(t *testing.T) {
	program := devnodetest.Program(t, t.TempDir(), "nowhere")
	real, err := devnode.Find()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	cached := filepath.Join(home, ".cache", "tealgo", "algod")
	t.Setenv("HOME", home)
	t.Setenv("PATH", filepath.Dir(program)+":"+os.Getenv("PATH"))
	t.Setenv("TEALGO_ALGOD", "")
	find := func(want string) {
		t.Helper()
		if got, err := devnode.Find(); got != want {
			t.Errorf("found %s, want %s: %v", got, want, err)
		}
	}
	find(program)
	if err := os.MkdirAll(filepath.Dir(cached), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cached, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	find(cached)
	t.Setenv("TEALGO_ALGOD", program)
	find(program)

	script, err := os.ReadFile("node.sh")
	text := (&devnode.TooOld{}).Error()
	commit := text[strings.LastIndex(text, " ")+1:]
	if err != nil || !strings.Contains(string(script), "\ncommit="+commit) {
		t.Errorf("node.sh gets another commit than %s: %v", commit, err)
	}
	t.Setenv("TEALGO_ALGOD", real)
	n := tealtest.Start(t)
	v, err := n.Algod.Versions().Do(t.Context())
	if least := fmt.Sprintf("%d.%d.", v.Build.Major, v.Build.Minor); err != nil || !strings.HasPrefix(devnode.Least, least) {
		t.Errorf("the pinned node calls itself %+v, not %s: %v", v.Build, devnode.Least, err)
	}
}
