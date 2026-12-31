package tealtest_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/fill"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/mnemonic"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// client prepares a directory with the ARC-56 file of the example stations
// and a driver, and starts a node. The result runs a program there.
func client(t *testing.T, driver string) (dir string, run func(program string, args ...string) string) {
	spec, err := compiler.ClientSpec(tealtest.Build(t, examples+"stations.go", nil).Files)
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile("clients/" + driver)
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	for file, text := range map[string][]byte{"stations.arc56.json": spec, driver: text} {
		if err := os.WriteFile(filepath.Join(dir, file), text, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	node := tealtest.Start(t)
	words, err := mnemonic.FromPrivateKey(node.Faucet.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	return dir, func(program string, args ...string) string {
		t.Helper()
		cmd := exec.Command(program, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "ALGOD_URL="+node.URL, "ALGOD_TOKEN="+node.Token, "FAUCET="+words, "PYTHONDONTWRITEBYTECODE=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %s: %v\n%s", program, args[0], err, out)
		}
		return string(out)
	}
}

// tools finds the directory of one generator or skips the test.
func tools(t *testing.T, variable, name, file, install string) string {
	dir := os.Getenv(variable)
	if dir == "" {
		dir = filepath.Join("clients", name)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
		t.Skipf("NOT RUN: %s has no %s. In tealtest/clients run: %s. Or name another %s directory in %s", dir, file, install, name, variable)
	}
	return dir
}

func drove(t *testing.T, out string) {
	t.Helper()
	if !strings.Contains(out, "value 1250 of application") {
		t.Fatal(out)
	}
}

// This test and TestPythonClient generate a client, let it create and call the example, read its
// state and check a typed result and the message of a refused call.
func TestTypeScriptClient(t *testing.T) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("NOT RUN: the TypeScript client needs bun on the path")
	}
	const generator = "@algorandfoundation/algokit-client-generator/bin/cli.mjs"
	modules := tools(t, "TEALGO_CLIENT_MODULES", "node_modules", generator, "bun install --frozen-lockfile --ignore-scripts")
	dir, run := client(t, "stations.ts")
	if err := os.Symlink(modules, filepath.Join(dir, "node_modules")); err != nil {
		t.Fatal(err)
	}
	run(bun, filepath.Join(modules, generator), "generate", "-a", "stations.arc56.json", "-o", "client.ts")
	run(bun, filepath.Join(modules, "typescript/bin/tsc"), "--noEmit", "--strict", "--skipLibCheck", "--target", "esnext",
		"--module", "preserve", "--types", "node", "stations.ts")
	drove(t, run(bun, "stations.ts"))
}

// The example that fills in values without Go makes the programs and addresses of
// package fill, for random values of all types.
// wrongFill is an input that the Go package refuses, or a control that it takes.
type wrongFill struct {
	Name, Manifest string
	Program        []byte
	Values         map[string]string
	Refused        bool
}

