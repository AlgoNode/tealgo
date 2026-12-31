package main

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	_ "github.com/AlgoNode/tealgo/internal/nofallback"
	"github.com/AlgoNode/tealgo/kit/internal/command"
	"github.com/AlgoNode/tealgo/kit/internal/faketest"
	"github.com/AlgoNode/tealgo/kit/internal/keys"
	"github.com/AlgoNode/tealgo/kit/internal/keys/keystest"
)

// root is the top of the repository.
const root = "../../.."

// TestMain makes the test program tealgokit itself if a test starts it so.
func TestMain(m *testing.M) {
	faketest.Main()
	if store := os.Getenv("TEALGOKIT_TEST_KEYS"); store != "" { // and not the one of whoever runs the tests
		keys.System = keystest.File(store)
	}
	if os.Getenv("TEALGOKIT_MAIN") != "" {
		os.Exit(command.Run(os.Args[1:], os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

// bench is a temporary directory with a home of its own, so that no test reads
// or writes the settings of whoever runs it.
type bench struct {
	*testing.T
	dir, home string
	env       []string
	programs  []string // that put made
}

// plain is a text of a program with the separators of paths that the tests have.
func plain(text string) string { return filepath.ToSlash(text) }

func newBench(t *testing.T, files map[string]string) *bench {
	t.Helper()
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &bench{T: t, dir: filepath.Join(top, "work"), home: filepath.Join(top, "home")}
	bin := filepath.Join(top, "bin")
	for _, dir := range []string{b.dir, b.home, bin} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	b.put("../bin/tealgokit")
	if runtime.GOOS == "windows" { // which has none of these
		for _, name := range []string{"cat", "echo", "false", "printenv", "pwd"} {
			b.put("../bin/" + name)
		}
	}
	b.env = []string{
		"TEALGO_FALLBACK=refuse",
		"TEALGOKIT_MAIN=1", "NO_COLOR=1", "GOWORK=off", "SHELL=/bin/bash", "TMPDIR=" + top, "HOME=" + b.home,
		"TMP=" + top, "TEMP=" + top, "USERPROFILE=" + b.home, "APPDATA=" + filepath.Join(b.home, "config"), "LOCALAPPDATA=" + filepath.Join(b.home, "cache"), // of Windows
		"TEALGOKIT_TEST_KEYS=" + filepath.Join(top, "keys.json"),
		"PATH=" + bin + string(filepath.ListSeparator) + os.Getenv("PATH"),
	}
	for _, name := range []string{"CONFIG", "STATE", "CACHE", "DATA"} {
		b.env = append(b.env, "XDG_"+name+"_HOME="+filepath.Join(b.home, strings.ToLower(name)))
	}
	out, err := exec.Command("go", "env", "GOCACHE", "GOMODCACHE", "GOPATH").Output()
	if err != nil {
		t.Fatal(err)
	}
	for i, value := range strings.Fields(string(out)) {
		b.env = append(b.env, []string{"GOCACHE=", "GOMODCACHE=", "GOPATH="}[i]+value)
	}
	b.write(files)
	return b
}

func (b *bench) write(files map[string]string) {
	b.Helper()
	for name, text := range files {
		path := filepath.Join(b.dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			b.Fatal(err)
		}
	}
}

// put makes the test program a program of package faketest, at a path without an
// extension.
func (b *bench) put(path string) {
	b.Helper()
	b.programs = append(b.programs, faketest.Put(b, filepath.Join(b.dir, path)))
}

// start runs a program and returns its output with plain paths.
func (b *bench) start(program, dir string, args ...string) (code int, out, diag string) {
	b.Helper()
	code, out, diag = b.exact(program, dir, args...)
	return code, plain(out), plain(diag)
}

func (b *bench) exact(program, dir string, args ...string) (code int, out, diag string) {
	b.Helper()
	c := exec.Command(program, args...)
	var stdout, stderr bytes.Buffer
	c.Dir, c.Env, c.Stdout, c.Stderr = filepath.Join(b.dir, dir), b.env, &stdout, &stderr
	err := c.Run()
	var failed *exec.ExitError
	if err != nil && !errors.As(err, &failed) {
		b.Fatal(err)
	}
	return c.ProcessState.ExitCode(), stdout.String(), stderr.String()
}

// kit runs tealgokit in the work directory.
func (b *bench) kit(args ...string) (code int, out, diag string) {
	b.Helper()
	return b.start(os.Args[0], "", args...)
}

// want runs tealgokit and checks its exit code and parts of its output.
func (b *bench) want(code int, out, diag []string, args ...string) (stdout, stderr string) {
	b.Helper()
	got, stdout, stderr := b.kit(args...)
	if got != code {
		b.Errorf("tealgokit %q: exit code %d, want %d\n%s%s", args, got, code, stdout, stderr)
	}
	for _, part := range out {
		if !strings.Contains(stdout, plain(part)) {
			b.Errorf("tealgokit %q: no %q in the output:\n%s", args, part, stdout)
		}
	}
	for _, part := range diag {
		if !strings.Contains(stderr, plain(part)) {
			b.Errorf("tealgokit %q: no %q in the messages:\n%s", args, part, stderr)
		}
	}
	return stdout, stderr
}

// tree returns all files below a directory of the bench but the fake programs.
func (b *bench) tree(dir string) map[string]string {
	b.Helper()
	files := map[string]string{}
	dir = filepath.Join(b.dir, dir)
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == dir {
			return nil
		}
		if err != nil || e.IsDir() || slices.Contains(b.programs, path) {
			return err
		}
		text, err := os.ReadFile(path)
		name, _ := filepath.Rel(dir, path)
		files[filepath.ToSlash(name)] = string(text)
		return err
	})
	if err != nil {
		b.Fatal(err)
	}
	return files
}

// dirs returns the directories with a manifest.
func dirs(files map[string]string) (all []string) {
	for name := range files {
		if dir, last, _ := strings.Cut(name, "manifest.json"); last == "" && dir != name {
			all = append(all, strings.TrimSuffix(dir, "/"))
		}
	}
	slices.Sort(all)
	return all
}

func text(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// tool builds a program of another module of the repository.
func tool(t *testing.T, module, pkg string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), faketest.Name("tool"))
	c := exec.Command("go", "build", "-o", path, pkg)
	c.Dir, c.Env = filepath.Join(root, module), append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return path
}

const (
	counter = "m1/testdata/counter.go"
	hello   = "algopy/testdata/hello.py"
	clear   = "//tealgo:clear\nfunc Clear() bool { return true }\n"
	broken  = "//tealgo:app\npackage broken\n\n//tealgo:bare create NoOp\nfunc InitBroken() { Assert(1) }\n\n" + clear
	head    = "from algopy import ARC4Contract, UInt64, arc4\n\n\n"
)

// project has contracts of both languages, a broken one of each, and files that
// are no contracts although they come close.
func contracts(t *testing.T) map[string]string {
	return map[string]string{
		".algokit.toml":              "[project]\ntype = 'contract'\nname = 'demo'\nartifacts = 'build/out'\n",
		"go.mod":                     "module demo\n\ngo 1.27.0\n",
		"contracts/counter.go":       text(t, counter),
		"contracts/uses/uses.go":     "//tealgo:app\npackage uses\n\nimport \"demo/lib\"\n\n//tealgo:bare create NoOp\nfunc InitUses() { Assert(lib.Two() == 2) }\n\n" + clear,
		"contracts/broken.go":        broken,
		"lib/lib.go":                 "//tealgo:package\npackage lib\n\nfunc Two() uint64 { return 2 }\n",
		"py/hello.py":                text(t, hello),
		"py/pair.py":                 head + "class One(ARC4Contract):\n    @arc4.abimethod\n    def a(self) -> UInt64:\n        return UInt64(1)\n\n\nclass Two(ARC4Contract):\n    @arc4.abimethod\n    def b(self) -> UInt64:\n        return UInt64(2)\n",
		"py/broken.py":               head + "class Broken(ARC4Contract):\n    @arc4.abimethod\n    def a(self) -> UInt64:\n        return 'x'\n",
		"py/helper.py":               "from algopy import UInt64, subroutine\n\n\n@subroutine\ndef two() -> UInt64:\n    return UInt64(2)\n",
		"py/record.py":               "from algopy import arc4\n\n\nclass Pair(arc4.Struct):\n    a: arc4.UInt64\n",
		"py/script.py":               "class Deploy(object):\n    pass\n",
		"py/test_hello.py":           text(t, hello),
		"contracts/counter_test.go":  "package contracts\n\nconst text = `\n//tealgo:app\n`\n",
		".venv/lib/x.py":             text(t, hello),
		"env/pyvenv.cfg":             "",
		"env/y.py":                   text(t, hello),
		"node_modules/p/z.go":        text(t, counter),
		"build/out/client/client.py": text(t, hello),
		"notes.txt":                  "//tealgo:app\n",
	}
}

func TestCompileProject(t *testing.T) {
	b := newBench(t, contracts(t))
	stdout, stderr := b.want(1, []string{
		"contracts/counter.go: build/out/contracts/counter (approval 79, clear 4 bytes)\n",
		"contracts/uses/uses.go: build/out/contracts/uses/uses (",
		"py/hello.py: build/out/py/Hello (", "py/pair.py: build/out/py/One (", "py/pair.py: build/out/py/Two (",
	}, []string{
		"contracts/broken.go:5:28: E_TYPE: ", "py/broken.py:7:", "note: MainNet and TestNet do not accept AVM 14 yet, use --target-avm-version 13 for them\n",
		"Error: 2 of 7 contracts failed\n",
	}, "compile")
	if strings.Count(stdout, "\n") != 5 {
		t.Error("other contracts:\n" + stdout)
	}
	if n := strings.Count(stderr, "\n"); n != 4 {
		t.Errorf("%d messages:\n%s", n, stderr)
	}
	built := b.tree("build/out")
	want := []string{"contracts/counter", "contracts/uses/uses", "py/Hello", "py/One", "py/Two"}
	if got := dirs(built); !slices.Equal(got, want) {
		t.Errorf("built %q, want %q", got, want)
	}

	// From a directory below, the project is the same.
	code, _, diag := b.start(os.Args[0], "py", "compile")
	if again := b.tree("build/out"); code != 1 || !maps.Equal(again, built) || !strings.Contains(diag, "E_TYPE") {
		t.Error("from a directory below:", code, diag)
	}

	// One language, with a clean result.
	if err := errors.Join(os.Remove(filepath.Join(b.dir, "py/broken.py")), os.RemoveAll(filepath.Join(b.dir, "build"))); err != nil {
		t.Fatal(err)
	}
	b.want(0, nil, nil, "compile", "python")
	if got := dirs(b.tree("build/out")); !slices.Equal(got, want[2:]) {
		t.Errorf("python: built %q", got)
	}
	b.want(1, nil, nil, "compile", "tealgo")
	if got := dirs(b.tree("build/out")); !slices.Equal(got, want) {
		t.Errorf("tealgo: built %q", got)
	}
	_, stderr = b.want(0, nil, []string{"py/record.py: no contract\n"}, "--verbose", "compile", "py")
	if strings.Contains(stderr, "helper.py") {
		t.Error(stderr)
	}
}

// TestSameBytes compares the files with those of tealgo and tealgo-py.
func TestSameBytes(t *testing.T) {
	tealgo, py := tool(t, "", "./cmd/tealgo"), tool(t, "algopy", "./tealgo-py")
	tariff := []string{"FEE=5", "ROUNDS=3", "OPEN=true", "KEY=0x6c6f77", "CAP=1", "TIER=0"}
	b := newBench(t, map[string]string{
		"counter.go": text(t, counter), "tariff.go": text(t, "m1/testdata/templates/tariff.go"),
		"open.go":  open, // with a finding, which changes no file
		"lsig.go":  "//tealgo:lsig\npackage lsig\n\n//tealgo:sign any allow=rekey,close,asset-close,fee,group\nfunc Approve() bool { return txn.FirstValid > 5 }\n",
		"hello.py": text(t, hello), "records.py": text(t, "algopy/testdata/records.py"),
		// It takes one of the values that the contracts of the project get.
		"toll.py": "from algopy import ARC4Contract, TemplateVar, UInt64, arc4\n\n\nclass Toll(ARC4Contract):\n    @arc4.abimethod\n    def toll(self) -> UInt64:\n        return TemplateVar[UInt64](\"FEE\")\n",
	})
	for i, c := range []struct{ kit, tealgo []string }{
		{nil, nil},
		{[]string{"--target-avm-version", "13"}, []string{"-avm", "13"}},
		{[]string{"-O", "0"}, []string{"-O", "0"}},
		{[]string{"-O2"}, nil},
	} {
		out, theirs := "kit"+string(rune('0'+i)), "own"+string(rune('0'+i))
		args := append([]string{"compile", "--out-dir", out}, c.kit...)
		for n, value := range tariff {
			args = append(args, []string{"-T", "-D"}[n%2], value)
		}
		b.want(0, nil, nil, args...)
		if err := os.Mkdir(filepath.Join(b.dir, theirs), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"counter", "tariff", "lsig", "open"} {
			args := append([]string{"build", "-o", filepath.Join(theirs, name)}, c.tealgo...)
			if name == "tariff" {
				for _, value := range tariff {
					args = append(args, "-D", value)
				}
			}
			if code, _, diag := b.start(tealgo, "", append(args, name+".go")...); code != 0 {
				t.Fatal(diag)
			}
		}
		for name, class := range map[string]string{"hello": "Hello", "records": "Records", "toll": "Toll"} {
			args := append([]string{"build", "-o", name + theirs}, c.tealgo...)
			if name == "toll" {
				args = append(args, "-T", tariff[0])
			}
			if code, _, diag := b.start(py, "", append(args, name+".py")...); code != 0 {
				t.Fatal(diag)
			}
			if err := os.Rename(filepath.Join(b.dir, name+theirs, class), filepath.Join(b.dir, theirs, class)); err != nil {
				t.Fatal(err)
			}
		}
		// Beside a Python contract is its interface for the tools of AlgoKit.
		for _, class := range []string{"Hello", "Records", "Toll"} {
			code, spec, diag := b.start(tealgo, "", "clientspec", filepath.Join(theirs, class))
			if code != 0 {
				t.Fatal(diag)
			}
			b.write(map[string]string{filepath.Join(theirs, class+".arc56.json"): spec})
		}
		if ours, own := b.tree(out), b.tree(theirs); len(own) != 6*8+4+3 || !maps.Equal(ours, own) {
			t.Errorf("%q: %d files differ from %d of the compilers", c.kit, len(ours), len(own))
		}
	}
}

func TestCompilePaths(t *testing.T) {
	one := map[string]string{"a/counter.go": text(t, counter), "a/deep/hello.py": text(t, hello)}
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"without a project", nil, "artifacts/a/counter artifacts/a/deep/Hello"},
		{"a file", []string{"a/counter.go"}, "artifacts/a/counter"},
		{"twice", []string{"a", "a/counter.go", "./a/deep"}, "artifacts/a/counter artifacts/a/deep/Hello"},
		{"out", []string{"--out-dir", "o", "a"}, "o/counter o/deep/Hello"},
		{"out of python", []string{"python", "--out-dir", "o", "a"}, "a/o/deep/Hello"},
		{"option before the language", []string{"--out-dir", "o", "py", "a"}, "a/o/deep/Hello"},
		{"out of tealgo", []string{"tealgo", "--out-dir", "o", "a"}, "o/counter"},
	} {
		b := newBench(t, one)
		b.want(0, nil, nil, append([]string{"compile"}, c.args...)...)
		if got := strings.Join(dirs(b.tree("")), " "); got != c.want {
			t.Errorf("%s: built %s, want %s", c.name, got, c.want)
		}
	}

	// The layout of the Python template of AlgoKit.
	b := newBench(t, map[string]string{
		".algokit.toml":                  "[project]\ntype = 'contract'\nname = 'x'\nartifacts = 'smart_contracts/artifacts'\n",
		"smart_contracts/hello/main.py":  text(t, hello),
		"smart_contracts/hello/setup.py": "import algokit_utils\n", "other/counter.go": text(t, counter),
	})
	b.want(0, nil, nil, "compile")
	if got := dirs(b.tree("smart_contracts/artifacts")); !slices.Equal(got, []string{"hello/Hello", "other/counter"}) {
		t.Error(got)
	}

	// Each contract project of a workspace has its own directory.
	b = newBench(t, map[string]string{
		".algokit.toml":              "[project]\ntype = 'workspace'\nprojects_root_path = 'projects'\n",
		"projects/a/.algokit.toml":   "[project]\ntype = 'contract'\nname = 'a'\n",
		"projects/a/counter.go":      text(t, counter),
		"projects/b/.algokit.toml":   "[project]\ntype = 'contract'\nname = 'b'\nartifacts = 'out'\n",
		"projects/b/hello.py":        text(t, hello),
		"projects/web/.algokit.toml": "[project]\ntype = 'frontend'\nname = 'web'\n",
		"projects/web/counter.go":    broken,
		"projects/none/counter.go":   broken,
	})
	b.want(0, nil, nil, "compile")
	if got := dirs(b.tree("")); !slices.Equal(got, []string{"projects/a/artifacts/counter", "projects/b/out/Hello"}) {
		t.Error("workspace:", got)
	}
	b.want(1, nil, []string{"projects/web/counter.go:5:28: E_TYPE"}, "compile", "projects/web")
}

