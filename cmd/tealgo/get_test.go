package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestGetHere is the process that TestGetStops sends its signals to.
func TestGetHere(t *testing.T) {
	if os.Getenv("TEALGO_TEST_GET") == "" {
		t.Skip("only for TestGetStops")
	}
	os.Exit(run([]string{"get", "github.com/some/lab/set"}, os.Stdout, os.Stderr))
}

// TestGetStops ends a get that waits for its repository. SIGTERM is what a system
// or a script sends, and it leaves as little behind as Ctrl-C.
func TestGetStops(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no process can send these signals there")
	}
	for _, signal := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		dir, temp, bin := t.TempDir(), t.TempDir(), t.TempDir()
		started := filepath.Join(bin, "started")
		for name, text := range map[string]string{filepath.Join(dir, "go.mod"): "module example.com/shop\n", filepath.Join(bin, "git"): "#!/bin/sh\necho >" + started + "\nexec sleep 60\n"} {
			if err := os.WriteFile(name, []byte(text), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		c := exec.Command(os.Args[0], "-test.run=^TestGetHere$")
		c.Env = append(os.Environ(), "TEALGO_TEST_GET=1", "TMPDIR="+temp, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		var said strings.Builder
		c.Dir, c.Stdout, c.Stderr = dir, &said, &said
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		for range 1000 {
			if _, err := os.Stat(started); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if err := c.Process.Signal(signal); err != nil {
			t.Fatal(err)
		}
		if err := c.Wait(); c.ProcessState.ExitCode() != 1 || !strings.Contains(said.String(), "signal") {
			t.Errorf("%v: %v\n%s", signal, err, &said)
		}
		for place, want := range map[string]int{dir: 1, temp: 0} { // go.mod
			if left, err := os.ReadDir(place); err != nil || len(left) != want {
				t.Errorf("%v: it has left %v %v", signal, left, err)
			}
		}
	}
}
