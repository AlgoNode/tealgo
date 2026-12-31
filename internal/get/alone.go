package get

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/rogpeppe/go-internal/lockedfile"

	"github.com/AlgoNode/tealgo/compiler/front"
)

// This file keeps two gets in one module apart, and takes back what a get did
// that was killed.

const (
	lockFile = "_tealgo.lock"
	workDir  = "_tealgo-get-" // and a number, for the directory of one get
)

var (
	left    = regexp.MustCompile("^" + workDir + `\d+$`)
	changed = []string{front.CopyDir, front.SumFile} // what a get puts in place, in this order
	patient = time.Second                            // before a get says that it waits
)

// lock waits until no other get works in the module. The system frees the lock of
// a process that ends in any way. Only the file can stay, and the next get
// removes it. lockedfile is the one of the go command: flock on Linux and macOS,
// LockFileEx on Windows.
func lock(ctx context.Context, dir string, out io.Writer) (unlock func(), err error) {
	type result struct {
		file *lockedfile.File
		err  error
	}
	name, said := filepath.Join(dir, lockFile), time.After(patient)
	for {
		got := make(chan result, 1)
		go func() {
			f, err := lockedfile.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o644)
			got <- result{f, err}
		}()
		var r result
		for r == (result{}) {
			select {
			case r = <-got:
			case <-said:
				fmt.Fprintln(out, "note: waiting for another tealgo get in this module")
			case <-ctx.Done():
				go func() {
					if r := <-got; r.err == nil {
						free(name, r.file)
					}
				}()
				return nil, context.Cause(ctx)
			}
		}
		if r.err != nil {
			return nil, r.err
		}
		if current(name, r.file) {
			return func() { free(name, r.file) }, nil
		}
		r.file.Close() // the last one has removed this file, and the next get makes another one
	}
}

// current reports whether a file still has its name.
func current(name string, f *lockedfile.File) bool {
	a, err := f.Stat()
	b, missing := os.Stat(name)
	return err == nil && missing == nil && os.SameFile(a, b)
}

func free(name string, f *lockedfile.File) {
	removed := current(name, f) && os.Remove(name) == nil
	f.Close()
	if !removed && runtime.GOOS == "windows" {
		os.Remove(name) // it removes no open file, so none that another get has or waits for
	}
}

func there(name string) bool {
	_, err := os.Lstat(name)
	return err == nil
}

// stopped lists the directories of gets that did not come to their end. With the
// lock none of them still runs.
func stopped(dir string) (list []string, err error) {
	entries, err := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() && left.MatchString(e.Name()) {
			list = append(list, filepath.Join(dir, e.Name()))
		}
	}
	return list, err
}

// tidy removes what gets that were killed have left. If the copies are not what
// SumFile says, it first puts back those from before.
func tidy(m *front.Module, out io.Writer) error {
	list, err := stopped(m.Dir)
	if err != nil {
		return err
	}
	for _, work := range list {
		said := "note: removed the files of a tealgo get that was stopped"
		if there(filepath.Join(work, before)) && !sound(m) {
			if err := restore(m.Dir, work); err != nil {
				return fmt.Errorf("a tealgo get was stopped, and the old copies are in %s: %w", work, err)
			}
			said = "note: a tealgo get was stopped before its end, and its changes are taken back"
		}
		if err := os.RemoveAll(work); err != nil {
			return err
		}
		fmt.Fprintln(out, said)
	}
	return nil
}

// sound reports whether every copy is what its line says. Then the get was at its
// end, or somebody has repaired the tree since.
func sound(m *front.Module) bool {
	g, err := load(m)
	if err != nil {
		return false
	}
	for _, c := range g.packages {
		if c.state() != "ok" {
			return false
		}
	}
	return true
}

// restore undoes the steps of place, as many as there were. It can stop anywhere
// and start again.
func restore(dir, work string) error {
	text, err := os.ReadFile(filepath.Join(work, before))
	if err != nil {
		return err
	}
	for _, name := range changed {
		here, old := filepath.Join(dir, name), filepath.Join(work, "old-"+name)
		moved := there(old)
		if (moved || !slices.Contains(strings.Fields(string(text)), name)) && there(here) {
			err = errors.Join(err, rename(here, filepath.Join(work, "new-"+name)))
		}
		if moved {
			err = errors.Join(err, rename(old, here))
		}
	}
	return err
}

// unfinished explains an error of List while a get works or after one was killed.
func unfinished(dir string, err error) error {
	list, _ := stopped(dir)
	if !slices.ContainsFunc(list, func(work string) bool { return there(filepath.Join(work, before)) }) {
		return err
	}
	return fmt.Errorf("a tealgo get still works here or was stopped. Then the next one puts the old copies back: %w", err)
}
