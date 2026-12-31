package tealtest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/AlgoNode/tealgo/tealtest/devnode"
	"github.com/AlgoNode/tealgo/tealtest/devnode/devnodetest"
)

// TestFetch starts tests on a machine without a node, with a script that takes
// the node of this machine in place of a download.
func TestFetch(t *testing.T) {
	real, err := devnode.Find()
	if err != nil {
		t.Fatal(err)
	}
	if real, err = filepath.Abs(real); err != nil {
		t.Fatal(err)
	}
	usual := nodeScript
	defer func() { nodeScript = usual }()
	nodeScript = fmt.Sprintf(`set -e
mkdir "$1/busy" || { echo "two at once" >&2; exit 1; }
echo x >>"$1/calls"
sleep 0.2
ln -sf '%s' "$1/algod"
rmdir "$1/busy"
`, real)
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	for _, name := range []string{"sh", "mkdir", "sleep", "ln", "rmdir"} {
		program, err := exec.LookPath(name)
		if err == nil {
			err = os.Symlink(program, filepath.Join(bin, name))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(bash, filepath.Join(bin, "bash")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("TEALGO_ALGOD", "")
	t.Setenv("TEALGO_LOCALNET", "")
	calls := func(home string) int {
		text, _ := os.ReadFile(filepath.Join(home, ".cache", "tealgo", "calls"))
		return strings.Count(string(text), "x")
	}

	t.Run("no node", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		for range 2 {
			node := Start(t)
			node.Account(t, 5_000_000)
		}
		if n := calls(home); n != 1 {
			t.Error("the script ran", n, "times")
		}
	})
	t.Run("an old release on the path", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		old := (&devnodetest.Node{Units: devnodetest.Old}).Start(t)
		t.Setenv("PATH", filepath.Dir(devnodetest.Program(t, t.TempDir(), old))+":"+bin)
		StartAVM(t, 13)
		if n := calls(home); n != 0 {
			t.Error("AVM 13 needs no other node, but the script ran", n, "times")
		}
		node := Start(t)
		node.Account(t, 5_000_000) // the old one is no real node
		if n := calls(home); n != 1 {
			t.Error("the script ran", n, "times")
		}
	})
	t.Run("off", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv(download, "off")
		if _, err := fetch(); err == nil || err.Error() != "TEALGO_DOWNLOAD is off" || calls(home) != 0 {
			t.Error(err, calls(home))
		}
	})
	t.Run("several packages", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		var all sync.WaitGroup
		for range 4 {
			all.Go(func() {
				if _, err := fetch(); err != nil {
					t.Error(err)
				}
			})
		}
		all.Wait()
	})
	t.Run("a script that fails", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		nodeScript = "echo no network >&2; exit 3"
		if _, err := fetch(); err == nil || !strings.Contains(err.Error(), "exit status 3\nno network") {
			t.Error(err)
		}
	})
}
