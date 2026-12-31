package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	_ "github.com/AlgoNode/tealgo/internal/nofallback"
)

func TestTealGoHelp(t *testing.T) {
	var out, diag strings.Builder
	code := run([]string{"--help"}, &out, &diag)
	if code != 0 || diag.Len() != 0 || !strings.Contains(out.String(), "TealGo "+compiler.Language+" (compiler "+compiler.Version+")\n") || !strings.Contains(out.String(), "tealgo build -o DIR") {
		t.Fatalf("exit %d, diagnostics %q, help %q", code, diag.String(), out.String())
	}
}

// note is all that a good build for AVM 14 says.
const note = "note: MainNet and TestNet do not accept AVM 14 yet, use -avm 13 for them\n"

func TestBuildNeedsDirectory(t *testing.T) {
	const source = "../../docs/examples/testdata/oracle.go"
	for _, args := range [][]string{{"build", source}, {"build", "-avm", "13", source}} {
		var out, diag strings.Builder
		code := run(args, &out, &diag)
		if code != 2 || out.Len() != 0 || !strings.HasPrefix(diag.String(), "add -o DIR, a new directory for the files of the build: tealgo build -o out "+source+"\n") {
			t.Fatalf("exit %d, diagnostics %q, output %q", code, diag.String(), out.String())
		}
	}
}

func TestBuild(t *testing.T) {
	dir := t.TempDir()
	good, bad := "../../m1/testdata/counter.go", filepath.Join(dir, "bad.go")
	if err := os.WriteFile(bad, []byte("//tealgo:app\npackage p\n"), 0600); err != nil {
		t.Fatal(err)
	}
	build := func(source, out string) (int, string) {
		var stdout, diag strings.Builder
		code := run([]string{"build", "-o", out, source}, &stdout, &diag)
		if stdout.Len() != 0 {
			t.Fatal("unexpected output", stdout.String())
		}
		return code, diag.String()
	}
	list := func(path string) string {
		entries, err := os.ReadDir(path)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return strings.Join(names, " ")
	}
	out := filepath.Join(dir, "out")
	if code, diag := build(good, out); code != 0 || diag != note {
		t.Fatal(code, diag)
	}
	const files = "approval.bin approval.map.json approval.teal clear.bin clear.map.json clear.teal contract.arc56.json manifest.json"
	if got := list(out); got != files {
		t.Fatal(got)
	}
	var spec, diag strings.Builder
	if code := run([]string{"clientspec", out}, &spec, &diag); code != 0 || !strings.Contains(spec.String(), `"byteCode":{"approval":"D`) {
		t.Fatal(code, diag.String(), spec.String())
	}
	if code := run([]string{"clientspec", dir}, &spec, &diag); code != 1 || !strings.Contains(diag.String(), "the build has no manifest.json") {
		t.Fatal(code, diag.String())
	}
	if code, diag := build(good, out); code != 1 || !strings.Contains(diag, "E_OUTPUT") || list(out) != files {
		t.Fatal("overwrote a destination", code, diag)
	}
	if code, diag := build(filepath.Join(dir, "missing.go"), filepath.Join(dir, "none")); code != 1 || !strings.Contains(diag, "missing.go:1:1: E_INPUT: ") {
		t.Fatal(code, diag)
	}
	for _, source := range []string{bad, "main_test.go", filepath.Join(dir, "missing.go")} {
		if code, diag := build(source, filepath.Join(dir, "none")); code != 1 || diag == "" {
			t.Fatal(source, code, diag)
		}
	}
	if code, diag := build(good, filepath.Join(dir, "missing", "out")); code != 1 || !strings.Contains(diag, "E_OUTPUT") {
		t.Fatal("built into a missing parent", code, diag)
	}
	if got := list(dir); got != "bad.go out" {
		t.Fatal("left files behind: ", got)
	}
}

