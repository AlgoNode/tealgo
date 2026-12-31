// Package faketest lets a test program be the other programs that a test needs,
// so that no test needs a shell. No program imports it.
package faketest

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Programs has the programs by their names. Each gets its arguments and returns
// its exit code.
var Programs = map[string]func(args []string) int{}

// Main is for TestMain. It runs a program of Programs if the test program was
// started by its name, and does not return then.
func Main() {
	if fake := Programs[strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")]; fake != nil {
		os.Exit(fake(os.Args[1:]))
	}
}

// Name is the name of a program as a file.
func Name(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// Put makes the test program available as the program at a path without an
// extension, and returns its file.
func Put(t testing.TB, path string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Link(t, self, path)
}

// Link makes a program available at another path without an extension. Windows
// lets only administrators and developers make links, so others get a copy.
func Link(t testing.TB, program, path string) string {
	t.Helper()
	path = Name(path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	err := os.Symlink(program, path)
	if err != nil && runtime.GOOS == "windows" {
		err = clone(program, path)
	}
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func clone(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
