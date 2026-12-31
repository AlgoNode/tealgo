package tealtest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
)

// Tests of several packages write the registry at the same time. None loses
// its entry, and of two builds with one program the last one counts.
func TestRegistryOfManyTests(t *testing.T) {
	root := t.TempDir()
	build := func(n int, hash string) *debugged {
		name := fmt.Sprintf("m%d.tealgo.map", n)
		return &debugged{dir: fmt.Sprintf("tealgo/b%d/", n), Debug: &compiler.Debug{Files: map[string][]byte{name: []byte("{}")}, Maps: map[string]string{hash: name}}}
	}
	var all sync.WaitGroup
	const many = 40
	for n := range many {
		all.Go(func() {
			if err := build(n, fmt.Sprintf("h%d", n)).save(root); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	read := func() string {
		text, err := os.ReadFile(filepath.Join(root, registry))
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	for n := range many {
		if !strings.Contains(read(), fmt.Sprintf(`"tealgo/b%d/m%d.tealgo.map"`, n, n)) {
			t.Error("lost", n)
		}
	}
	// A name in front of all others, so that only the time can decide.
	if err := build(0, "h7").save(root); err != nil {
		t.Fatal(err)
	}
	if text := read(); strings.Contains(text, "/b7/") || !strings.Contains(text, "/b0/") || strings.Count(text, `"hash"`) != many {
		t.Error(text)
	}
}