// wrongFills has wrong files and values for both examples of a filled program.
func wrongFills(t *testing.T) (list []wrongFill) {
	add := func(name string, manifest, program []byte, values map[string]string) {
		u, err := fill.Open(manifest, program)
		if err == nil {
			_, err = u.Fill(values)
		}
		if control := strings.HasPrefix(name, "control"); (err == nil) != control {
			t.Fatal(name, err)
		}
		list = append(list, wrongFill{name, string(manifest), program, values, err != nil})
	}
	build := func(limit string) (manifest, program []byte) {
		src := "//tealgo:lsig\npackage p\nvar n = Later[uint8](\"N\")\nvar open = Later[bool](\"OPEN\")\nvar to = Later[address](\"TO\")\nvar tag = Later[[3]byte](\"TAG\")\n" +
			"//tealgo:sign pay allow=rekey,close,fee\nfunc A() bool { return open && n > " + limit + " && txn.Receiver == to && txn.Note == bytes(tag[:]) }\n"
		a := must[*compiler.Artifact](t)(compiler.BuildWith("p.go", []byte(src), compiler.Options{AVM: 13}))
		return a.Files["manifest.json"], a.Files["program.unfilled"]
	}
	manifest, program := build("5")
	other, _ := build("6")
	with := func(name, value string) map[string]string {
		values := map[string]string{"N": "7", "OPEN": "true", "TO": types.Address{1}.String(), "TAG": "0x616263"}
		if values[name] = value; value == "" {
			delete(values, name)
		}
		return values
	}
	good := with("N", "7")
	add("control", manifest, program, good)
	add("a finished program", manifest, must[*fill.Filled](t)(must[*fill.Unfilled](t)(fill.Open(manifest, program)).Fill(good)).Program, good)
	add("an empty program", manifest, nil, good)
	add("the manifest of another build", other, program, good)
	add("a manifest without values", []byte(`{"avm":13}`), program, good)
	add("a manifest without a digest", bytes.Replace(manifest, []byte(`"check"`), []byte(`"no"`), 1), program, good)
	for _, c := range [][2]string{{"N", ""}, {"OTHER", "1"}, {"n", "1"}, {"N", "256"}, {"N", "true"}, {"N", "x"}, {"OPEN", "1"}, {"OPEN", "0x02"}, {"OPEN", "x"},
		{"TO", "7"}, {"TO", "0x" + strings.Repeat("00", 32)}, {"TO", types.Address{1}.String()[1:] + "A"}, {"TAG", "0x6162"}, {"TAG", "0x61626364"}, {"TAG", "abc"}, {"TAG", "true"}} {
		add(c[0]+" = "+c[1], manifest, program, with(c[0], c[1]))
	}
	// Manifests by hand, with the right digest.
	blank := append(append([]byte{127}, make([]byte, 20)...), 9, 0, 0x20, 1, 0)
	last := len(blank) - 1
	for _, c := range []struct {
		name            string
		avm, salt, a, b int
		of              string
		bytes           int
	}{
		{"control by hand", 13, last, 1, 3, "[3]byte", 3},
		{"one place for two values", 13, last, 1, 2, "[3]byte", 3},
		{"a place with code", 13, last, 1, 20, "[3]byte", 3},
		{"a place in the salt", 13, last, 1, 21, "[3]byte", 3},
		{"a place in the version", 13, last, 0, 3, "[3]byte", 3},
		{"a place in front", 13, last, 1, -1, "[3]byte", 3},
		{"a place behind the end", 13, last, 1, 1 << 40, "[3]byte", 3},
		{"another number of bytes", 13, last, 1, 3, "[3]byte", 4},
		{"an unknown length", 13, last, 1, 3, "[03]byte", 3},
		{"an unknown type", 13, last, 1, 3, "string", 3},
		{"another place of the salt", 13, last - 1, 1, 3, "[3]byte", 3},
		{"version 127", 127, last, 1, 3, "[3]byte", 3},
		{"version 0", 0, last, 1, 3, "[3]byte", 3},
	} {
		text := fmt.Sprintf("avm %d salt %d\nA uint16 2 %d\nB %s %d %d\n", c.avm, c.salt, c.a, c.of, c.bytes, c.b)
		m := fmt.Sprintf(`{"avm":%d,"salt":%d,"later":[{"name":"A","type":"uint16","bytes":2,"at":[%d]},{"name":"B","type":"%s","bytes":%d,"at":[%d]}],"check":"%x"}`,
			c.avm, c.salt, c.a, c.of, c.bytes, c.b, sha256.Sum256(append(bytes.Clone(blank), text...)))
		add(c.name, []byte(m), blank, map[string]string{"A": "5", "B": "0x616263"})
	}
	return list
}