func TestNeedsGoFile(t *testing.T) {
	dir := t.TempDir()
	source, out := filepath.Join(dir, "contract.txt"), filepath.Join(dir, "out")
	if err := os.WriteFile(source, []byte("//tealgo:app\npackage p\n//tealgo:method\nfunc F() {}\n//tealgo:clear\nfunc Clear() bool { return true }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, diag strings.Builder
	if code := run([]string{"build", "-o", out, source}, &stdout, &diag); code == 0 || !strings.Contains(diag.String(), "E_INPUT") {
		t.Fatalf("exit %d: %s", code, &diag)
	}
}

func TestTemplateValues(t *testing.T) {
	dir := t.TempDir()
	const source = "../../m1/testdata/templates/tariff.go"
	good := []string{"-D", "FEE=5", "-D", "ROUNDS=2", "-D", "OPEN=false", "-D", `KEY="a=b"`, "-D", "CAP=1", "-D", "TIER=2"}
	build := func(name string, options ...string) (int, string) {
		var out, diag strings.Builder
		args := append([]string{"build", "-o", filepath.Join(dir, name)}, options...)
		code := run(append(args, source), &out, &diag)
		if out.Len() != 0 {
			t.Fatal("unexpected output", out.String())
		}
		return code, diag.String()
	}
	if code, diag := build("out", good...); code != 0 || diag != note {
		t.Fatal(code, diag)
	}
	manifest, err := os.ReadFile(filepath.Join(dir, "out", "manifest.json"))
	if err != nil || !strings.Contains(string(manifest), `{"name":"KEY","type":"bytes","value":"0x613d62"}`) {
		t.Fatal(err, string(manifest))
	}
	with := func(more ...string) []string { return append(append([]string{}, good...), more...) }
	for _, tc := range []struct {
		code    int
		diag    string
		options []string
	}{
		{1, "tariff.go:5:11: E_NAME: template FEE ", good[2:]},
		{1, "tariff.go:1:1: E_NAME: no template is named \"MORE\"", with("-D", "MORE=1")},
		{1, "tariff.go:5:11: E_TYPE: the value of template FEE ", append([]string{"-D", "FEE=hunter2"}, good[2:]...)},
		{2, "-D FEE is given twice", with("-D", "FEE=hunter2")},
		{2, "-D needs NAME=VALUE", with("-D", "hunter2")},
		{2, "-D needs NAME=VALUE", with("-D", "=hunter2")},
		{2, "name the source file", with("-D")},
		{2, "not defined: -DMORE", with("-DMORE=hunter2")},
	} {
		if code, diag := build("none", tc.options...); code != tc.code || strings.Contains(diag, note) || !strings.Contains(diag, tc.diag) || strings.Contains(diag, "hunter2") {
			t.Errorf("%v: exit %d, %s", tc.options, code, diag)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatal("left files behind", entries, err)
	}
}

func TestOptions(t *testing.T) {
	dir := t.TempDir()
	build := func(name string, args ...string) (string, string) {
		var out, diag strings.Builder
		args = append([]string{"build", "-o", filepath.Join(dir, name)}, args...)
		code := run(args, &out, &diag)
		listing, _ := os.ReadFile(filepath.Join(dir, name, "approval.teal"))
		manifest, _ := os.ReadFile(filepath.Join(dir, name, "manifest.json"))
		return string(listing) + string(manifest), fmt.Sprint(code, " ", diag.String(), out.String())
	}
	const counter, work, tariff = "../../m1/testdata/counter.go", "../../m1/testdata/work.go", "../../m1/testdata/templates/tariff.go"
	seen := map[string]string{}
	for i, c := range []struct {
		args                   []string
		pragma, target, absent string
	}{
		{nil, "#pragma version 14\n", "ConsensusFuture", `"optimize"`},
		{[]string{"-avm", "14", "-O", "1"}, "#pragma version 14\n", "ConsensusFuture", `"optimize"`},
		{[]string{"-avm", "13"}, "#pragma version 13\n", "ConsensusV43", `"optimize"`},
		{[]string{"-O", "0"}, "#pragma version 14\n", `"optimize":0`, "ConsensusV43"},
		{[]string{"-O", "0", "-avm", "13"}, "#pragma version 13\n", `"optimize":0`, "ConsensusFuture"},
	} {
		text, diag := build(fmt.Sprint("out", i), append(c.args, counter)...)
		want := "0 "
		if strings.HasSuffix(c.pragma, " 14\n") {
			want += note
		}
		if diag != want || !strings.HasPrefix(text, c.pragma) || !strings.Contains(text, c.target) || strings.Contains(text, c.absent) {
			t.Errorf("%v: %s\n%s", c.args, diag, text)
		}
		seen[text] = fmt.Sprint(c.args)
	}
	if _, diag := build("signature", work); diag != "0 "+note {
		t.Error("a signature program:", diag)
	}
	if len(seen) != 4 { // the first two are the same build
		t.Error("builds with different options are equal:", seen)
	}
	if _, diag := build("mixed", "-D", "FEE=5", "-avm", "13", "-D", "ROUNDS=2", "-D", "OPEN=false", "-O", "0", "-D", `KEY="k"`, "-D", "CAP=1", "-D", "TIER=2", tariff); diag != "0 " {
		t.Error(diag)
	}
	for _, c := range []struct {
		want string
		args []string
	}{
		{"1 work.go:13:12: E_TARGET: sumhash512 is not in AVM 13\n", []string{"-avm", "13", work}},
		{"2 -avm needs one of [13 14]", []string{"-avm", "12", counter}},
		{"2 -avm needs one of [13 14]", []string{"-avm", "013", counter}},
		{"2 -avm is given twice", []string{"-avm", "13", "-avm", "14", counter}},
		{"2 -O needs 0 or 1", []string{"-O", "2", counter}},
		{"2 -lookup needs one of [auto cheap match]", []string{"-lookup", "fast", counter}},
		{"2 -lookup cheap needs -O 1", []string{"-lookup", "cheap", "-O", "0", counter}},
		{"2 -O is given twice", []string{"-O", "0", "-O", "0", counter}},
		{"2 name the source file", []string{"-avm", counter}},
		{"2 flag needs an argument: -avm", []string{counter, "-avm"}},
		{"2 flag provided but not defined: -x", []string{"-x", "1", counter}},
		{"2 one source file at a time, not ", []string{counter, work}},
		{"2 invalid value \"b\" for flag -o: expected one directory", []string{counter, "-o", "b"}},
	} {
		if _, diag := build("none", c.args...); !strings.HasPrefix(diag, c.want) {
			t.Errorf("%v: %s", c.args, diag)
		}
	}
}

// TestOrder gives the same build with its arguments in other orders, and wants
// every wrong call to say what is wrong before the usage.
func TestOrder(t *testing.T) {
	const counter = "../../m1/testdata/counter.go"
	dir := t.TempDir()
	run := func(args ...string) string {
		var out, diag strings.Builder
		return fmt.Sprint(run(args, &out, &diag), " ", diag.String(), out.String())
	}
	var first string
	for i, args := range [][]string{
		{"-o", "DIR", "-avm", "13", "-O", "0", counter},
		{"-avm", "13", "-o", "DIR", "-O", "0", counter},
		{counter, "-O", "0", "-avm", "13", "-o", "DIR"},
		{"-O=0", counter, "--avm=13", "-o=DIR"},
	} {
		to := filepath.Join(dir, fmt.Sprint(i))
		for n := range args {
			args[n] = strings.Replace(args[n], "DIR", to, 1)
		}
		if got := run(append([]string{"build"}, args...)...); got != "0 " {
			t.Fatal(args, got)
		}
		text, err := os.ReadFile(filepath.Join(to, "manifest.json"))
		if i == 0 {
			first = string(text)
		}
		if err != nil || string(text) != first {
			t.Error(args, err, string(text))
		}
	}
	for _, c := range [][]string{
		{"2 name a command"},
		{`2 there is no command "deploy"`, "deploy", counter},
		{"2 wrong number of arguments for clientspec", "clientspec"},
		{"2 name the source file", "build"},
		{"2 name the source file", "build", "-o", filepath.Join(dir, "none")},
		{"2 add -o DIR", "build", counter},
		{"2 add -o DIR", "build", "-avm", "13", counter},
		{"0 TealGo ", "build", "-h"},
	} {
		if got := run(c[1:]...); !strings.HasPrefix(got, c[0]) || !strings.Contains(got, "\nusage: ") {
			t.Errorf("%q: %s", c[1:], got)
		}
	}
}

func TestAsm(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.teal")
	write := func(text string) {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	asm := func(args ...string) (int, string) {
		var out, diag strings.Builder
		code := run(append([]string{"asm"}, args...), &out, &diag)
		if out.Len() != 0 {
			t.Error("unexpected output", out.String())
		}
		return code, diag.String()
	}
	write("#pragma version 13\nint 1\nreturn\n")
	if code, diag := asm(file); code != 0 || diag != "" {
		t.Fatal(code, diag)
	}
	if code, diag := asm("-o", filepath.Join(dir, "b.tok"), file); code != 0 || diag != "" {
		t.Fatal(code, diag)
	}
	for name, start := range map[string]string{"a.bin": "\x0d", "b.tok": "\x0d", "a.map.json": "{", "b.map.json": "{"} {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !strings.HasPrefix(string(data), start) {
			t.Errorf("%s: %q %v", name, data, err)
		}
	}
	before, _ := os.ReadFile(filepath.Join(dir, "a.bin"))
	write("#pragma version 13\nint 1\n int x\nnope\n")
	want := file + ":3:6: \"x\" is not a number\n" + file + ":4:1: version 13 has no instruction nope\n"
	if code, diag := asm(file); code != 1 || diag != want {
		t.Errorf("exit %d: %s", code, diag)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "a.bin")); string(after) != string(before) {
		t.Error("a refused file changed the program")
	}
	for _, args := range [][]string{{filepath.Join(dir, "a.bin")}, {filepath.Join(dir, "none.teal")}, {"-o", file, file}} {
		if code, diag := asm(args...); code != 1 || diag == "" {
			t.Errorf("%q: exit %d, %q", args, code, diag)
		}
	}
	if code, _ := asm(); code == 0 {
		t.Error("no file is no error")
	}
}

func TestInterface(t *testing.T) {
	dir := t.TempDir()
	if code := run([]string{"build", "-o", filepath.Join(dir, "out"), "../../stdlib/testdata/token.go"}, io.Discard, io.Discard); code != 0 {
		t.Fatal(code)
	}
	file := filepath.Join(dir, "out", "contract.arc56.json")
	for _, c := range []struct {
		code       int
		want, diag string
		args       []string
	}{
		{0, "\tArc200_transfer(", "", []string{file}},
		{0, "type Coin interface {", "", []string{"-name", "Coin", "-m", "arc200_transfer", "-m", "arc200_balanceOf", file}},
		{1, "", "the file has no method nothing", []string{"-m", "nothing", file}},
		{1, "", "no such file", []string{file + "x"}},
		{2, "", "expected one -name", []string{"-name", file}},
		{2, "", "expected one -name", []string{"-name", "A", "-name", "B", file}},
	} {
		var out, diag strings.Builder
		code := run(append([]string{"interface"}, c.args...), &out, &diag)
		if code != c.code || !strings.Contains(out.String(), c.want) || !strings.Contains(diag.String(), c.diag) || (c.diag == "") != (diag.Len() == 0) {
			t.Errorf("%q: exit %d\n%s%s", c.args, code, &out, &diag)
		}
	}
}

// A build prints findings and succeeds with the same files. Only vet prints
// hints, and fails on findings.
func TestVet(t *testing.T) {
	const top = "//tealgo:app global=1,0\npackage p\nvar n = Global[uint64](\"n\")\n//tealgo:create\nfunc Create() {}\n" +
		"//tealgo:clear\nfunc Clear() bool { return true }\n"
	const send = "itxn.Submit(itxn.Payment{Receiver: to, Amount: 5, Fee: 0})"
	dir := t.TempDir()
	write := func(name, body string) string {
		name = filepath.Join(dir, name)
		if err := os.WriteFile(name, []byte(top+body), 0600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	call := func(args ...string) (int, string, string) {
		var out, diag strings.Builder
		code := run(args, &out, &diag)
		return code, out.String(), diag.String()
	}
	wrong := write("wrong.go", "//tealgo:method\nfunc F(to address) { "+send+" }\n//tealgo:method\nfunc G(x uint64) { n = x }\n")
	asks := write("asks.go", "//tealgo:method\nfunc G(x uint64) { n = x }\n")
	right := write("right.go", "//tealgo:method\nfunc G() uint64 { return n }\n")
	bad := write("bad.go", "//tealgo:method\nfunc G() uint64 { return m }\n")
	const line = "wrong.go:9:47: finding: payout-address: "
	if code, out, diag := call("vet", wrong); code != 1 || diag != "" || !strings.HasPrefix(out, line) || !strings.Contains(out, "\nwrong.go:11:20: hint: open-write: ") {
		t.Fatal(code, out, diag)
	}
	if code, out, diag := call("vet", asks); code != 0 || diag != "" || !strings.HasPrefix(out, "asks.go:9:20: hint: open-write: ") {
		t.Fatal(code, out, diag)
	}
	if code, out, diag := call("vet", right); code != 0 || out+diag != "" {
		t.Fatal(code, out, diag)
	}
	for _, args := range [][]string{{"vet", bad}, {"vet", filepath.Join(dir, "none.go")}, {"vet", "-x", right}, {"vet", "-json", "-avm", "9", right}, {"vet", "-o", "x", right}, {"vet"}} {
		if code, out, diag := call(args...); code != 2 || out != "" || diag == "" {
			t.Fatal(args, code, out, diag)
		}
	}
	code, out, _ := call("vet", "-json", wrong)
	var rows []struct {
		File, Rule, Level, Message, Repair string
		Line, Column                       int
		Methods                            []string
	}
	if err := json.Unmarshal([]byte(out), &rows); err != nil || code != 1 || len(rows) != 2 {
		t.Fatal(code, out, err)
	}
	if r := rows[0]; r.File != "wrong.go" || r.Line != 9 || r.Column != 47 || r.Rule != "payout-address" || r.Level != "finding" || r.Message == "" ||
		r.Repair == "" || len(r.Methods) != 1 || r.Methods[0] != "f(address)void" || rows[1].Level != "hint" {
		t.Fatal(out)
	}
	if code, text, diag := call("vet", wrong, "-avm", "13", "-json"); code != 1 || text != out || diag != "" {
		t.Error("other order:", code, text, diag)
	}
	// Every option of build but -o, also those that change nothing here.
	if code, text, diag := call("vet", "-debug", wrong, "--strict", "-O", "0", "-lookup", "match", "-avm", "13", "-json"); code != 1 || text != out || diag != "" {
		t.Error("vet with all options", code, text, diag)
	}
	if code, out, diag := call("vet", "-debug", "--strict", asks); code != 0 || diag != "" || !strings.HasPrefix(out, "asks.go:9:20: hint: open-write: ") {
		t.Error("vet with the options of a strict build", code, out, diag)
	}
	if code, out, _ := call("vet", "-json", right); code != 0 || out != "[]\n" {
		t.Fatal(code, out)
	}
	// A hint on style comes last and fails nothing. A build does not name it.
	style := write("style.go", "//tealgo:method\nfunc F(b bytes) { Assert(Len(b) > 5) }\n//tealgo:method\nfunc G(x uint64) { n = x }\n")
	if code, out, diag := call("vet", style); code != 0 || diag != "" || strings.Count(out, "\n") != 2 || !strings.HasPrefix(out, "style.go:11:20: hint: open-write: ") ||
		!strings.HasSuffix(out, "\nstyle.go:9:26: hint: shorter-form: Go has len for this. Repair: write len(b)\n") {
		t.Error(code, out, diag)
	}
	if code, out, _ := call("vet", "-json", style); code != 0 || strings.Count(out, `"level": "hint"`) != 2 || strings.Count(out, `"group": "style"`) != 1 {
		t.Error(code, out)
	}
	if code, _, diag := call("build", "--strict", "-o", filepath.Join(dir, "styled"), style); code != 0 || !strings.Contains(diag, "open-write") || strings.Contains(diag, "shorter-form") {
		t.Error(code, diag)
	}
	if code, out, diag := call("build", "-o", filepath.Join(dir, "out"), wrong); code != 0 || out != "" || !strings.HasPrefix(diag, line) || !strings.HasSuffix(diag, "\n"+note) || strings.Contains(diag, "hint") {
		t.Fatal(code, out, diag)
	}
	if _, err := os.Stat(filepath.Join(dir, "out", "approval.bin")); err != nil {
		t.Fatal(err)
	}
}

// A strict build stops at a finding, not at a hint, and changes no file.
func TestStrict(t *testing.T) {
	const top = "//tealgo:app global=1,0\npackage p\nvar n = Global[uint64](\"n\")\n//tealgo:create\nfunc Create() {}\n" +
		"//tealgo:clear\nfunc Clear() bool { return true }\n"
	const drip = "//tealgo:method\nfunc F(to address) { itxn.Submit(itxn.Payment{Receiver: to, Amount: 5, Fee: 0}) }\n"
	const allow = "//tealgo:allow payout-address \"a tap for tests\"\n"
	const shared = "//tealgo:package\npackage pays\nfunc Drip(to address) { itxn.Submit(itxn.Payment{Receiver: to, Amount: 5, Fee: 0}) }\n"
	dir := t.TempDir()
	write := func(name, text string) string {
		name = filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	write("go.mod", "module example.org/p\n\ngo 1.27\n")
	write("testdata/pays/pays.go", shared)
	for _, c := range []struct {
		name, text, rule string
		code             int
	}{
		{"finding", top + drip, ": finding: payout-address: ", 1},
		{"allowed", top + allow + drip, "", 0},
		{"unused", top + allow + "//tealgo:method\nfunc G() uint64 { return n }\n", ": finding: unused-allow: ", 1},
		{"hint", top + "//tealgo:method\nfunc G(x uint64) { n = x }\n", ": hint: open-write: ", 0},
		{"clean", top + "//tealgo:method\nfunc G() uint64 { return n }\n", "", 0},
		{"library", strings.Replace(top, "package p\n", "package p\nimport \"example.org/p/testdata/pays\"\n", 1) + "//tealgo:method\nfunc F(to address) { pays.Drip(to) }\n", ": finding: payout-address: ", 1},
		{"signature", "//tealgo:lsig\npackage p\n//tealgo:sign pay\nfunc Approve() bool { return txn.Fee == 0 && txn.Amount == 0 && txn.CloseRemainderTo == Zero() && txn.RekeyTo == Zero() }\n", "", 0},
	} {
		source, loose, tight := write("testdata/"+c.name+".go", c.text), filepath.Join(dir, c.name+"-loose"), filepath.Join(dir, c.name+"-strict")
		for _, flag := range []string{"--strict", "-strict"} {
			var out, diag strings.Builder
			code := run([]string{"build", flag, "-avm", "13", "-o", tight, source}, &out, &diag)
			if code != c.code || out.Len() > 0 || !strings.Contains(diag.String(), c.rule) || (c.rule == "") != (diag.Len() == 0) {
				t.Errorf("%s: exit %d\n%s%s", c.name, code, &out, &diag)
			}
			if _, err := os.Stat(tight); (err == nil) != (c.code == 0) {
				t.Errorf("%s: %v", c.name, err)
			}
			if c.code != 0 {
				if !strings.Contains(diag.String(), "nothing is written") {
					t.Errorf("%s: %s", c.name, &diag)
				}
				continue
			}
			var quiet strings.Builder
			if code := run([]string{"build", "-avm", "13", "-o", loose, source}, &quiet, &quiet); code != 0 {
				t.Fatalf("%s: %s", c.name, &quiet)
			}
			names, err := os.ReadDir(loose)
			if err != nil || len(names) == 0 {
				t.Fatal(err)
			}
			for _, f := range names {
				if f.IsDir() {
					continue
				}
				a, _ := os.ReadFile(filepath.Join(loose, f.Name()))
				if b, err := os.ReadFile(filepath.Join(tight, f.Name())); err != nil || !bytes.Equal(a, b) {
					t.Errorf("%s: %s differs", c.name, f.Name())
				}
			}
			os.RemoveAll(loose)
			os.RemoveAll(tight)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".tealgo-*")); len(left) > 0 {
		t.Error("left behind:", left)
	}
}

// The option adds files and changes none.
func TestDebugFiles(t *testing.T) {
	dir := t.TempDir()
	const source = "../../m1/testdata/vault.go"
	read := func(options ...string) map[string]string {
		t.Helper()
		out := filepath.Join(dir, fmt.Sprint(len(options)))
		var stdout, diag strings.Builder
		if code := run(append(append([]string{"build", "-o", out}, options...), source), &stdout, &diag); code != 0 {
			t.Fatal(options, code, &diag)
		}
		files := map[string]string{}
		entries, err := os.ReadDir(out)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			text, err := os.ReadFile(filepath.Join(out, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			files[e.Name()] = string(text)
		}
		return files
	}
	plain, debug := read("-avm", "13"), read("-debug", "-avm", "13")
	for name, text := range plain {
		if debug[name] != text {
			t.Errorf("%s differs", name)
		}
		delete(debug, name)
	}
	if len(debug) != 3 || !strings.Contains(debug["sources.avm.json"], `"approval.tealgo.map"`) || !strings.Contains(debug["approval.tealgo.map"], "/m1/testdata/shared/owner/") || debug["clear.tealgo.map"] == "" {
		t.Error(debug)
	}
	// It is no value of another option.
	var stdout, diag strings.Builder
	if code := run([]string{"build", "-o", filepath.Join(dir, "x"), "-avm", "-debug", source}, &stdout, &diag); code != 2 {
		t.Error(code, &diag)
	}
}

// A fault is one planted change of a source file.
type fault struct{ file, old, new string }

// The optimizer makes a mistake that its proof finds.
var mistake = fault{"../../compiler/opt/simplify.go", "return n, ok && 1+len", "return n + 1, ok && 1+len"}

// faulty builds a tealgo with faults into a new directory, beside a contract
// that meets the mistake and one that only embeds it.
func faulty(t *testing.T, faults ...fault) (in func(string) string) {
	t.Helper()
	dir := t.TempDir()
	in = func(name string) string { return filepath.Join(dir, name) }
	replace := map[string]string{}
	files := map[string]string{
		"c.go":      "//tealgo:app\npackage c\n\n//tealgo:method\nfunc Run(a uint64) uint64 {\n\tk := uint64(3)\n\treturn a + k*2\n}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n",
		"parent.go": "//tealgo:app\npackage c\n\nvar one = Program(\"c.go\")\n\n//tealgo:method\nfunc Run() uint64 { return Len(one.Approval()) }\n\n//tealgo:clear\nfunc Clear() bool { return true }\n",
		"go.mod":    "module example.org/p\n\ngo 1.27\n",
	}
	for i, f := range faults {
		place, err := filepath.Abs(f.file)
		if err != nil {
			t.Fatal(err)
		}
		source, err := os.ReadFile(place)
		if err != nil || strings.Count(string(source), f.old) != 1 {
			t.Fatal("the planted mistake has no place", f, err)
		}
		name := fmt.Sprintf("broken%d.txt", i)
		files[name], replace[place] = strings.Replace(string(source), f.old, f.new, 1), in(name)
	}
	overlay, _ := json.Marshal(map[string]any{"Replace": replace})
	files["overlay.json"] = string(overlay)
	for name, data := range files {
		if err := os.WriteFile(in(name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("go", "build", "-overlay", in("overlay.json"), "-o", in("tealgo"), ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return in
}

// A tealgo with a mistake in the optimizer still writes a right program and says
// so. With the variable that our scripts set, it writes nothing.
func TestFallback(t *testing.T) {
	in := faulty(t, mistake)
	build := func(out, fallback string, options ...string) (string, error) {
		c := exec.Command(in("tealgo"), append(append([]string{"build", "-avm", "13", "-o", in(out)}, options...), in("c.go"))...)
		c.Env = append(os.Environ(), compiler.Fallback+"="+fallback)
		diag, err := c.CombinedOutput()
		return string(diag), err
	}
	if diag, err := build("none", "refuse"); err == nil || !strings.Contains(diag, "E_VERIFY") {
		t.Errorf("our scripts would go on: %v %s", err, diag)
	}
	if _, err := os.Stat(in("none")); !os.IsNotExist(err) {
		t.Error("a refused build left files", err)
	}
	if diag, err := build("direct", "", "-O", "0"); err != nil || diag != "" {
		t.Fatal(err, diag)
	}
	direct, err := os.ReadFile(in("direct/approval.bin"))
	if err != nil {
		t.Fatal(err)
	}
	for out, options := range map[string][]string{"default": nil, "one": {"-O", "1"}} {
		diag, err := build(out, "", options...)
		if err != nil || !strings.HasPrefix(diag, "note: c.go is built without the optimizer, because the optimized program failed its proof. ") || strings.Count(diag, "\n") != 1 {
			t.Errorf("%s: %v %s", out, err, diag)
			continue
		}
		program, err := os.ReadFile(in(out + "/approval.bin"))
		manifest, _ := os.ReadFile(in(out + "/manifest.json"))
		if err != nil || !bytes.Equal(program, direct) || !bytes.Contains(manifest, []byte(`"fallback":"`)) || !bytes.Contains(manifest, []byte(`"optimize":0`)) {
			t.Errorf("%s: %v\n%s", out, err, manifest)
		}
	}
	for _, wrong := range takesFallbacks(in) {
		t.Error(wrong)
	}
	if diag, err := build("plain", "", "--strict", "-O", "0"); err != nil || diag != "" { // what was asked for is no fallback
		t.Error(err, diag)
	}
}

// takesFallbacks says how a strict build differs from one that writes no such
// program, also not one that it embeds.
func takesFallbacks(in func(string) string) (wrong []string) {
	for _, name := range []string{"c.go", "parent.go"} {
		c := exec.Command(in("tealgo"), "build", "-avm", "13", "--strict", "-o", in("strict-"+name), in(name))
		c.Env = append(os.Environ(), compiler.Fallback+"=")
		diag, _ := c.CombinedOutput()
		if c.ProcessState.ExitCode() != 1 || strings.Count(string(diag), "note: ") != 1 || !strings.Contains(string(diag), "note: c.go is built without the optimizer") || !strings.HasSuffix(string(diag), compiler.NoFallback+"\n") {
			wrong = append(wrong, fmt.Sprintf("%s: exit %d: %s", name, c.ProcessState.ExitCode(), diag))
		}
		if _, err := os.Stat(in("strict-" + name)); !os.IsNotExist(err) {
			wrong = append(wrong, name+": a refused build left files")
		}
	}
	return wrong
}

func TestSeededStrict(t *testing.T) {
	const cli = "../../internal/cli/build.go"
	for _, c := range []struct {
		name  string
		fault fault
		at    string // the contract that shows it
	}{
		{"takes it", fault{cli, "mode.Strict && len(fell) > 0", "false"}, "c.go: exit 0"},
		{"forgets what is embedded", fault{"../../compiler/build.go", "add(e.File, e.Unproved)", "_ = e"}, "parent.go: exit 0"},
		{"writes first", fault{cli, "	if mode.Strict && len(fell) > 0 {", "	if mode.Strict && len(fell) > 0 {\n\t\t_ = Publish(name, dir, built.Files)"}, "c.go: a refused build left files"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if wrong := takesFallbacks(faulty(t, mistake, c.fault)); !strings.Contains(strings.Join(wrong, "\n"), c.at) {
				t.Errorf("not caught: %q", wrong)
			}
		})
	}
}

// The options and the names of the files that they write change only with an
// entry in the changelog, see TestPromise in compiler, which also watches over
// this list. Later ones can add files.
func TestPromisedCommands(t *testing.T) {
	const dir = "../../compiler/testdata/promise/0.9/"
	text, err := os.ReadFile(dir + "commands.txt")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	if len(lines) != 14 {
		t.Fatalf("%d commands instead of 14", len(lines))
	}
	for i, line := range lines {
		command, files, _ := strings.Cut(line, ": ")
		words := strings.Fields(command)
		out := filepath.Join(t.TempDir(), "out")
		args := append([]string{"build", "-o", out}, words[2:]...)
		args[len(args)-1] = dir + args[len(args)-1]
		var stdout, diag strings.Builder
		if code := run(args, &stdout, &diag); code != 0 {
			t.Errorf("line %d, %s: exit %d, %s\nThis worked in TealGo 0.9 and has to stay, see \"What stays\" in docs/TealGo.md", i+1, command, code, &diag)
			continue
		}
		for _, name := range strings.Fields(files) {
			if _, err := os.Stat(filepath.Join(out, name)); err != nil {
				t.Errorf("line %d, %s: TealGo 0.9 wrote %s, and that has to stay, see \"What stays\" in docs/TealGo.md", i+1, command, name)
			}
		}
	}
}
