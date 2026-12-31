package main

import (
	"cmp"
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlgoNode/tealgo/kit/internal/faketest"
)

// told returns what the fake wrote down since the last time.
func (b *bench) told() string {
	b.Helper()
	path := filepath.Join(b.home, "calls")
	text, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if err := os.Remove(path); err != nil {
		b.Fatal(err)
	}
	return plain(string(text))
}

func (b *bench) read(name string) string {
	b.Helper()
	text, err := os.ReadFile(filepath.Join(b.dir, name))
	if err != nil {
		b.Fatal(err)
	}
	return string(text)
}

// venv is where the programs of a virtual environment of Python are.
var venv = map[bool]string{true: ".venv/Scripts", false: ".venv/bin"}[runtime.GOOS == "windows"]

func generating(t *testing.T) *bench {
	t.Helper()
	b := newBench(t, map[string]string{
		".algokit.toml":        "[project]\ntype = 'contract'\nname = 'demo'\n",
		"go.mod":               "module demo\n\ngo 1.27.0\n",
		"contracts/counter.go": text(t, counter), "py/hello.py": text(t, hello),
		"contracts/tariff.go":  text(t, "m1/testdata/templates/tariff.go"),
		"uses/uses.go":         "//tealgo:app\npackage uses\n\nimport \"demo/lib\"\n\n//tealgo:bare create NoOp\nfunc InitUses() { Assert(lib.Two() == 2) }\n\n" + clear,
		"lib/lib.go":           "//tealgo:package\npackage lib\n\nfunc Two() uint64 { return 2 }\n",
		"signer/lsig.go":       "//tealgo:lsig\npackage lsig\n\n//tealgo:sign any allow=rekey,close,asset-close,fee,group\nfunc Approve() bool { return txn.FirstValid > 5 }\n",
		"bad/broken.go":        broken,
		"foreign/a.arc32.json": `{"contract": {"name": "OldThing"}}`, "foreign/b/application.json": `{"name": "OldThing"}`,
		"foreign/odd.arc56.json": `{"name": `, "../up.arc56.json": `{"name": "../up"}`, "foreign/dir_client.py/x": "", "foreign/d.arc56.json": `{"name": "Dir"}`,
		"empty/x": "",
	})
	b.put("node_modules/.bin/algokitgen")
	b.put(venv + "/algokitgen-py")
	return b
}