// TestReplace checks that only an earlier build is replaced, and as a whole.
func TestReplace(t *testing.T) {
	b := newBench(t, map[string]string{"counter.go": text(t, counter)})
	b.want(0, nil, nil, "compile", "--target-avm-version", "13")
	first := b.tree("artifacts")
	b.write(map[string]string{"counter.go": broken})
	b.want(1, nil, []string{"E_TYPE"}, "compile")
	if !maps.Equal(first, b.tree("artifacts")) {
		t.Error("a failed build changed the earlier one")
	}
	b.write(map[string]string{"counter.go": text(t, counter)})
	b.want(0, nil, nil, "compile")
	second := b.tree("artifacts")
	if second["counter/approval.bin"] == first["counter/approval.bin"] || len(second) != len(first) {
		t.Error("the build is not replaced")
	}

	b.write(map[string]string{"artifacts/counter/mine.txt": "x"})
	before := b.tree("artifacts")
	b.want(1, nil, []string{"artifacts/counter stays as it is, because it is no earlier build: it also has mine.txt"}, "compile", "-O", "0")
	if !maps.Equal(before, b.tree("artifacts")) {
		t.Error("a directory with a file of the user changed")
	}
	for name, files := range map[string]map[string]string{
		"no manifest": {"counter/approval.bin": "x"}, "a file": {"counter": "x"}, "another manifest": {"counter/manifest.json": "[]"},
	} {
		b := newBench(t, map[string]string{"counter.go": text(t, counter)})
		for file, data := range files {
			b.write(map[string]string{"artifacts/" + file: data})
		}
		before := b.tree("artifacts")
		b.want(1, nil, []string{"no earlier build"}, "compile")
		if !maps.Equal(before, b.tree("artifacts")) {
			t.Error(name, "is replaced")
		}
	}

	// Two contracts never share a directory, and none goes into that of another.
	for _, files := range []map[string]string{
		{"counter.go": text(t, counter), "counter/x.go": text(t, counter)},
		{"hello.py": text(t, hello), "other.py": text(t, hello)},
		{"hello.py": text(t, hello), "hello.go": text(t, counter)},
	} {
		b := newBench(t, files)
		b.want(1, []string{": artifacts/"}, []string{"is in the way of", "1 of 2 contracts failed"}, "compile")
		if got := dirs(b.tree("artifacts")); len(got) != 1 {
			t.Error(got)
		}
	}
}

