package command

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/AlgoNode/tealgo/kit/internal/faketest"
	"github.com/AlgoNode/tealgo/kit/internal/localnet"
)

// TestMain makes the test program the gh of TestCodespaceStays.
func TestMain(m *testing.M) {
	faketest.Programs["gh"] = func(args []string) int {
		if args[1] == "list" {
			fmt.Println(`[{"name": "x-7", "displayName": "x", "state": "Available"}]`)
			return 0
		}
		fmt.Fprintln(os.Stderr, "HTTP 502")
		return 1
	}
	faketest.Main()
	os.Exit(m.Run())
}

// TestCodespaceStays has a GitHub that neither deletes nor stops. The user must
// get the command that does.
func TestCodespaceStays(t *testing.T) {
	dir := t.TempDir()
	faketest.Put(t, filepath.Join(dir, "gh"))
	t.Setenv("PATH", dir)
	var diag bytes.Buffer
	a := &app{out: &diag, err: &diag}
	closing := 300 * time.Millisecond
	if runtime.GOOS == "windows" { // where a program starts slowly
		closing = 2 * time.Second
	}
	h := &localnet.Hub{Err: &diag, Debug: a.debug, Every: 10 * time.Millisecond, Closing: closing}
	for _, c := range []struct {
		end  func(h *localnet.Hub, id, name string) error
		want []string
	}{
		{a.deleteCodespace, []string{"the Codespace x is not deleted and can cost money: gh codespace delete: HTTP 502", "\nDelete it: gh codespace delete --codespace x-7"}},
		{a.stopCodespace, []string{"the Codespace x may still run and cost money: gh codespace stop: HTTP 502", "\nStop it: gh codespace stop --codespace x-7", "\nDelete it: gh codespace delete --codespace x-7"}},
	} {
		err := c.end(h, "x-7", "x")
		for _, part := range c.want {
			if err == nil || !strings.Contains(err.Error(), part) {
				t.Errorf("no %q in %v", part, err)
			}
		}
	}
	if strings.Contains(diag.String(), "It is") {
		t.Error(diag.String())
	}
}