// TestGenerateClient checks which contract is built, where its client goes and
// what the generator is asked.
func TestGenerateClient(t *testing.T) {
	b := generating(t)
	const (
		out     = "artifacts/contracts/counter"
		missing = "contracts/counter.go: built " + out + ", because there was no build\n"
		old     = "contracts/counter.go: built " + out + ", because the source has changed since the last build\n"
		fits    = "contracts/counter.go: " + out + " fits the source\n"
	)
	gen := func(code int, out, diag string, args ...string) {
		t.Helper()
		b.want(code, []string{out}, []string{diag}, append([]string{"generate", "client"}, args...)...)
	}
	spec := out + "/contract.arc56.json"

	// One contract, with the default names of AlgoKit. The client has the
	// programs, which the interface of a build has not.
	gen(0, spec+": counterClient.ts\n", missing, "contracts/counter.go", "-l", "typescript")
	if got := b.told(); !strings.HasPrefix(got, "generate -a ") || !strings.HasSuffix(got, "/counterClient.ts\n") {
		t.Error(got)
	}
	gen(0, spec+": counter_client.py\n", fits, "contracts/counter.go", "--language=python")
	if got := b.told(); !strings.HasPrefix(got, "-a ") {
		t.Error(got)
	}
	for _, name := range []string{"counterClient.ts", "counter_client.py"} {
		if got := b.tree("")[name]; !strings.Contains(got, `"byteCode":`) || !strings.Contains(got, `"name":"counter"`) {
			t.Error(name, got)
		}
	}
	// The build stands for the contract, however it is named.
	for _, path := range []string{spec, out, out + "/", "contracts/counter.go"} {
		b.want(0, []string{spec + ": x/counter.py\n"}, []string{fits}, "generate", "client", "-o", "x/{contract_name}.py", path, "--mode", "minimal")
		if got := b.told(); !strings.HasSuffix(got, "/counter.py --mode minimal\n") {
			t.Errorf("%s: %s", path, got)
		}
	}
	gen(0, spec+": artifacts/contracts/counter.ts\n", fits, out, "-o{app_spec_dir}/{contract_name}.ts")
	gen(1, "", "artifacts/contracts/counter is a build, and no new one would replace it", out, "-o", out+"/x.py")

	// Only the text counts, not the time. A new build has the options of the old one.
	source := filepath.Join(b.dir, "contracts/counter.go")
	if err := os.Chtimes(source, time.Now().Add(time.Hour), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	gen(0, "", fits, "contracts/counter.go", "-l", "python")
	b.want(0, nil, nil, "compile", "contracts/counter.go", "--target-avm-version", "13", "-O0")
	b.write(map[string]string{"contracts/counter.go": text(t, counter) + "\n// more\n"})
	for _, path := range []string{spec, "contracts/counter.go"} {
		_, diag := b.want(0, nil, nil, "generate", "client", path, "-l", "python")
		if want := map[bool]string{true: old, false: fits}[path == spec]; diag != want { // no note about AVM 14
			t.Errorf("%s: %s", path, diag)
		}
	}
	if got := b.tree(out)["manifest.json"]; !strings.Contains(got, `"avm":13,`) || !strings.Contains(got, `"optimize":0,`) {
		t.Error(got)
	}
	tariff := []string{"compile", "contracts/tariff.go"}
	for _, value := range []string{"FEE=5", "ROUNDS=3", "OPEN=true", "KEY=0x6c6f77", "CAP=1", "TIER=0"} {
		tariff = append(tariff, "-T", value)
	}
	gen(1, "", "template FEE needs a value", "contracts/tariff.go", "-l", "python")
	b.want(0, nil, nil, tariff...)
	values := func() string {
		_, all, _ := strings.Cut(b.tree("artifacts/contracts/tariff")["manifest.json"], `"templates":`)
		return all
	}
	before := values()
	b.write(map[string]string{"contracts/tariff.go": text(t, "m1/testdata/templates/tariff.go") + "\n// more\n"})
	gen(0, "", "tariff, because the source has changed", "contracts/tariff.go", "-l", "python")
	if after := values(); after != before || !strings.Contains(after, `"value":"0x6c6f77"`) {
		t.Error("the values of the templates are lost:", before, after)
	}

	// An imported package is a part of the source.
	gen(0, "", "uses, because there was no build", "uses", "-l", "python")
	gen(0, "", "uses fits the source", "uses", "-l", "python")
	b.write(map[string]string{"lib/lib.go": "//tealgo:package\npackage lib\n\nfunc Two() uint64 { return 1 + 1 }\n"})
	gen(0, "", "uses, because the source has changed", "uses", "-l", "python")

	// Algorand Python: the interface for AlgoKit is beside the build, and it is the same contract.
	b.told()
	gen(0, "artifacts/py/Hello/contract.arc56.json: hello_client.py\n", "py/hello.py: built artifacts/py/Hello, ", "py", "-l", "python")
	if beside := b.tree("artifacts/py")["Hello.arc56.json"]; !strings.Contains(beside, `"byteCode":`) || beside != b.tree("")["hello_client.py"] {
		t.Error("the interface for AlgoKit is", beside)
	}
	for _, path := range []string{"artifacts/py", "artifacts/py/Hello.arc56.json"} {
		if out, _ := b.want(0, nil, []string{"py/hello.py: artifacts/py/Hello fits the source\n"}, "generate", "client", path, "-l", "python"); strings.Count(out, "\n") != 1 {
			t.Error(path, out)
		}
	}
	if err := os.Remove(filepath.Join(b.dir, "artifacts/py/Hello.arc56.json")); err != nil {
		t.Fatal(err)
	}
	gen(0, "", "Hello, because there was no build", "py/hello.py", "-l", "python")
	b.write(map[string]string{"artifacts/py/Hello.arc56.json": "{}"})
	b.want(1, nil, []string{"artifacts/py/Hello.arc56.json stays as it is, because it is no interface of Hello"}, "compile", "py")
	if err := os.Remove(filepath.Join(b.dir, "artifacts/py/Hello.arc56.json")); err != nil {
		t.Fatal(err)
	}

	// The project: all contracts and foreign files. One contract has an error.
	b.told()
	stdout, stderr := b.want(1, []string{spec + ": counter_client.py\n", "Hello/contract.arc56.json: hello_client.py\n",
		"foreign/b/application.json: old_thing_client.py\n"}, []string{"bad/broken.go:5:28: E_TYPE", "Error: 1 contracts failed. Build them with tealgokit compile if"}, "generate", "client", "-l", "python")
	if strings.Count(stdout, "\n") != 6 || strings.Contains(stderr, "lsig/contract") || strings.Count(b.told(), "\n") != 6 {
		t.Error(stdout, stderr)
	}
	// A failure of the generator is the last word, with its exit code.
	gen(7, "", "no such option\nError: artifacts/contracts/counter/contract.arc56.json: "+faketest.Name("algokitgen-py")+": exit status 7\n", "contracts/counter.go", "-l", "python", "--fail")
}

// TestGenerateArguments has the exit codes of AlgoKit, see TestAlgoKitGenerate.
func TestGenerateArguments(t *testing.T) {
	b := generating(t)
	for _, c := range arguments {
		b.want(c.code, nil, []string{c.diag}, append([]string{"generate", "client"}, strings.Fields(c.args)...)...)
	}
	for args, want := range map[string]string{
		"--help": "--output", "-h -l python": "--output", "foreign -l python --help": "The generator:\n",
	} {
		b.want(0, []string{want}, nil, append([]string{"generate", "client"}, strings.Fields(args)...)...)
	}
	// A build whose source is not here is used, and said so.
	b.want(0, nil, nil, "compile", "contracts/counter.go", "--out-dir", "../elsewhere")
	b.want(0, []string{"counter_client.py"}, []string{"used as it is, because its source is not known here"}, "generate", "client", "../elsewhere", "-l", "python")
	// Two contracts for one file. AlgoKit keeps the first and says nothing.
	b.want(1, []string{"foreign/b/application.json: one.py\n"}, []string{"Error: foreign/d.arc56.json: a different contract has the client one.py already: foreign/b/application.json."},
		"generate", "client", "foreign", "-o", "one.py")
	if got := b.read("one.py"); !strings.Contains(got, "OldThing") {
		t.Error(got)
	}
}

// TestGenerateNames generates clients for names that are words of the language.
func TestGenerateNames(t *testing.T) {
	b := generating(t)
	b.write(map[string]string{"w.arc56.json": `{"name":"w","methods":[{"name":"put","args":[{"name":"in"},{"name":"from"},{"name":"x"}]},{"name":"state","readonly":true}],` +
		`"structs":{"S":[{"name":"From"},{"name":"in","type":[{"name":"is"}]}]},"state":{"keys":{"global":{"Del":{"key":"ZGVs"}}},"maps":{"box":{"x":1}}}}`})
	const (
		py = `{"methods":[{"args":[{"name":"in_"},{"name":"from_"},{"name":"x"}],"name":"put"},{"name":"state","readonly":true}],"name":"w",` +
			`"state":{"keys":{"global":{"Del_value":{"key":"ZGVs"}}},"maps":{"box":{"x":1}}},"structs":{"S":[{"name":"From"},{"name":"in_","type":[{"name":"is_"}]}]}}`
		ts = `{"methods":[{"args":[{"name":"inArg"},{"name":"from"},{"name":"x"}],"name":"put"},{"name":"state"}],"name":"w",` +
			`"state":{"keys":{"global":{"Del":{"key":"ZGVs"}}},"maps":{"box":{"x":1}}},"structs":{"S":[{"name":"From"},{"name":"in","type":[{"name":"is"}]}]}}`
	)
	for file, want := range map[string]string{"w.py": py, "w.ts": ts} {
		said := "w.arc56.json: the client differs, because the generator cannot write these names: "
		if file == "w.ts" {
			said += "in is inArg, the read-only method state is only at send and sends a transaction\n"
		} else {
			said += "Del is Del_value, from is from_, in is in_, is is is_\n"
		}
		b.want(0, nil, []string{said}, "generate", "client", "w.arc56.json", "-o", file)
		if got := b.read(file); got != want {
			t.Errorf("%s: %s", file, got)
		}
	}
	b.write(map[string]string{"w.arc56.json": `{"name":"w","methods":[{"name":"Del"}]}`})
	b.want(1, nil, []string{"the method Del has the name of a word of Python"}, "generate", "client", "w.arc56.json", "-o", "w.py")
	b.want(0, nil, nil, "generate", "client", "w.arc56.json", "-o", "w.ts")
}

var arguments = []struct {
	code       int
	diag, args string
}{
	{1, "take --language or --output", ""},
	{1, "take --language or --output", "nosuch.json"},
	{2, "'go' is not one of 'python', 'typescript'", "foreign -l go"},
	{1, "does not tell the language", "foreign -o a.rs"},
	{2, "needs an argument", "foreign -l"},
	{0, "no interface file", "nosuch.json -l python"},
	{0, "no interface file", "nosuch/x.go -l python"},
	{0, "no interface file", "foreign/odd.arc56.json -l python"},
	{1, `"../up" cannot be the name of a client`, "../up.arc56.json -l python"},
	{0, "dir_client.py is a directory", "foreign/d.arc56.json -o foreign/dir_client.py"},
	{1, "no interface files or contracts found", "empty -l python"},
	{1, "no interface files or contracts found", "signer -l python"},
}

// TestGenerateRunner gets the generator with the programs that are there, at the
// version that TealGo is tested with or that the user names.
func TestGenerateRunner(t *testing.T) {
	b := generating(t)
	for _, dir := range []string{"node_modules", ".venv"} {
		if err := os.RemoveAll(filepath.Join(b.dir, dir)); err != nil {
			t.Fatal(err)
		}
	}
	env := b.env
	for _, c := range []struct{ programs, args, want string }{
		{"bun pnpm npm", "-l typescript", "npm exec --yes --package=@algorandfoundation/algokit-client-generator@6.0.2 -- algokitgen generate -a "},
		{"bun node", "-l typescript", "bun x --package @algorandfoundation/algokit-client-generator@6.0.2 algokitgen generate -a "},
		{"bun pnpm", "-l typescript", "bun --bun x --package @algorandfoundation/algokit-client-generator@6.0.2 algokitgen generate -a "}, // without Node.js
		{"pnpm", "-l typescript -v 5.0.0", "pnpm --package=@algorandfoundation/algokit-client-generator@5.0.0 dlx algokitgen generate -a "},
		{"uv pipx", "-l python", "uv tool run --from algokit-client-generator==2.2.0 algokitgen-py -a "},
		{"pipx", "-l python --version 2.1.0", "pipx run --spec algokit-client-generator==2.1.0 algokitgen-py -a "},
		{"", "-l python", ""},
	} {
		for name := range strings.FieldsSeq(c.programs) {
			b.put(c.programs + "/" + name)
		}
		b.env = append(slices.Clone(env), "PATH="+filepath.Join(b.dir, cmp.Or(c.programs, "empty")))
		code, diag := 0, ""
		if c.want == "" {
			code, diag = 1, "needs one of these programs: uv, pipx"
		}
		b.want(code, nil, []string{diag}, append([]string{"generate", "client", "contracts/counter.go"}, strings.Fields(c.args)...)...)
		if got := b.told(); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: %s", c.programs, got)
		}
		if c.want == "" {
			continue
		}
		// It starts in an empty directory, where no .npmrc or uv.toml of the project
		// says from where the package comes.
		at := b.tree("../home")["where"]
		if _, err := os.Stat(at); !strings.HasPrefix(filepath.Base(at), "tealgokit-generator-") || !strings.HasPrefix(at, filepath.Dir(b.dir)) || strings.HasPrefix(at, b.dir) || err == nil {
			t.Errorf("%s: it ran in %s, %v", c.programs, at, err)
		}
	}
}