func TestCompileWrong(t *testing.T) {
	b := newBench(t, map[string]string{
		"counter.go": text(t, counter), "tariff/tariff.go": text(t, "m1/testdata/templates/tariff.go"), "plain.go": "package plain\n",
		"none.py": "import algopy\n\nclass A(algopy.arc4.Struct):\n    a: algopy.arc4.UInt64\n", "a.txt": "", "empty/x.go": "package x\n",
	})
	usage := "Try 'tealgokit compile -h' for help."
	for _, c := range []struct {
		code int
		diag string
		args []string
	}{
		{2, usage, []string{"nosuch"}},
		{2, "a.txt does not end with .go or .py", []string{"a.txt"}},
		{2, "counter.go does not end with .py", []string{"python", "counter.go"}},
		{2, "none.py does not end with .go", []string{"tealgo", "none.py"}},
		{2, usage, []string{"--nope"}},
		{2, usage, []string{"--target-avm-version", "12"}},
		{2, usage, []string{"--target-avm-version", "x"}},
		{2, usage, []string{"-O", "3"}},
		{2, usage, []string{"--lookup", "x"}},
		{2, "needs the optimizer", []string{"--lookup", "cheap", "-O", "0"}},
		{2, usage, []string{"-T", "FEE"}},
		{2, "FEE is given twice", []string{"-T", "FEE=hunter2", "-D", "FEE=hunter2"}},
		{2, "unknown flag: --output-arc32", []string{"python", "--output-arc32"}},
		{1, "runs no other, so not 5.9.0", []string{"--version", "5.9.0"}},
		{1, "runs no other, so not 5.9.0", []string{"-v", "5.9.0", "python"}},
		{1, "E_DIRECTIVE", []string{"plain.go"}},
		{0, "Warning: no contracts found", []string{"none.py"}},
		{0, "Warning: no contracts found", []string{"empty"}},
		{0, "", []string{"-v", compiler.Version, "counter.go"}},
		{0, "--no-output-teal has no effect", []string{"python", "--no-output-teal", "--no-output-arc32", "--output-source-map", "none.py"}},
		{1, "no contract has a template named NOPE", []string{"-T", "NOPE=hunter2", "counter.go"}},
		{1, "tariff/tariff.go:5:11: E_NAME: template FEE needs a value", []string{"."}},
	} {
		if _, diag := b.want(c.code, nil, []string{c.diag}, append([]string{"compile"}, c.args...)...); strings.Contains(diag, "hunter2") {
			t.Error("a template value is shown:", diag)
		}
	}
}

