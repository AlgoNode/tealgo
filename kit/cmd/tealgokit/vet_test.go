package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	open  = "//tealgo:app\npackage open\n\nvar n = Global[uint64](\"n\")\n\n//tealgo:bare create NoOp\nfunc InitOpen() { n = 0 }\n\n//tealgo:bare call UpdateApplication\nfunc Update() {}\n\n" + clear
	hints = "//tealgo:app\npackage hints\n\nvar n = Global[uint64](\"n\")\n\n//tealgo:bare create NoOp\nfunc InitHints() { n = 0 }\n\n//tealgo:method\nfunc Set(v uint64) { n = v }\n\n" + clear
)

func TestVet(t *testing.T) {
	b := newBench(t, map[string]string{"a/open.go": open, "b/hints.go": hints, "c/counter.go": text(t, counter), "d/x.go": "package x\n", "e/hello.py": text(t, hello)})
	out, _ := b.want(1, []string{"a/open.go:10:6: finding: open-update: ", "b/hints.go:10:"}, nil, "vet")
	if strings.Contains(out, "counter") {
		t.Error(out)
	}
	b.want(0, []string{"hint: open-write"}, nil, "vet", "b")
	b.want(0, nil, []string{"no TealGo contracts found"}, "vet", "e")
	b.want(2, nil, []string{"does not end with .go"}, "vet", "e/hello.py")
	b.want(2, nil, []string{"Try 'tealgokit vet -h' for help."}, "vet", "--nope")

	_, out, _ = b.exact(os.Args[0], "", "vet", "--json")
	var rows []struct{ File, Rule, Level string }
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 2 || rows[0].File != filepath.FromSlash("a/open.go") || rows[1].Level != "hint" {
		t.Error(err, out)
	}
	// A build prints the finding, but neither the hint nor an error.
	stdout, stderr := b.want(0, []string{"a/open.go: artifacts/a/open ("}, []string{"a/open.go:10:6: finding: open-update: "}, "compile")
	if strings.Contains(stderr, "hint") || strings.Contains(stdout, "finding") {
		t.Error(stdout, stderr)
	}

	// A strict one also prints the hint, and leaves out only the contract with
	// the finding. Its older build stays.
	stdout, stderr = b.want(1, []string{"b/hints.go: artifacts/b/hints (", "e/hello.py: "}, []string{"a/open.go:10:6: finding: open-update: ", "hint: open-write", "a/open.go: nothing is written", "1 of 4 contracts failed"}, "compile", "--strict")
	if strings.Contains(stdout, "a/open.go") {
		t.Error(stdout, stderr)
	}
	b.want(1, nil, []string{"nothing is written"}, "compile", "--strict", "--out-dir", "new", "a")
	if _, err := os.Stat(filepath.Join(b.dir, "new", "open")); err == nil {
		t.Error("a strict build wrote a contract with a finding")
	}
	b.want(0, nil, nil, "compile", "--strict", "--out-dir", "new", "b")

	b.write(map[string]string{"c/broken.go": broken})
	b.want(2, []string{"a/open.go:10:6: finding: open-update: "}, []string{"c/broken.go:5:28: E_TYPE", "Error: 1 of 4 contracts could not be checked"}, "vet")
}
