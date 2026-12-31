package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
)

// A strict build writes no program that fell back to the direct translation.
func TestStrictFallback(t *testing.T) {
	const text = "//tealgo:app\npackage c\n\n//tealgo:method\nfunc Run() {}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	for _, strict := range []bool{false, true} {
		dir := t.TempDir()
		path := filepath.Join(dir, "c.go")
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		a, err := compiler.Build("c.go", []byte(text))
		if err != nil {
			t.Fatal(err)
		}
		a.Unproved = "a planted mistake"
		r := write(map[string]*Source{}, &Source{Path: path, Show: "c.go", Out: dir, Base: dir}, contract{"c", a}, strict)
		if len(r.Notes) != 1 || (r.Err != nil) != strict || strict && !strings.HasSuffix(r.Err.Error(), compiler.NoFallback) {
			t.Errorf("strict %t: %v %q", strict, r.Err, r.Notes)
		}
		if _, err := os.Stat(filepath.Join(dir, "c")); (err == nil) == strict {
			t.Errorf("strict %t: %v", strict, err)
		}
	}
}