func TestTree(t *testing.T) {
	b := newBench(t, nil)
	for _, c := range []struct {
		code      int
		out, diag string
		args      []string
	}{
		{2, "", "Error: Missing command.", nil},
		{2, "", "Error: No such command 'nope'.\n", []string{"nope"}},
		{2, "", "Error: No such command 'localnt'. Did you mean localnet?", []string{"localnt"}},
		{2, "", "Error: No such command 'lst'. Did you mean list?", []string{"project", "lst"}},
		{2, "", "Error: No such command 'build', because there is no .algokit.toml here or above.", []string{"project", "run", "build"}},
		{1, "", "Error: there is no .algokit.toml here or above.", []string{"project", "deploy", "localnet"}},
		{0, "", "Warning: there is no .algokit.toml here", []string{"project", "bootstrap", "all", "--no-ci"}},
		{2, "", "Error: unknown flag: --nope", []string{"--nope"}},
		{0, "tealgokit, version ", "", []string{"--version"}},
		{0, "completions", "", []string{"-h"}},
		{0, "no contracts", "", []string{"compile", "--help"}},
		{0, "py-package-manager", "", []string{"config"}},
		{2, "", "Error: No such command 'nope'.", []string{"config", "nope"}},
		{0, "uninstall", "", []string{"--no-color", "--skip-version-check", "completions"}},
		{2, "", "unexpected extra argument (x)", []string{"doctor", "x"}},
	} {
		b.want(c.code, []string{c.out}, []string{c.diag}, c.args...)
	}
	// What other items will add is not there yet, not even as a name.
	out, _ := b.want(0, nil, nil, "--help")
	for _, name := range []string{"deploy", "dispenser"} {
		if strings.Contains(out, "\n  "+name) {
			t.Error("there is a command", name)
		}
	}
}