func TestTypeScriptFill(t *testing.T) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("NOT RUN: the TypeScript example needs bun on the path")
	}
	modules := tools(t, "TEALGO_CLIENT_MODULES", "node_modules", "@noble/curves/ed25519.js", "bun install --frozen-lockfile --ignore-scripts")
	var kinds = []string{"uint8", "uint16", "uint32", "uint64", "uint128", "uint256", "uint512", "ufixed64x2", "bool", "address", "[3]byte", "[32]byte"}
	src := "//tealgo:lsig\npackage p\nvar n = Later[uint64](\"N\")\n"
	for i, kind := range kinds {
		src += fmt.Sprintf("var v%d = Later[%s](\"V%d\")\n", i, kind, i)
	}
	src += "//tealgo:sign pay allow=rekey,close,fee\nfunc A() bool { return txn.FirstValid > n || txn.Receiver == v9 || Itob(n) == txn.Note }\n"
	dir := t.TempDir()
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("fill.ts", must[[]byte](t)(os.ReadFile("clients/fill.ts")))
	if err := os.Symlink(modules, filepath.Join(dir, "node_modules")); err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(5, 6))
	type sample struct {
		AVM    int
		Values map[string]string
	}
	var samples []sample
	var want []string
	salts := map[bool]int{}
	for _, version := range []int{13, 14} {
		a := must[*compiler.Artifact](t)(compiler.BuildWith("p.go", []byte(src), compiler.Options{AVM: version}))
		write(fmt.Sprint("manifest", version, ".json"), a.Files["manifest.json"])
		write(fmt.Sprint("program", version), a.Files["program.unfilled"])
		u := must[*fill.Unfilled](t)(fill.Open(a.Files["manifest.json"], a.Files["program.unfilled"]))
		for range 40 {
			values := map[string]string{"N": fmt.Sprint(r.Uint64())}
			for i, kind := range kinds {
				data := make([]byte, 64)
				for i := range data {
					data[i] = byte(r.Uint32())
				}
				var text string
				switch kind {
				case "bool":
					text = fmt.Sprint(data[0]&1 == 1)
				case "address":
					text = types.Address(data[:32]).String()
				case "[3]byte":
					text = "0x" + hex.EncodeToString(data[:3])
				case "[32]byte":
					text = "0x" + hex.EncodeToString(data[:32])
				case "ufixed64x2":
					text = fmt.Sprintf("%d.%02d", r.Uint64()/100, r.IntN(16))
				default:
					bits := must[int](t)(strconv.Atoi(kind[4:]))
					text = new(big.Int).SetBytes(data[:bits/8]).String()
				}
				values[fmt.Sprint("V", i)] = text
			}
			f := must[*fill.Filled](t)(u.Fill(values))
			salts[f.Program[len(f.Program)-1] > 0]++
			samples, want = append(samples, sample{version, values}), append(want, fmt.Sprintf("%x %s", f.Program, f.Address))
		}
	}
	if salts[true] < 10 || salts[false] < 10 {
		t.Fatal(salts)
	}
	write("samples.json", must[[]byte](t)(json.Marshal(samples)))
	write("run.ts", []byte(`import { readFileSync } from 'node:fs'
import { fill, type Value } from './fill'

const read = (text: string): Value => {
  if (text === 'true' || text === 'false') return text === 'true'
  if (text.startsWith('0x')) return new Uint8Array(Buffer.from(text.slice(2), 'hex'))
  return /^[0-9.]+$/.test(text) ? BigInt(text.replace('.', '')) : text
}
for (const { AVM, Values } of JSON.parse(readFileSync('samples.json', 'utf8'))) {
  const values = Object.fromEntries(Object.entries(Values as Record<string, string>).map(([name, text]) => [name, read(text)]))
  const made = fill(JSON.parse(readFileSync('manifest' + AVM + '.json', 'utf8')), new Uint8Array(readFileSync('program' + AVM)), values)
  console.log(Buffer.from(made.program).toString('hex') + ' ' + made.address)
}
for (const { Manifest, Program, Values } of JSON.parse(readFileSync('wrong.json', 'utf8'))) {
  const values = Object.fromEntries(Object.entries(Values as Record<string, string>).map(([name, text]) => [name, read(text)]))
  try {
    fill(JSON.parse(Manifest), new Uint8Array(Buffer.from(Program, 'base64')), values)
    console.log('taken')
  } catch (e) {
    console.log('refused ' + (e as Error).message)
  }
}
`))
	refused := wrongFills(t)
	write("wrong.json", must[[]byte](t)(json.Marshal(refused)))
	run := func(args ...string) string {
		cmd := exec.Command(bun, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run(filepath.Join(modules, "typescript/bin/tsc"), "--noEmit", "--strict", "--skipLibCheck", "--target", "esnext", "--module", "preserve", "--types", "node", "run.ts")
	made := strings.Split(run("run.ts"), "\n")
	if len(made) != len(want)+len(refused) {
		t.Fatal(made)
	}
	for i, got := range made[len(want):] {
		if c := refused[i]; strings.HasPrefix(got, "refused") != c.Refused {
			t.Errorf("%s: the package refuses it: %t, but fill.ts: %s", c.Name, c.Refused, got)
		}
	}
	for i, got := range made[:len(want)] {
		if got != want[i] {
			t.Fatalf("%v:\n%s\nwant\n%s", samples[i], got, want[i])
		}
	}
}

func TestPythonClient(t *testing.T) {
	venv := tools(t, "TEALGO_CLIENT_VENV", "venv", "bin/algokitgen-py", "uv venv venv && uv pip install --python venv -r requirements.txt")
	_, run := client(t, "stations.py")
	run(filepath.Join(venv, "bin/algokitgen-py"), "-a", "stations.arc56.json", "-o", "client.py")
	drove(t, run(filepath.Join(venv, "bin/python"), "stations.py"))
}
