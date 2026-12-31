package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// forge changes files of a build and writes their hashes into its manifest, as
// somebody would who wants the build to look whole.
func (b *bench) forge(dir string, files map[string]string, manifest func(map[string]any)) {
	b.Helper()
	m := map[string]any{}
	if err := json.Unmarshal([]byte(b.read(dir+"/manifest.json")), &m); err != nil {
		b.Fatal(err)
	}
	for name, text := range files {
		m["files"].(map[string]any)[name] = fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
		b.write(map[string]string{dir + "/" + name: text})
	}
	if manifest != nil {
		manifest(m)
	}
	text, err := json.Marshal(m)
	if err != nil {
		b.Fatal(err)
	}
	b.write(map[string]string{dir + "/manifest.json": string(text)})
}

// other is a program that anybody can update, for the AVM of the stage.
const other = "\x81\x02\x43"

// TestDeployForged deploys builds that somebody changed so that their manifest
// fits. Only the source says what is deployed.
func TestDeployForged(t *testing.T) {
	s := newStage(t, 13, map[string]string{".algokit.toml": contractFile})
	const dir = "artifacts/contracts/vault"
	version := func(v string) func(map[string]any) { return func(m map[string]any) { m["compiler"] = v } }
	abi := func() string {
		return strings.Replace(s.tree(dir)["contract.arc56.json"], `"total"`, `"totem"`, 1)
	}
	for _, c := range []struct {
		name     string
		files    func() map[string]string
		manifest func(map[string]any)
		want     string
	}{
		{"approval", func() map[string]string { return map[string]string{"approval.bin": "\x0d" + other} }, nil, "approval.bin is not the file that the compiler writes for this source. Somebody changed the build"},
		{"clear", func() map[string]string { return map[string]string{"clear.bin": "\x0d" + other} }, nil, "clear.bin is not the file that the compiler writes"},
		{"interface", func() map[string]string { return map[string]string{"contract.arc56.json": abi()} }, nil, "contract.arc56.json is not the file"},
		{"other version", func() map[string]string { return map[string]string{"approval.bin": "\x0d" + other} }, version("0.1.0"), `TealGo "0.1.0" made the build, and this one, `},
	} {
		s.vault(vault{name: "vault"}, 5)
		var files map[string]string
		if c.files != nil {
			files = c.files()
		}
		s.forge(dir, files, c.manifest)
		again := "Build it again: tealgokit compile --target-avm-version 13 -T FEE=VALUE contracts/vault.go"
		s.still(1, []string{c.want, again, "nothing was sent"})
		s.still(1, []string{c.want, again}, "--dry-run")
	}
	// The sizes come from the compiler and not from the manifest. The ends of lines
	// of the interface can be those of Windows.
	s.vault(vault{name: "vault"}, 5)
	s.forge(dir, map[string]string{"contract.arc56.json": strings.ReplaceAll(s.read(dir+"/contract.arc56.json"), "\n", "\r\n")}, func(m map[string]any) {
		version("0.1.0")(m)
		m["extraPages"], m["schema"] = 3, map[string]any{"global": map[string]any{"uint": 9}}
	})
	s.changes([]string{"vault created"})
	if p := s.app(s.only()).Params; p.ExtraProgramPages != 0 || p.GlobalStateSchema.NumUint != 1 {
		t.Errorf("%d extra pages, sizes %+v", p.ExtraProgramPages, p.GlobalStateSchema)
	}
}

// only is the only application of the owner.
func (s *stage) only() uint64 {
	s.Helper()
	info, err := s.node.Algod.AccountInformation(s.owner.Address.String()).Do(s.Context())
	if err != nil || len(info.CreatedApps) != 1 {
		s.Fatal(err, len(info.CreatedApps))
	}
	return info.CreatedApps[0].Id
}

// TestCallForged calls a method whose interface somebody changed.
func TestCallForged(t *testing.T) {
	s := newCounter(t, 13)
	const dir = "artifacts/contracts/shop"
	text := s.read(dir + "/contract.arc56.json")
	forged := strings.Replace(text, `"name":"tip"`, `"name":"top"`, 1)
	if forged == text {
		t.Fatal("there is no method tip")
	}
	s.forge(dir, map[string]string{"contract.arc56.json": forged}, nil)
	for _, more := range [][]string{nil, {"--dry-run"}} {
		s.call(1, 0, []string{"contract.arc56.json is not the file that the compiler writes for this source"}, append(more, "top", "--pay", "1")...)
	}
}

// TestGenerateForged makes clients of builds that somebody changed.
func TestGenerateForged(t *testing.T) {
	b := generating(t)
	const dir = "artifacts/contracts/counter"
	b.want(0, nil, nil, "generate", "client", "contracts/counter.go", "-l", "typescript")
	good := b.tree(dir)
	client := b.read("counterClient.ts")
	b.forge(dir, map[string]string{"approval.bin": "\x0e" + other}, nil)
	b.want(0, nil, []string{"contracts/counter.go: built " + dir + ", because approval.bin is not the file that the compiler writes for this source"}, "generate", "client", "contracts/counter.go", "-l", "typescript")
	if b.read("counterClient.ts") != client || fmt.Sprint(b.tree(dir)) != fmt.Sprint(good) {
		t.Error("the client or the build is the forged one")
	}
	// The copy beside a build of Python is what other generators read.
	b.want(0, nil, nil, "generate", "client", "py/hello.py", "-l", "typescript")
	copied := filepath.ToSlash(strings.TrimSuffix(dirs(b.tree("artifacts/py"))[0], "/")) + ".arc56.json"
	good = b.tree("artifacts/py")
	b.write(map[string]string{"artifacts/py/" + copied: `{"name":"Hello","networks":{}}`})
	b.want(0, nil, []string{".arc56.json is not the file"}, "generate", "client", "py/hello.py", "-l", "typescript")
	if fmt.Sprint(b.tree("artifacts/py")) != fmt.Sprint(good) {
		t.Error("the forged copy is still there")
	}
}

// TestLinkForged links the build of another project of the workspace.
func TestLinkForged(t *testing.T) {
	b := initBench(t, map[string]string{
		".algokit.toml":       "[project]\ntype = 'workspace'\nprojects_root_path = 'p'\n",
		"p/a/.algokit.toml":   "[project]\ntype = 'contract'\nname = 'a'\n",
		"p/a/counter.go":      text(t, counter),
		"p/web/.algokit.toml": "[project]\ntype = 'frontend'\nname = 'web'\nartifacts = 'c'\n",
	})
	b.put("p/web/" + venv + "/algokitgen-py")
	link := func(want ...string) string {
		t.Helper()
		code, out, diag := b.start(os.Args[0], "p/web", "project", "link", "-l", "python", "--all")
		for _, part := range want {
			if code != 0 || !strings.Contains(diag, part) {
				t.Errorf("exit code %d, no %q in\n%s%s", code, part, out, diag)
			}
		}
		return b.tree("p/web/c")["counter.py"]
	}
	link("a has no build in ")
	b.want(0, nil, nil, "compile", "p/a/counter.go")
	good := link("fits the source")
	b.forge("p/a/artifacts/counter", map[string]string{"approval.bin": "\x0e" + other}, nil)
	if got := link("approval.bin is not the file that the compiler writes"); got != good || good == "" {
		t.Error("the client is the one of the forged build")
	}
}