func TestConfig(t *testing.T) {
	b := newBench(t, nil)
	b.want(1, nil, []string{"nothing changed: without a terminal, name one of docker, podman"}, "config", "container-engine")
	b.want(2, nil, []string{"Invalid value: 'lxc' is not one of 'docker', 'podman'."}, "config", "container-engine", "lxc")
	b.want(2, nil, []string{"extra argument (uv)"}, "config", "py-package-manager", "uv", "uv")
	b.want(0, []string{"Container engine set to `podman`\n"}, nil, "config", "container-engine", "podman", "--force")
	b.want(0, []string{"Python package manager set to `uv`\n"}, nil, "config", "py-package-manager", "uv")
	b.want(0, []string{"JavaScript package manager set to `pnpm`\n"}, nil, "config", "js-package-manager", "pnpm")
	path := filepath.Join(b.home, "config/tealgokit/config.toml")
	want := "container-engine = \"podman\"\njs-package-manager = \"pnpm\"\npy-package-manager = \"uv\"\n"
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Errorf("%v %s", err, got)
	}
	out, _, _ := b.doctor(0)
	if !strings.Contains(out, "\npodman: ") || strings.Contains(out, "\ndocker: ") || strings.Contains(out, "\npoetry: ") {
		t.Error("doctor asks for other programs:\n" + out)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.want(1, nil, []string{"config.toml"}, "config", "container-engine", "docker")
	if got, _ := os.ReadFile(path); string(got) != "x" {
		t.Error("a file that cannot be read is overwritten")
	}
}

