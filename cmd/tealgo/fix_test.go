package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFix(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "a.go")
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	call := func(want int, args ...string) string {
		t.Helper()
		var out, notes strings.Builder
		if code := run(append([]string{"fix"}, args...), &out, &notes); code != want {
			t.Fatalf("%v ends with %d: %s", args, code, notes.String())
		}
		return out.String()
	}
	text := "//tealgo:package version=2\npackage a\n\nfunc At() uint64 { return Now() + Round() }\n"
	write(name, text)
	// The function of another file of the package is not the built-in.
	write(filepath.Join(dir, "b.go"), "//tealgo:package version=2\npackage a\n\nfunc Round() uint64 { return 1 }\n")
	line := "func At() uint64 { return global.LatestTimestamp + Round() }"
	if out := call(0, "-d", name); !strings.Contains(out, "\n+"+line+"\n") {
		t.Error("changes", out)
	}
	if now, err := os.ReadFile(name); err != nil || string(now) != text {
		t.Fatal("-d wrote the file", err)
	}
	if out := call(0, name); out != name+"\n" {
		t.Error("list", out)
	}
	if now, err := os.ReadFile(name); err != nil || string(now) != "//tealgo:package\npackage a\n\n"+line+"\n" {
		t.Errorf("wrote %s %v", now, err)
	}
	if out := call(0, name); out != "" {
		t.Error("a second run lists", out)
	}
	write(name, strings.Replace(text, "version=2", "version=1", 1))
	call(1, name)
	call(2)
	call(1, filepath.Join(dir, "none.go"))
	call(1, filepath.Join(dir, "."))
}