// TestGenerateBunAlone starts the generator of the project in Bun if there is no
// Node.js, which its first line names.
func TestGenerateBunAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("there it is a program")
	}
	b := generating(t)
	env := b.env
	for _, c := range []struct{ programs, want string }{
		{"bun", "bun --bun " + filepath.Join(b.dir, "node_modules/.bin/algokitgen") + " generate -a "},
		{"bun node", "generate -a "},
		{"node", "generate -a "},
	} {
		for name := range strings.FieldsSeq(c.programs) {
			b.put(c.programs + "/" + name)
		}
		b.env = append(slices.Clone(env), "PATH="+filepath.Join(b.dir, c.programs))
		b.want(0, nil, nil, "generate", "client", "contracts/counter.go", "-l", "typescript")
		if got := b.told(); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: %s", c.programs, got)
		}
	}
}

// TestGeneratorVersions compares the versions that TestGenerateRunner found in
// the program with those that the contract tests use and the pages name.
func TestGeneratorVersions(t *testing.T) {
	for file, want := range map[string]string{
		"tealtest/clients/package.json":     `"@algorandfoundation/algokit-client-generator": "6.0.2"`,
		"tealtest/clients/requirements.txt": "algokit-client-generator==2.2.0\n",
		"docs/KIT.md":                       "version 6.0.2 for TypeScript and 2.2.0 for Python. One in the project",
	} {
		if !strings.Contains(text(t, file), want) {
			t.Errorf("%s: no %s", file, want)
		}
	}
}

