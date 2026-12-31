package main

import (
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/mnemonic"

	"github.com/AlgoNode/tealgo/tealtest"
)

// TestPythonGuide runs the commands of docs/PYTHON.md in their order. Those that
// need PuyaPy or algokit-utils get packages from the network, or with
// UV_OFFLINE=1 from the cache of uv.
func TestPythonGuide(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("NOT RUN: the commands of docs/PYTHON.md are for bash")
	}
	const doc = "docs/PYTHON.md"
	block := regexp.MustCompile("(?ms)^```(sh|python)\n(.*?)^```$")
	named := regexp.MustCompile("`([\\w/]+\\.py)`")
	guide := text(t, doc)
	b := newBench(t, nil)
	repo, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	b.env = append(b.env, "REPO="+repo, "CGO_ENABLED=0")
	b.env[slices.IndexFunc(b.env, func(s string) bool { return strings.HasPrefix(s, "PATH=") })] =
		"PATH=" + filepath.Join(b.home, ".local/bin") + ":" + os.Getenv("PATH")
	if err := os.MkdirAll(filepath.Join(b.home, ".local/bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"UV_CACHE_DIR", "UV_PYTHON_INSTALL_DIR", "UV_OFFLINE"} {
		if value := os.Getenv(name); value != "" {
			b.env = append(b.env, name+"="+value)
		}
	}
	last, files, commands, left := 0, 0, 0, 0
	for _, at := range block.FindAllStringSubmatchIndex(guide, -1) {
		kind, body, before := guide[at[2]:at[3]], guide[at[4]:at[5]], guide[last:at[0]]
		last = at[1]
		if kind == "python" { // The text in front names the file.
			names := named.FindAllStringSubmatch(before, -1)
			if len(names) == 0 {
				t.Fatalf("no file is named before\n%s", body)
			}
			b.write(map[string]string{names[len(names)-1][1]: body})
			files++
			continue
		}
		commands++
		if (strings.Contains(body, "uv") || strings.Contains(body, "old/")) && os.Getenv("TEALGOKIT_CLIENTS") == "" {
			left++
			continue
		}
		if strings.Contains(body, "pytest") {
			node(t)
			t.Setenv("TEALGO_TRACE", b.dir) // a node that compiles TEAL, as algokit-utils wants for PuyaPy
			n := tealtest.StartAVM(t, 13)
			words, err := mnemonic.FromPrivateKey(n.Account(t, 100_000_000).PrivateKey)
			if err != nil {
				t.Fatal(err)
			}
			at, err := url.Parse(n.URL)
			if err != nil {
				t.Fatal(err)
			}
			b.env = append(b.env, "ALGOD_SERVER=http://"+at.Hostname(), "ALGOD_PORT="+at.Port(), "ALGOD_TOKEN="+n.Token, "DISPENSER_MNEMONIC="+words)
		}
		code, out, diag := b.start("bash", "", "-euo", "pipefail", "-c", body)
		if code != 0 {
			t.Fatalf("exit code %d of\n%s\n%s%s", code, body, out, diag)
		}
		if strings.Contains(body, "diff ") && out != "" {
			t.Errorf("the interfaces differ:\n%s", out)
		}
		if strings.Contains(body, "pytest") && !strings.Contains(out, " passed") {
			t.Errorf("no test passed:\n%s", out)
		}
	}
	if files != 2 || commands != 5 {
		t.Errorf("%s has %d files and %d commands, want 2 and 5", doc, files, commands)
	}
	mine := b.tree("out/Tally")
	theirs := b.tree("contracts/new/Tally")
	if len(mine) != 8 || !maps.Equal(mine, theirs) {
		t.Errorf("tealgo-py wrote %q, tealgokit %q", slices.Sorted(maps.Keys(mine)), slices.Sorted(maps.Keys(theirs)))
	}
	if left > 0 {
		t.Skipf("NOT RUN: %d commands. TEALGOKIT_CLIENTS=1 lets this test get PuyaPy and algokit-utils with uv", left)
	}
}
