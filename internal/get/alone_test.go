package get

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlgoNode/tealgo/compiler/front"
)

// TestTwoAtATime runs two gets in one module. Both packages are there after them.
func TestTwoAtATime(t *testing.T) {
	isolate(t)
	from, other := laboratory(t), filepath.Join(t.TempDir(), "other")
	publish(t, other, "v1.0.0", "go.mod", "module github.com/other/lib\n", "LICENSE", license, "p/p.go", pack+"p\n\nconst P uint64 = 1\n")
	redirect(t, "https://github.com/some/lab", filepath.ToSlash(from), "https://github.com/other/lib", filepath.ToSlash(other))
	for range 5 {
		dir := contract(t)
		done := make(chan error)
		for _, pkg := range []string{lab + "/tree", "github.com/other/lib/p"} {
			go func() {
				out, err := try(dir, pkg)
				if err == nil && !strings.Contains(out, "added "+pkg) {
					err = errors.New(out)
				}
				done <- err
			}()
		}
		if err := errors.Join(<-done, <-done); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		if err := List(dir, &out); err != nil || out.String() != "github.com/other/lib/p\tv1.0.0\tok\n"+lab+"/tree\tv0.2.0\tok\n" {
			t.Fatalf("%v\n%s", err, &out)
		}
		if there(filepath.Join(dir, lockFile)) {
			t.Error("the file of the lock is still there")
		}
	}
}