// TestGenerateCustom runs generators of a project file. The first one is like
// those of the templates of AlgoKit.
func TestGenerateCustom(t *testing.T) {
	task, shell, said := `echo made {{ contract_name }} by "{{ author }}">>log; pwd>>log`, "sh -c", "Bob"
	if runtime.GOOS == "windows" { // whose shell keeps the quotes
		task, shell, said = `echo made {{ contract_name }} by "{{ author }}">>log&cd>>log`, "cmd /c", `"Bob"`
	}
	b := newBench(t, map[string]string{
		".algokit.toml": "[generate.smart_contract]\npath = 'gen/contract'\ndescription = 'A new contract'\n" +
			"[generate.gone]\npath = 'nosuch'\n[generate.number]\npath = 3\n[generate.none]\nx = 1\n[generate.fails]\npath = 'gen/fails'\n",
		"gen/contract/copier.yaml": "_tasks:\n  - '" + task + "'\n  - [echo, \"{{ contract_name }}; false\"]\n" +
			"contract_name:\n  type: str\n  default: first\npython_path:\n  type: str\n  default: ''\n_templates_suffix: \".j2\"\n",
		"gen/contract/contracts/{{ contract_name }}/c.py.j2": "class {{ contract_name.split('_')|map('capitalize')|join }}:\n    path = '{{ python_path }}'\n",
		"gen/fails/copier.yaml":                              "_tasks: ['exit 3']\n", "gen/fails/made": "",
		".algokit/.copier-answers.yml": "_commit: x\nauthor: Ann\n",
		"sub/x":                        "",
	})
	b.put("../bin/python3")
	python := b.programs[len(b.programs)-1]
	const gone = "Warning: the generator gone is left out, its path nosuch does not exist\nWarning: the generator number is left out, its path in .algokit.toml is no text\n"
	b.want(0, []string{"client ", "smart-contract A new contract"}, []string{gone}, "generate")
	b.want(0, []string{"smart-contract A new contract"}, []string{gone}, "generate", "--help")
	b.want(2, nil, []string{gone, "No such command 'gone'."}, "generate", "gone")
	if _, diag := b.want(1, nil, nil, "generate", "client"); strings.Contains(diag, "left out") {
		t.Error(diag)
	}
	b.want(2, nil, []string{"Path 'nosuch' does not exist"}, "generate", "smart-contract", "-p", "nosuch")
	b.want(2, nil, []string{"extra argument (x)"}, "generate", "smart-contract", "x")

	// Nothing runs without a yes.
	b.want(1, nil, []string{"nobody of TealGo has reviewed", "gen/contract\n", "--force says that you trust"}, "generate", "smart-contract", "-a", "contract_name", "a")
	if b.tree("")["log"] != "" || b.tree("")["contracts/a/c.py"] != "" {
		t.Error("it ran")
	}
	code, out, diag := b.start(os.Args[0], "sub", "generate", "smart-contract", "-f", "-a", "contract_name", "two_words", "-a", "author", "Bob")
	if code != 0 || !strings.Contains(out, "contracts/two_words/c.py\ntwo_words; false\nThe generator smart-contract is done\n") {
		t.Error(code, out, diag)
	}
	got := b.tree("")
	if strings.ReplaceAll(got["log"], "\r", "") != "made two_words by "+said+"\n"+b.dir+"\n" || got["contracts/two_words/c.py"] != "class TwoWords:\n    path = '"+python+"'\n" {
		t.Errorf("%q", got)
	}
	if want := "note: author is no question of this generator, its templates get the text \"Bob\"\n"; !strings.Contains(diag, want) {
		t.Error(diag)
	}
	b.want(1, nil, []string{"no file is overwritten. In the way: contracts/two_words/c.py"}, "generate", "smart-contract", "-f", "-a", "contract_name", "two_words")
	b.want(1, nil, []string{"Error: fails: " + shell + " exit 3: exit status 3"}, "generate", "fails", "--force")

	// A yes counts for the generator, but not for another path or project.
	script, err := exec.LookPath("script")
	if err != nil {
		t.Skip("NOT RUN: the question needs the program script of util-linux or macOS")
	}
	answer := func(key, args string) string {
		t.Helper()
		ctx, stop := context.WithTimeout(t.Context(), time.Minute)
		defer stop()
		line := []string{"-qec", "tealgokit generate " + args, "/dev/null"}
		if runtime.GOOS == "darwin" { // the one of BSD takes the command as arguments
			line = append([]string{"-q", "/dev/null", "tealgokit", "generate"}, strings.Fields(args)...)
		}
		c := exec.CommandContext(ctx, script, line...)
		in, err := c.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		c.Dir, c.Env = b.dir, append(slices.Clone(b.env), "TERM=screen") // which nobody asks for its colors first
		go func() {
			for ctx.Err() == nil {
				in.Write([]byte(key))
				time.Sleep(time.Second)
			}
			in.Close()
		}()
		out, err := c.CombinedOutput()
		if err != nil {
			t.Errorf("%s: %v\n%s", args, err, out)
		}
		return string(out)
	}
	ran := func(name string) bool { return b.tree("contracts")[name+"/c.py"] != "" }
	if out := answer("n", "smart-contract -a contract_name no"); !strings.Contains(out, "Nothing is generated") || ran("no") {
		t.Error(out)
	}
	b.want(1, nil, nil, "generate", "smart-contract", "-a", "contract_name", "a")
	if out := answer("y", "smart-contract -p gen/contract -a contract_name path"); !ran("path") {
		t.Error(out)
	}
	b.want(1, nil, nil, "generate", "smart-contract", "-a", "contract_name", "a")
	if out := answer("y", "smart-contract -a contract_name yes"); !ran("yes") {
		t.Error(out)
	}
	b.want(0, nil, nil, "generate", "smart-contract", "-a", "contract_name", "a")
	b.want(1, nil, nil, "generate", "smart-contract", "-a", "contract_name", "b", "-p", "gen/contract")
	if !ran("a") || ran("b") {
		t.Error("the yes does not count as it should")
	}
	// It counts for the files as they were.
	b.write(map[string]string{"gen/contract/contracts/{{ contract_name }}/more.sh": "echo new\n"})
	b.want(1, nil, []string{"It has changed since you said yes to it", "--force says"}, "generate", "smart-contract", "-a", "contract_name", "changed")
	if out := answer("y", "smart-contract -a contract_name again"); ran("changed") || !ran("again") {
		t.Error(out)
	}
	b.want(0, nil, nil, "generate", "smart-contract", "-a", "contract_name", "changed")
	if !ran("changed") {
		t.Error("the second yes does not count")
	}
	b.write(map[string]string{".algokit.toml": "[project]\n", "other/.algokit.toml": "[generate.x]\npath = 'g'\n", "other/g/copier.yaml": ""})
	if code, _, diag := b.start(os.Args[0], "other", "generate", "x"); code != 1 {
		t.Error("another project:", diag)
	}
}