func (b *bench) doctor(want int) (out, diag string, code int) {
	b.Helper()
	code, out, diag = b.kit("doctor")
	if code != want {
		b.Errorf("doctor: exit code %d, want %d\n%s%s", code, want, out, diag)
	}
	return out, diag, code
}

func TestDoctor(t *testing.T) {
	b := newBench(t, nil)
	if out, _, _ := b.doctor(0); !strings.Contains(out, "\ngo: go version go") || !strings.Contains(out, "project: none") {
		t.Error(out)
	}
	b.write(map[string]string{
		".algokit.toml": "[algokit]\nmin_version = 'v2.0.0'\n[project]\ntype = 'workspace'\nprojects_root_path = 'p'\n",
		"p/a/.algokit.toml": "color = 1\n[project]\ntype = 'contract'\nname = 'alpha'\nartifcts = 'x'\n[project.run]\nbuild = { commands = ['x'] }\n" +
			"test = { commands = ['x'], description = 'x' }\n[project.deploy]\ncommand = 'x'\n[project.deploy.localnet]\nenvironment_secrets = []\n[generate.c]\npath = 'x'\n[bootstrap]\nx = 1\n[package_manager]\npython = 'uv'\n",
		"p/b/readme": "",
	})
	out, _, _ := b.doctor(0)
	for _, want := range []string{
		"\nproject: work, type workspace, in " + plain(b.dir) + "\n", "\n  wants AlgoKit: v2.0.0 or later, tealgokit follows 2.10.2\n",
		"\n  project: alpha, type contract, in " + plain(b.dir) + "/p/a\n    builds go to: " + plain(b.dir) + "/p/a/artifacts\n",
		"\n    not used yet: bootstrap\n",
		"\n    ignored, AlgoKit has no such key: color, project.artifcts\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	b.want(0, nil, []string{"p/a/.algokit.toml: AlgoKit has no such key, so it is ignored: color, project.artifcts\n"}, "compile")

	for text, want := range map[string]string{
		"[project\n":                      ".algokit.toml: toml: line 2",
		"[project]\nname = 1\n":           ".algokit.toml: toml: line 2",
		"[project]\ntype = 'workspace'\n": "needs project.projects_root_path",
		"[project]\ntype = 'workspace'\nprojects_root_path = 'nosuch'\n": "project.projects_root_path: ",
		"[project.run]\ntest = 'x'\n":                                    "project.run.test: expected a table",
		"[project.run]\ntest = { commands = 'x' }\n":                     "project.run.test: commands is not a list",
		"[project.run]\ntest = { commands = [1] }\n":                     "project.run.test: commands is not a list",
		"[project.run]\ntest = { commands = ['x'], dir = 1 }\n":          "project.run.test: dir is not a text",
	} {
		b := newBench(t, map[string]string{".algokit.toml": text, "counter.go": counter})
		for _, name := range []string{"doctor", "compile", "test"} {
			b.want(1, nil, []string{want}, name)
		}
	}

	// The clipboard: none, then one that keeps the text in a file.
	b = newBench(t, nil)
	golang, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(b.dir, "../bin")
	faketest.Link(t, golang, filepath.Join(bin, "go"))
	b.env = append(b.env, "PATH="+bin)
	b.want(0, []string{"\ngo: go version"}, nil, "doctor")
	if runtime.GOOS == "linux" { // elsewhere this would change the clipboard of whoever runs the test
		b.want(1, []string{"\ngo: go version"}, []string{"Error: cannot copy: No clipboard utilities available"}, "doctor", "-c")
		b.write(map[string]string{"../bin/xclip": "#!/bin/sh\nexec /bin/cat >copied\n"})
		if err := os.Chmod(filepath.Join(bin, "xclip"), 0o755); err != nil {
			t.Fatal(err)
		}
		out, _ := b.want(0, nil, nil, "doctor", "--copy-to-clipboard")
		if got := b.tree("")["copied"]; got != out {
			t.Errorf("copied %q", got)
		}
	}

	// Without Go there are no tests.
	b = newBench(t, nil)
	b.env = slices.DeleteFunc(b.env, func(s string) bool { return strings.HasPrefix(s, "PATH=") })
	b.want(1, []string{"\ngo: not found, needed to run the tests of a Go module\n"}, []string{"Error: go is missing"}, "doctor")
}

func TestTest(t *testing.T) {
	const module, good = "module demo\n\ngo 1.27.0\n", "package demo\n\nimport \"testing\"\n\nfunc TestGood(t *testing.T) { t.Log(\"it ran\") }\nfunc TestBad(t *testing.T) { t.Fatal(\"bad\") }\n"
	b := newBench(t, nil)
	b.want(1, nil, []string{"Error: no tests"}, "test")
	b.write(map[string]string{"go.mod": module, "demo_test.go": good})
	b.want(1, []string{"--- FAIL: TestBad"}, []string{"Error: the tests failed in work"}, "test")
	b.want(0, []string{"it ran"}, nil, "test", "--", "-run", "Good", "-v")
	b.want(2, nil, []string{"Try 'tealgokit test -h' for help."}, "test", "-run", "Good")

	// The project file has its own commands. One of them is this program, which
	// then takes the default.
	b.write(map[string]string{
		".algokit.toml": "[project.run]\ntest = { commands = ['printenv FROM', 'tealgokit test --'], env_file = '.env' }\n", ".env": "FROM=file\n",
	})
	b.want(0, []string{"file\n", "it ran"}, nil, "test", "--", "-run", "Good", "-v")
	b.env = append(b.env, "FROM=outside")
	b.want(0, []string{"outside\n"}, nil, "test", "--", "-run", "Good")
	b.write(map[string]string{".algokit.toml": "[project.run]\ntest = { commands = ['echo \"a  b\" $HOME | cat', 'false', 'echo never'], env_file = 'nosuch' }\n"})
	out, _ := b.want(1, []string{"a  b $HOME | cat\n"}, []string{"there is no nosuch", "false: exit status 1"}, "test")
	if strings.Contains(out, "never") {
		t.Error("a command ran after a failure")
	}
	// A program of the project, with the separators of the system.
	b.put("tools/fails")
	b.write(map[string]string{".algokit.toml": "[project.run]\ntest = { commands = ['" + filepath.FromSlash("tools/fails") + " \"a  b\"'] }\n", "sub/x": ""})
	if code, out, diag := b.start(os.Args[0], "sub", "test"); code != 1 || out != "a  b\n" || !strings.Contains(diag, ": exit status 7") {
		t.Error(code, out, diag)
	}
	for _, command := range []string{"", "echo 'a"} {
		if command != "" && runtime.GOOS == "windows" {
			continue // where ' is a character like others
		}
		b.write(map[string]string{".algokit.toml": "[project.run]\ntest = { commands = [\"" + command + "\"] }\n"})
		b.want(1, nil, []string{"cannot read the command"}, "test")
	}
	b.write(map[string]string{".algokit.toml": "[project.run]\ntest = { commands = ['x'], env_file = '.env' }\n", ".env": "hunter2 = 'x\n"})
	if _, diag := b.want(1, nil, []string{".env cannot be read"}, "test"); strings.Contains(diag, "hunter2") {
		t.Error(diag)
	}

	b = newBench(t, map[string]string{
		".algokit.toml":     "[project]\ntype = 'workspace'\nprojects_root_path = 'p'\n[project.run]\ntest = ['b', 'a']\n",
		"p/a/.algokit.toml": "[project]\nname = 'first'\n[project.run]\ntest = { commands = ['false'] }\n",
		"p/b/.algokit.toml": "[project]\nname = 'second'\n[project.run]\ntest = { commands = ['pwd'], dir = 'sub' }\n", "p/b/sub/x": "",
		"p/c/.algokit.toml": "[project]\nname = 'third'\n",
	})
	b.want(1, []string{b.dir + "/p/b/sub\n"}, []string{"third: no tests", "Error: the tests failed in first\n"}, "--verbose", "test")
}

func TestCompletions(t *testing.T) {
	b := newBench(t, nil)
	b.want(0, []string{"compile", "config", ":4"}, nil, "__complete", "co")
	b.want(0, []string{"docker\npodman\n"}, nil, "__complete", "config", "container-engine", "")
	b.want(2, nil, []string{"Invalid value for '--shell': 'fish' is not one of 'bash', 'zsh'."}, "completions", "install", "--shell", "fish")
	if runtime.GOOS == "windows" {
		for _, name := range []string{"install", "uninstall"} {
			b.want(1, nil, []string{"there are no completions for the shells of Windows"}, "completions", name)
		}
		if left := b.tree("../home"); len(left) != 0 {
			t.Error("files were written:", left)
		}
		return
	}
	profile := filepath.Join(b.home, ".bashrc")
	const mine = "alias a=b" // without an end of line
	if err := os.WriteFile(profile, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	b.want(0, []string{"Completions are not installed for bash"}, nil, "completions", "uninstall")
	b.want(0, []string{"installed for bash"}, nil, "completions", "install")
	b.want(0, []string{"already"}, nil, "completions", "install", "--shell", "bash")
	line := ". " + b.home + "/config/tealgokit/completions.bash\n"
	if got, _ := os.ReadFile(profile); string(got) != mine+"\n"+line {
		t.Errorf("%s", got)
	}
	if info, err := os.Stat(profile); err != nil || info.Mode().Perm() != 0o600 {
		t.Error("the mode of the profile changed", err)
	}
	if code, out, diag := b.start("bash", "", "-c", ". ~/.bashrc && complete -p tealgokit"); code != 0 || !strings.Contains(out, "__start_tealgokit") {
		t.Error(out, diag)
	}
	b.want(0, []string{"removed for bash"}, nil, "completions", "uninstall")
	if got, _ := os.ReadFile(profile); string(got) != mine+"\n" {
		t.Errorf("%s", got)
	}
	if left := b.tree(filepath.Join("..", "home", "config")); len(left) != 0 {
		t.Error("files are left")
	}
	b.env = append(b.env, "SHELL=/bin/fish")
	b.want(1, nil, []string{"cannot tell the shell"}, "completions", "install")
	b.want(0, []string{"installed for zsh"}, nil, "completions", "install", "--shell", "zsh")
	if zsh, err := exec.LookPath("zsh"); err == nil {
		if code, out, diag := b.start(zsh, "", "-fc", ". ~/.zshrc && print $_comps[tealgokit]"); code != 0 || !strings.Contains(out, "_tealgokit") {
			t.Error(out, diag)
		}
	} else {
		t.Log("no zsh here, its script was not run")
	}
}

// TestAlgoKit runs the same command lines with AlgoKit, whose path is in
// ALGOKIT, and compares exit codes and what both read in the project file.
func TestAlgoKit(t *testing.T) {
	algokit := os.Getenv("ALGOKIT")
	if algokit == "" {
		t.Skip("ALGOKIT is not set")
	}
	if runtime.GOOS != "linux" {
		t.Skip("only Linux")
	}
	member := func(name, rest string) string { return "[project]\ntype = 'contract'\nname = '" + name + "'\n" + rest }
	b := newBench(t, map[string]string{
		".algokit.toml":        "strange = 1\n[algokit]\nmin_version = 'v2.0.0'\nstrange = 1\n[project]\ntype = 'workspace'\nprojects_root_path = 'p'\n[nobody]\nx = 1\n",
		"p/pass/.algokit.toml": member("pass", "[project.run]\ntest = { commands = ['echo \"a  b\" $HOME | cat', 'printenv FROM', 'echo last'], env_file = '.env', description = 'x', more = 1 }\n[generate.x]\npath = 'x'\n"),
		"p/pass/.env":          "FROM='the file' # not this\n",
		"p/fail/.algokit.toml": member("fail", "[project.run]\ntest = { commands = ['bash -c \"exit 7\"'] }\n"),
		"p/none/.algokit.toml": member("none", "[project.run]\ntest = { commands = ['nosuchcommand'] }\n"),
		"p/dir/.algokit.toml":  member("dir", "[project.run]\ntest = { commands = ['cat x'], dir = 'sub' }\n"),
		"p/dir/sub/x":          "in sub\n",
		"p/readme/readme":      "",
	})
	theirs := func(dir string, args ...string) (int, string, string) {
		t.Helper()
		return b.start(algokit, dir, append([]string{"--skip-version-check"}, args...)...)
	}
	for _, args := range [][]string{
		{}, {"nope"}, {"--nope"}, {"--version"}, {"-h"}, {"compile", "-h"}, {"compile", "--nope"}, {"config"}, {"config", "nope"}, {"completions"}, {"completions", "nope"},
		{"config", "container-engine"}, {"config", "container-engine", "lxc"}, {"config", "container-engine", "docker", "-f"}, {"config", "container-engine", "podman"},
		{"config", "py-package-manager"}, {"config", "py-package-manager", "pip"}, {"config", "py-package-manager", "poetry"},
		{"config", "js-package-manager"}, {"config", "js-package-manager", "yarn"}, {"config", "js-package-manager", "npm"},
		{"completions", "install", "x"}, {"completions", "install", "--shell", "fish"}, {"completions", "install", "--shell", "zsh"},
		{"completions", "install"}, {"completions", "install"}, {"completions", "uninstall"}, {"completions", "uninstall"}, {"doctor", "x"}, {"doctor", "--nope"},
	} {
		want, _, _ := theirs("", args...)
		if got, out, diag := b.kit(args...); got != want {
			t.Errorf("%q: exit code %d, AlgoKit has %d\n%s%s", args, got, want, out, diag)
		}
	}
	_, list, _ := theirs("", "project", "list")
	out, _, _ := b.doctor(0)
	for _, name := range []string{"pass", "fail", "none", "dir"} {
		if !strings.Contains(list, "- "+name+" (") || !strings.Contains(out, "  project: "+name+", type contract") {
			t.Errorf("%s is not in both lists:\n%s\n%s", name, list, out)
		}
		dir := filepath.Join("p", name)
		want, told, _ := theirs(dir, "project", "run", "test", "--", "more", "--than=one")
		got, out, diag := b.start(os.Args[0], dir, "test", "--", "more", "--than=one")
		if got != want {
			t.Errorf("tests of %s: exit code %d, AlgoKit has %d\n%s%s", name, got, want, out, diag)
		}
		for line := range strings.Lines(out) {
			if !strings.Contains(told, line) {
				t.Errorf("tests of %s: AlgoKit does not print %q:\n%s", name, line, told)
			}
		}
	}
	if a, b := strings.Count(list, "\n  - "), strings.Count(out, "\n  project: "); a != 4 || a != b {
		t.Errorf("%d projects, AlgoKit has %d", b, a)
	}
}