// TestLock waits for another get, says so, and stops waiting with its context.
func TestLock(t *testing.T) {
	isolate(t)
	from := laboratory(t)
	redirect(t, "https://github.com/some/lab", filepath.ToSlash(from))
	smaller(t, &patient, time.Millisecond)
	dir := contract(t)
	unlock, err := lock(t.Context(), dir, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, dir)
	stopped := errors.New("nobody waits so long")
	ctx, stop := context.WithTimeoutCause(t.Context(), 100*time.Millisecond, stopped)
	defer stop()
	var out strings.Builder
	if err := Get(ctx, dir, []string{lab + "/tree"}, nil, &out); err != stopped || out.String() != "note: waiting for another tealgo get in this module\n" || !maps.Equal(before, snapshot(t, dir)) {
		t.Fatalf("%v\n%s", err, &out)
	}
	time.AfterFunc(100*time.Millisecond, unlock)
	must(t, dir, "note: waiting for another tealgo get in this module\nadded "+lab+"/tree v0.2.0\n", lab+"/tree")
	// The first of three has removed the file that the second one waits for. The
	// third one must not get a lock of its own.
	if unlock, err = lock(t.Context(), dir, io.Discard); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(100*time.Millisecond, unlock)
	second, err := lock(t.Context(), dir, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	short, end := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer end()
	if third, err := lock(short, dir, io.Discard); err == nil {
		third()
		t.Error("two have the lock")
	} else if !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
	second()
	// A file without a process behind it, as after a kill, locks nothing.
	write(t, dir, lockFile, "")
	must(t, dir, "removed "+lab+"/tree v0.2.0\n", lab+"/tree@none")
	if left := snapshot(t, dir); len(left) != 3 {
		t.Error(left)
	}
}

// TestKilledHere is the process that TestKilled kills.
func TestKilledHere(t *testing.T) {
	last, _ := strconv.Atoi(os.Getenv("TEALGO_TEST_KILL"))
	if last == 0 {
		t.Skip("only for TestKilled")
	}
	steps := 0
	kill := func() {
		if me, err := os.FindProcess(os.Getpid()); err != nil || me.Kill() != nil {
			os.Exit(1)
		}
		select {}
	}
	rename = func(a, b string) error {
		if steps++; steps == last {
			kill()
		}
		err := os.Rename(a, b)
		if steps == last-1 && last == 5 {
			kill()
		}
		return err
	}
	out, err := try(os.Getenv("TEALGO_TEST_DIR"), strings.Fields(os.Getenv("TEALGO_TEST_ARGS"))...)
	t.Fatal("still here", out, err)
}

// killed runs a get that dies before one of its renames, or after the last one.
func killed(t *testing.T, dir string, step int, args string) {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run=^TestKilledHere$")
	c.Env = append(os.Environ(), "TEALGO_TEST_KILL="+strconv.Itoa(step), "TEALGO_TEST_DIR="+dir, "TEALGO_TEST_ARGS="+args, "TMPDIR="+t.TempDir())
	if out, err := c.CombinedOutput(); err == nil || strings.Contains(string(out), "still here") {
		t.Fatalf("it was not killed: %v\n%s", err, out)
	}
	if !there(filepath.Join(dir, lockFile)) {
		t.Error("it held no lock")
	}
}

// tidied is the tree after the next get has looked at it, and what that said.
func tidied(t *testing.T, dir string) (map[string]string, string) {
	t.Helper()
	m, err := root(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := tidy(m, &out); err != nil {
		t.Fatal(err)
	}
	tree := snapshot(t, dir)
	delete(tree, lockFile)
	return tree, out.String()
}

// TestKilled kills a get at each step of putting its copies in place. The next one
// finds the old state or the new one, and says what it did.
func TestKilled(t *testing.T) {
	isolate(t)
	from := laboratory(t)
	redirect(t, "https://github.com/some/lab", filepath.ToSlash(from))
	const back, away = "note: a tealgo get was stopped before its end, and its changes are taken back\n", "note: removed the files of a tealgo get that was stopped\n"
	for _, c := range []struct {
		name, first, args string
		says              [5]string
	}{
		{"first copy", "", lab + "/set@v0.1.0", [5]string{away, away, back, back, away}},
		{"other version", lab + "/set@v0.1.0", lab + "/set@v0.2.0", [5]string{away, back, back, back, away}},
		{"one more", lab + "/tree@v0.1.0", lab + "/alone@v0.1.0", [5]string{away, back, back, back, away}},
		{"last one goes", lab + "/tree@v0.1.0", lab + "/tree@none", [5]string{away, back, back, away, away}},
	} {
		start := func() string {
			dir := contract(t)
			if c.first != "" {
				if _, err := try(dir, c.first); err != nil {
					t.Fatal(err)
				}
			}
			return dir
		}
		whole := start()
		old := snapshot(t, whole)
		done, err := try(whole, c.args)
		if err != nil {
			t.Fatal(err)
		}
		next := snapshot(t, whole)
		for step := 1; step <= 5; step++ {
			dir := start()
			killed(t, dir, step, c.args)
			if c.says[step-1] == back {
				if err := List(dir, &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "still works here or was stopped") {
					t.Errorf("%s, step %d: list says %v", c.name, step, err)
				}
			}
			tree, said := tidied(t, dir)
			want := old
			if c.says[step-1] == away && step > 3 {
				want = next
			}
			if said != c.says[step-1] || !maps.Equal(tree, want) {
				t.Errorf("%s, step %d: said %q and the tree has %q", c.name, step, said, slices.Sorted(maps.Keys(tree)))
			}
		}
		dir := start()
		killed(t, dir, 3, c.args)
		must(t, dir, back+done, c.args)
		if !maps.Equal(snapshot(t, dir), next) {
			t.Errorf("%s: another tree than without the kill", c.name)
		}
	}
}

// TestLeft looks at other things that can be there beside a get that was killed.
func TestLeft(t *testing.T) {
	isolate(t)
	from := laboratory(t)
	redirect(t, "https://github.com/some/lab", filepath.ToSlash(from))
	defer func() { rename = os.Rename }()
	dir := contract(t)
	must(t, dir, "added "+lab+"/tree v0.1.0\n", lab+"/tree@v0.1.0")
	old := snapshot(t, dir)

	// It can stop on the way back too, and starts again.
	for fail := 1; fail <= 4; fail++ {
		killed(t, dir, 5, lab+"/set@v0.2.0")
		write(t, dir, front.CopyDir+"/more", "so that this is not what the lines say")
		steps := 0
		rename = func(a, b string) error {
			if steps++; steps >= fail {
				return fs.ErrPermission
			}
			return os.Rename(a, b)
		}
		m, err := root(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := tidy(m, nil); err == nil || !strings.Contains(err.Error(), "the old copies are in "+dir) {
			t.Fatalf("step %d: %v", fail, err)
		}
		rename = os.Rename
		if tree, said := tidied(t, dir); !maps.Equal(tree, old) || !strings.Contains(said, "taken back") {
			t.Errorf("step %d: said %q and the tree has %q", fail, said, tree)
		}
	}

	// Somebody has repaired the tree by hand, with other versions.
	killed(t, dir, 3, lab+"/set@v0.2.0")
	other := contract(t)
	if _, err := try(other, lab+"/alone@v0.2.0"); err != nil {
		t.Fatal(err)
	}
	for _, name := range changed {
		os.RemoveAll(filepath.Join(dir, name))
	}
	if err := os.CopyFS(filepath.Join(dir, front.CopyDir), os.DirFS(filepath.Join(other, front.CopyDir))); err != nil {
		t.Fatal(err)
	}
	mine := snapshot(t, other)
	write(t, dir, front.SumFile, mine[front.SumFile])
	if tree, said := tidied(t, dir); !maps.Equal(tree, mine) || strings.Contains(said, "taken back") {
		t.Errorf("said %q and the tree has %q", said, tree)
	}

	// One that was killed while it wrote its files, and names that are not of a get.
	write(t, dir, workDir+"12/_tealgo/"+lab+"/set/set.go", "pack")
	if tree, said := tidied(t, dir); !maps.Equal(tree, mine) || said != "note: removed the files of a tealgo get that was stopped\n" {
		t.Errorf("said %q and the tree has %q", said, tree)
	}
	write(t, dir, workDir+"mine/a", "a", "_tealgo-12/before", "", "_tealgo-get/a", "a", workDir+"13", "a file")
	mine = snapshot(t, dir)
	delete(mine, lockFile)
	if tree, said := tidied(t, dir); !maps.Equal(tree, mine) || said != "" {
		t.Errorf("said %q and the tree has %q", said, tree)
	}
}