// TestAlgoKitGenerate makes the same calls to AlgoKit, whose path is in ALGOKIT,
// and compares the exit codes, the clients and the files. It gets the generator
// for Python from the network, for which AlgoKit needs pipx. ALGOKIT_PROJECT can
// name a project of a template of AlgoKit, whose own generators run then too.
func TestAlgoKitGenerate(t *testing.T) {
	algokit := os.Getenv("ALGOKIT")
	if algokit == "" {
		t.Skip("ALGOKIT is not set")
	}
	if _, err := exec.LookPath("pipx"); err != nil {
		t.Fatal(err)
	}
	b := generating(t)
	theirs := func(dir string, args ...string) (int, string) {
		t.Helper()
		code, out, diag := b.start(algokit, dir, append([]string{"--skip-version-check", "generate"}, args...)...)
		return code, out + diag
	}
	for _, c := range arguments {
		if code, all := theirs("", append([]string{"client"}, strings.Fields(c.args)...)...); code != c.code {
			t.Errorf("generate client %s: exit code %d, AlgoKit has %d\n%s", c.args, c.code, code, all)
		}
	}

	// Without a generator in the project both get the same version.
	for _, dir := range []string{"node_modules", ".venv"} {
		if err := os.RemoveAll(filepath.Join(b.dir, dir)); err != nil {
			t.Fatal(err)
		}
	}
	b.want(0, nil, nil, "compile", "py")
	b.want(0, []string{"hello_client.py"}, nil, "generate", "client", "artifacts/py/Hello", "-l", "python")
	b.want(0, []string{"d/hello.py"}, nil, "generate", "client", "artifacts/py", "-o", "d/{contract_name}.py")
	ours := []string{b.read("hello_client.py"), b.read("d/hello.py")}
	for _, name := range []string{"hello_client.py", "d/hello.py"} {
		if err := os.Remove(filepath.Join(b.dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	const pin = "2.2.0"
	for i, args := range [][]string{{"-l", "python"}, {"-o", "d/{contract_name}.py"}} {
		if code, all := theirs("", append([]string{"client", "artifacts/py/Hello.arc56.json", "-v", pin}, args...)...); code != 0 {
			t.Fatal(all)
		}
		if got := b.read([]string{"hello_client.py", "d/hello.py"}[i]); got != ours[i] || !strings.Contains(got, "byteCode") {
			t.Errorf("%q: another client than that of AlgoKit, %d and %d bytes", args, len(ours[i]), len(got))
		}
	}
	b.write(map[string]string{"dir/x": ""}) // which AlgoKit does not make
	// In the directory AlgoKit takes the interface inside the build, which has no programs.
	if code, all := theirs("", "client", "artifacts/py", "-v", pin, "-o", "dir/{contract_name}.py"); code != 0 {
		t.Fatal(all)
	}
	if strings.Contains(b.read("dir/hello.py"), "byteCode") {
		t.Error("the client has programs, so docs/KIT.md is wrong about the directory")
	}

	project := os.Getenv("ALGOKIT_PROJECT")
	if project == "" {
		return
	}
	for _, dir := range []string{"one", "two"} {
		if err := os.CopyFS(filepath.Join(b.dir, dir), os.DirFS(project)); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range []string{
		"smart-contract -f -a contract_name two_words", "env-file --force -a target_network testnet",
		"env-file -f -a target_network localnet -a use_generic_env false", "nosuch", "smart-contract x", "smart-contract -p nosuch", "smart-contract -a contract_name no",
	} {
		code, all := theirs("one", strings.Fields(args)...)
		own, out, diag := b.start(os.Args[0], "two", append([]string{"generate"}, strings.Fields(args)...)...)
		if own != code {
			t.Errorf("%s: exit code %d, AlgoKit has %d\n%s%s\n%s", args, own, code, out, diag, all)
		}
		if one, two := b.tree("one"), b.tree("two"); !maps.Equal(one, two) {
			t.Errorf("%s: %q, AlgoKit has %q", args, slices.Sorted(maps.Keys(two)), slices.Sorted(maps.Keys(one)))
		}
	}
	if b.tree("one")["smart_contracts/two_words/contract.py"] == "" || b.tree("one")[".env.testnet"] == "" {
		t.Error("the generators made nothing")
	}
}

const driver = `package drive

import (
	"os"
	"os/exec"
	"testing"

	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/mnemonic"
)

func TestDrive(t *testing.T) {
	node := tealtest.Start(t)
	words, err := mnemonic.FromPrivateKey(node.Account(t, 100_000_000).PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command("sh", "-c", os.Getenv("DRIVE"))
	c.Env = append(os.Environ(), "ALGOD_URL="+node.URL, "ALGOD_TOKEN="+node.Token, "FAUCET="+words)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
`

// TestGeneratedClients makes the clients of six contracts with the real
// generators, checks their types and calls four contracts on a private node. It
// gets packages from the network.
func TestGeneratedClients(t *testing.T) {
	if os.Getenv("TEALGOKIT_CLIENTS") == "" {
		t.Skip("NOT RUN: TEALGOKIT_CLIENTS=1 lets this test get packages with uv and bun")
	}
	node(t)
	b := initBench(t, map[string]string{
		"pledges.go": text(t, "examples/testdata/pledges.go"), "exchange.go": text(t, "examples/testdata/exchange.go"),
		"tariff.go": text(t, "m1/testdata/templates/tariff.go"), "arrays.py": text(t, "algopy/testdata/arrays.py"),
		"state.py": text(t, "algopy/testdata/state.py"), "py/records.py": text(t, "algopy/testdata/records.py"),
		"package.json": text(t, "tealtest/clients/package.json"), "bun.lock": text(t, "tealtest/clients/bun.lock"),
		"requirements.txt": text(t, "tealtest/clients/requirements.txt"), ".algokit.toml": "[project]\nname = 'clients'\n[package_manager]\njavascript = 'bun'\n",
		"drive.ts": text(t, "kit/cmd/tealgokit/testdata/clients/drive.ts"), "drive.py": text(t, "kit/cmd/tealgokit/testdata/clients/drive.py"),
	})
	for _, name := range []string{"UV_CACHE_DIR", "UV_PYTHON_INSTALL_DIR", "BUN_INSTALL_CACHE_DIR"} {
		if dir := os.Getenv(name); dir != "" {
			b.env = append(b.env, name+"="+dir)
		}
	}
	run := func(want int, part, program string, args ...string) {
		t.Helper()
		if code, out, diag := b.start(program, "", args...); code != want || !strings.Contains(out+diag, part) {
			t.Fatalf("%s %q: exit code %d, want %d and %q\n%s%s", program, args, code, want, part, out, diag)
		}
	}
	b.want(0, nil, nil, "compile", "tariff.go", "-T", "FEE=5", "-T", "ROUNDS=3", "-T", "OPEN=true", "-T", "KEY=0x6c6f77", "-T", "CAP=1", "-T", "TIER=0")
	// The first clients come from generators of the network, at the pinned versions.
	b.want(0, []string{"pledgesClient.ts\n"}, nil, "generate", "client", "pledges.go", "-l", "typescript")
	b.want(0, []string{"pledges_client.py\n"}, nil, "generate", "client", "pledges.go", "-l", "python")
	first := map[string]string{"pledgesClient.ts": b.read("pledgesClient.ts"), "pledges_client.py": b.read("pledges_client.py")}
	run(0, "", "bun", "install", "--frozen-lockfile", "--ignore-scripts")
	run(0, "", "uv", "venv", "-q", ".venv")
	run(0, "", "uv", "pip", "install", "-q", "--python", ".venv", "-r", "requirements.txt", "mypy==2.5.0")
	b.want(0, []string{"records_client.py", "exchange_client.py"}, nil, "generate", "client", "-l", "python")
	for _, name := range []string{"pledges.go", "exchange.go", "tariff.go", "arrays.py", "state.py"} {
		b.want(0, nil, []string{"fits the source"}, "generate", "client", name, "-l", "typescript")
	}
	for name, text := range first {
		if text == "" || b.read(name) != text {
			t.Errorf("%s: the generator of the project makes another client than that of the network", name)
		}
	}
	// ARC-56 allows a method as the source of a default value. The generator for
	// TypeScript does not know it. If this fails, tell so in docs/CLIENTS.md.
	b.want(1, nil, []string{"defaultValue.source is not one of enum values"}, "generate", "client", "py", "-l", "typescript")

	b.want(0, nil, nil, "init", "-n", "drive", "--defaults", "--no-workspace", "--no-git", "--no-bootstrap")
	b.write(map[string]string{"drive/drive_test.go": driver})
	if err := os.Remove(filepath.Join(b.dir, "drive/savings_test.go")); err != nil {
		t.Fatal(err)
	}
	env := b.env
	drives := map[string]string{"drive.ts": "cd .. && bun drive.ts", "drive.py": "cd .. && .venv/bin/python drive.py"}
	drive := func(want int, file, part string) {
		t.Helper()
		b.env = append(slices.Clone(env), "DRIVE="+drives[file], "PYTHONDONTWRITEBYTECODE=1",
			"TEALGO_TRACE="+b.dir) // the Python client asks for a trace with each read-only call
		if code, out, diag := b.start("go", "drive", "test", "-count=1", "."); code != want || !strings.Contains(out, part) {
			t.Errorf("%s: exit code %d, want %d and %q\n%s%s", file, code, want, part, out, diag)
		}
		b.env = env
	}
	types := map[string][]string{
		"drive.ts": {"bun", "node_modules/typescript/bin/tsc", "--noEmit", "--strict", "--skipLibCheck", "--target", "esnext",
			"--module", "preserve", "--types", "node", "drive.ts", "exchangeClient.ts"},
		"drive.py": {".venv/bin/mypy", "--strict", "drive.py", "exchange_client.py", "records_client.py"},
	}
	for _, file := range []string{"drive.ts", "drive.py"} {
		run(0, "", types[file][0], types[file][1:]...)
		drive(0, file, "ok  ")
	}
}
