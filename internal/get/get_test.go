package get

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/mod/sumdb/dirhash"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/front"
	_ "github.com/AlgoNode/tealgo/internal/nofallback"
)

const (
	lab     = "github.com/some/lab"
	pack    = "// A package.\n//\n//tealgo:package\npackage "
	license = "Permission is hereby granted\n"
	member  = "//tealgo:app\npackage c\n\nimport \"" + lab + "/set\"\n\n//tealgo:method\nfunc Twice(x uint64) uint64 { return set.Twice(x) }\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
)

// isolate takes the settings of the machine out of git and makes every address
// that is not a directory here an error instead of a request.
func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("LC_ALL", "C")
	for _, name := range []string{"https_proxy", "HTTPS_PROXY", "ALL_PROXY"} {
		t.Setenv(name, "http://127.0.0.1:1")
	}
	for _, name := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+name+"_NAME", "t")
		t.Setenv("GIT_"+name+"_EMAIL", "t@example.com")
	}
	redirect(t)
	t.Setenv("TMPDIR", t.TempDir())
	t.Cleanup(func() {
		if left, err := os.ReadDir(os.Getenv("TMPDIR")); err != nil || len(left) > 0 {
			t.Errorf("temporary files are left: %v %v", left, err)
		}
	})
}

// redirect sends addresses to others, as pairs, by a setting of git.
func redirect(t *testing.T, pairs ...string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_COUNT", fmt.Sprint(len(pairs)/2))
	for i := 0; i < len(pairs); i += 2 {
		t.Setenv(fmt.Sprintf("GIT_CONFIG_KEY_%d", i/2), "url."+pairs[i+1]+".insteadOf")
		t.Setenv(fmt.Sprintf("GIT_CONFIG_VALUE_%d", i/2), pairs[i])
	}
}

func shell(t *testing.T, dir, input string, args ...string) string {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir, c.Stdin = dir, strings.NewReader(input)
	var said bytes.Buffer
	c.Stderr = &said
	out, err := c.Output()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", args, err, &said)
	}
	return strings.TrimSpace(string(out))
}

// publish makes a version of a repository from pairs of a file and its text.
func publish(t *testing.T, dir, tag string, files ...string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		shell(t, dir, "", "init", "-q", "-b", "main")
	}
	shell(t, dir, "", "rm", "-rfq", "--ignore-unmatch", ".")
	write(t, dir, files...)
	shell(t, dir, "", "add", "-A")
	shell(t, dir, "", "commit", "-qm", "x", "--allow-empty")
	shell(t, dir, "", "tag", "-f", tag)
}

func write(t *testing.T, dir string, files ...string) {
	t.Helper()
	for i := 0; i < len(files); i += 2 {
		name := filepath.Join(dir, files[i])
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(files[i+1]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// laboratory is a repository with a package that needs another one.
func laboratory(t *testing.T) string {
	dir := filepath.Join(t.TempDir(), "lab")
	for _, version := range []string{"v0.1.0", "v0.2.0", "v0.3.0-rc.1"} {
		publish(t, dir, version,
			"go.mod", "module "+lab+"\n", "LICENSE", license, "README.md", "# lab "+version, "main.go", "package main\n", "tool.sh", "exit 1\n",
			"set/set.go", pack+"set\n\nimport \""+lab+"/tree\"\n\n// Twice of "+version+"\nfunc Twice(x uint64) uint64 { return tree.Add(x, x) }\n",
			"set/set_test.go", "package set\n", "set/README.md", "# set", "set/notes.txt", "x", "set/testdata/a.go", "package a\n",
			"tree/NOTICE", "tree by somebody\n", "tree/tree.go", pack+"tree\n\nfunc Add(a, b uint64) uint64 { return a + b }\n",
			"alone/alone.go", pack+"alone\n\nconst One uint64 = 1\n")
	}
	return dir
}

// contract is a new module with a contract that imports from the laboratory.
func contract(t *testing.T) string {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module example.com/shop\n", "c.go", member)
	return dir
}

func try(dir string, args ...string) (string, error) {
	var from []string
	for len(args) > 1 && args[0] == "-from" {
		from, args = append(from, args[1]), args[2:]
	}
	var out strings.Builder
	err := Get(context.Background(), dir, args, from, &out)
	return out.String(), err
}

func must(t *testing.T, dir, want string, args ...string) {
	t.Helper()
	if out, err := try(dir, args...); err != nil || out != want {
		t.Fatalf("get %s: %v\n%s", args, err, out)
	}
}

// snapshot has every name below a directory, with the content of the files.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	err := filepath.WalkDir(dir, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, name)
		if all[filepath.ToSlash(rel)] = d.Type().String(); d.Type().IsRegular() && rel != lockFile { // Windows lets nobody read a locked file
			text, err := os.ReadFile(name)
			all[filepath.ToSlash(rel)] = string(text)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// refused needs an error with a text, and a tree that stays what it was.
func refused(t *testing.T, dir, want string, args ...string) {
	t.Helper()
	before := snapshot(t, dir)
	out, err := try(dir, args...)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("get %s: %v, want %q\n%s", args, err, want, out)
	}
	if !maps.Equal(before, snapshot(t, dir)) {
		t.Errorf("get %s has failed and changed the tree", args)
	}
}

func build(t *testing.T, dir string) (*compiler.Artifact, error) {
	t.Helper()
	file := filepath.Join(dir, "c.go")
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return compiler.BuildWith("c.go", text, compiler.Options{Module: compiler.ModuleOf(file)})
}

// TestGet follows what tealgo get is for: a fixed version of a package comes into
// the tree with its digest, the contract imports it by the path of its
// repository, and the build needs nothing else and gives the same bytes as with a
// copy by hand.
func TestGet(t *testing.T) {
	isolate(t)
	from := laboratory(t)
	redirect(t, "https://github.com/some/", filepath.ToSlash(filepath.Dir(from))+"/")
	dir := contract(t)
	if _, err := build(t, dir); err == nil || !strings.Contains(err.Error(), "tealgo get") {
		t.Fatal("built without the copy:", err)
	}
	must(t, dir, "added "+lab+"/set v0.1.0\nadded "+lab+"/tree v0.1.0\n", lab+"/set@v0.1.0")

	tree := snapshot(t, dir)
	at := front.CopyDir + "/" + lab + "/"
	var files []string
	for name, text := range tree {
		if text != fs.ModeDir.String() {
			files = append(files, name)
		}
	}
	slices.Sort(files)
	if want := []string{front.CopyDir + "/.gitattributes", at + "LICENSE", at + "set/README.md", at + "set/set.go", at + "tree/NOTICE", at + "tree/tree.go", "c.go", "go.mod", front.SumFile}; !slices.Equal(files, want) {
		t.Errorf("the tree has %q", files)
	}
	// The digest of the module is what go.sum has: dirhash of the files that git
	// has at the tag.
	at1 := filepath.Join(t.TempDir(), "at")
	shell(t, "", "", "clone", "-q", "--branch", "v0.1.0", from, at1)
	if err := os.RemoveAll(filepath.Join(at1, ".git")); err != nil {
		t.Fatal(err)
	}
	digest, err := dirhash.HashDir(at1, lab+"@v0.1.0", dirhash.Hash1)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(tree[front.SumFile], "\n")
	if len(lines) != 4 || lines[0] != lab+" v0.1.0 "+digest || !strings.HasPrefix(lines[1], lab+" v0.1.0/set h1:") || !strings.HasPrefix(lines[2], lab+" v0.1.0/tree h1:") {
		t.Errorf("the digest is %s, and %s has\n%s", digest, front.SumFile, tree[front.SumFile])
	}

	// No git and no network from here on.
	t.Setenv("PATH", t.TempDir())
	got, err := build(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	hand := contract(t)
	local := func(text string) string { return strings.ReplaceAll(text, lab, "example.com/shop/lab") }
	write(t, hand, "c.go", local(member), "lab/set/set.go", local(tree[at+"set/set.go"]), "lab/tree/tree.go", tree[at+"tree/tree.go"])
	want, err := build(t, hand)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"approval.bin", "clear.bin"} {
		if len(got.Files[name]) == 0 || !bytes.Equal(got.Files[name], want.Files[name]) {
			t.Errorf("another %s than with a copy by hand", name)
		}
	}
	if again, err := build(t, dir); err != nil || !maps.EqualFunc(again.Files, got.Files, bytes.Equal) {
		t.Error("two builds differ:", err)
	}
	refused(t, dir, "needs git", lab+"/set@v0.2.0")

	// One changed byte in a copy stops the build, also in a license.
	for _, name := range []string{"set/set.go", "tree/tree.go", "set/README.md", "LICENSE", "tree/NOTICE"} {
		write(t, dir, at+name, tree[at+name]+"\n")
		if _, err := build(t, dir); err == nil || !strings.Contains(err.Error(), "are not those of v0.1.0") {
			t.Errorf("%s is changed and the build says: %v", name, err)
		}
		write(t, dir, at+name, tree[at+name])
	}
	if _, err := build(t, dir); err != nil {
		t.Error(err)
	}
}

// TestVersions updates, removes, lists and repairs copies.
func TestVersions(t *testing.T) {
	isolate(t)
	from := laboratory(t)
	redirect(t, "https://github.com/some/lab", filepath.ToSlash(from))
	dir := contract(t)
	list := func(want string, bad bool) {
		t.Helper()
		var out strings.Builder
		if err := List(dir, &out); out.String() != want || bad != (err != nil) {
			t.Errorf("list: %v\n%s", err, &out)
		}
	}
	list("", false)
	must(t, dir, "added "+lab+"/tree v0.1.0\n", lab+"/tree@v0.1.0")
	// The latest version is no release candidate. All of a module moves.
	must(t, dir, "added "+lab+"/alone v0.2.0\nchanged "+lab+"/tree v0.1.0 to v0.2.0\n", lab+"/alone")
	must(t, dir, "changed "+lab+"/alone v0.2.0 to v0.3.0-rc.1\nadded "+lab+"/set v0.3.0-rc.1\nchanged "+lab+"/tree v0.2.0 to v0.3.0-rc.1\n", lab+"/set@v0.3.0-rc.1")
	must(t, dir, "", lab+"/set@v0.3.0-rc.1")
	must(t, dir, "changed "+lab+"/alone v0.3.0-rc.1 to v0.2.0\nchanged "+lab+"/set v0.3.0-rc.1 to v0.2.0\nchanged "+lab+"/tree v0.3.0-rc.1 to v0.2.0\n", lab+"/set@latest")
	list(lab+"/alone\tv0.2.0\tok\n"+lab+"/set\tv0.2.0\tok\n"+lab+"/tree\tv0.2.0\tok\n", false)

	copy := filepath.Join(dir, front.CopyDir, lab)
	write(t, copy, "alone/alone.go", "changed", "alone/more.go", "package alone\n")
	if err := os.RemoveAll(filepath.Join(copy, "tree")); err != nil {
		t.Fatal(err)
	}
	list(lab+"/alone\tv0.2.0\tchanged\n"+lab+"/set\tv0.2.0\tok\n"+lab+"/tree\tv0.2.0\tmissing\n", true)
	if _, err := build(t, dir); err == nil || !strings.Contains(err.Error(), "tealgo get "+lab+"/tree@v0.2.0") {
		t.Error("built without a copy:", err)
	}
	must(t, dir, "restored "+lab+"/alone v0.2.0\nrestored "+lab+"/tree v0.2.0\n", lab+"/tree@v0.2.0")
	if _, err := os.Stat(filepath.Join(copy, "alone/more.go")); err == nil {
		t.Error("a file that was added is still there")
	}

	refused(t, dir, lab+"/set imports it", lab+"/tree@none")
	refused(t, dir, "there is no copy of "+lab+"/more", lab+"/more@none")
	write(t, dir, front.CopyDir+"/notes.txt", "mine")
	refused(t, dir, "notes.txt belongs to no line", lab+"/set@none")
	if err := os.Remove(filepath.Join(dir, front.CopyDir, "notes.txt")); err != nil {
		t.Fatal(err)
	}
	must(t, dir, "note: "+lab+"/tree stays. If no contract imports it: tealgo get "+lab+"/tree@none\nremoved "+lab+"/set v0.2.0\n", lab+"/set@none")
	must(t, dir, "removed "+lab+"/alone v0.2.0\nremoved "+lab+"/tree v0.2.0\n", lab+"/tree@none", lab+"/alone@none")
	if left := slices.Sorted(maps.Keys(snapshot(t, dir))); !slices.Equal(left, []string{".", "c.go", "go.mod"}) {
		t.Errorf("after all is removed: %q", left)
	}

	// A tag that moved, and one that is gone. Copies stay what they are.
	must(t, dir, "added "+lab+"/set v0.2.0\nadded "+lab+"/tree v0.2.0\n", lab+"/set")
	publish(t, from, "v0.2.0", "go.mod", "module "+lab+"\n", "alone/alone.go", pack+"alone\n")
	refused(t, dir, "Somebody moved the tag", lab+"/set@v0.2.0")
	refused(t, dir, "Somebody moved the tag", lab+"/alone")
	shell(t, from, "", "tag", "-d", "v0.2.0")
	refused(t, dir, "no version v0.2.0 of "+lab+"/alone. It has v0.1.0, v0.3.0-rc.1", lab+"/alone@v0.2.0")
	if _, err := build(t, dir); err != nil {
		t.Error(err)
	}
	// A package that the new version does not have goes only if somebody says so.
	publish(t, from, "v0.4.0", "go.mod", "module "+lab+"\n", "tree/tree.go", pack+"tree\n")
	refused(t, dir, lab+"/set@v0.4.0: the module has no such package", lab+"/tree@v0.4.0")
	must(t, dir, "note: "+lab+"/tree has no license file, so nothing says that you may use it\nnote: "+lab+"/tree stays. If no contract imports it: tealgo get "+lab+"/tree@none\nchanged "+lab+"/tree v0.2.0 to v0.4.0\nremoved "+lab+"/set v0.2.0\n", lab+"/tree@v0.4.0", lab+"/set@none")
}

// TestModules finds modules in directories, at a higher major version and at the
// root of a repository, and takes what they need from other repositories.
func TestModules(t *testing.T) {
	isolate(t)
	from, base := laboratory(t), t.TempDir()
	many := filepath.Join(base, "many")
	publish(t, many, "v2.0.0", "go.mod", "module example.org/many/v2\n", "LICENSE", license, "a/a.go", pack+"a\n\nconst A uint64 = 2\n", "a/deep/deep.go", pack+"deep\n")
	publish(t, many, "a/v0.5.0", "go.mod", "module example.org/many\n", "LICENSE", license, "a/go.mod", "module example.org/many/a\n", "a/a.go", pack+"a\n\nconst A uint64 = 5\n", "a/deep/deep.go", pack+"deep\n")
	shell(t, many, "", "tag", "v0.9.0")
	source := "-from"
	place := "example.org/many=" + many
	dir := contract(t)
	must(t, dir, "added example.org/many/a v0.5.0\nadded example.org/many/a/deep v0.5.0\nadded example.org/many/v2/a v2.0.0\n",
		source, place, "example.org/many/a", "example.org/many/a/deep@v0.5.0", "example.org/many/v2/a")
	if text := snapshot(t, dir)[front.CopyDir+"/example.org/many/a/LICENSE"]; text != license {
		t.Error("the license of the repository is missing for a module in a directory")
	}
	refused(t, dir, "cannot tell the repository of example.org/many/a", "example.org/many/a")

	// A package at the root, which needs two other repositories.
	owner := filepath.Join(base, "owner")
	must(t, dir, "added "+lab+"/set v0.2.0\nadded "+lab+"/tree v0.2.0\n", source, lab+"="+from, lab+"/set")
	sum := snapshot(t, dir)[front.SumFile]
	files := []string{"go.mod", "module example.org/owner\n", "LICENSE", license, "owner.go", pack + "owner\n\nimport (\n\t\"" + lab + "/set\"\n\t\"example.org/many/v2/a\"\n\t\"tealgo/math\"\n)\n\nfunc F(x uint64) uint64 { return set.Twice(math.Average(x, a.A)) }\n"}
	publish(t, owner, "v0.1.0", files...)
	fresh := contract(t)
	all := []string{source, "example.org/owner=" + owner, source, place, source, lab + "=" + from, "example.org/owner"}
	refused(t, fresh, "names no version of it", all...)
	publish(t, owner, "v0.1.1", append(files, front.SumFile, sum)...)
	must(t, fresh, "added example.org/many/v2/a v2.0.0\nadded example.org/owner v0.1.1\nadded "+lab+"/set v0.2.0\nadded "+lab+"/tree v0.2.0\n", all...)
	write(t, fresh, "c.go", "//tealgo:app\npackage c\n\nimport \"example.org/owner\"\n\n//tealgo:method\nfunc F(x uint64) uint64 { return owner.F(x) }\n\n//tealgo:clear\nfunc Clear() bool { return true }\n")
	if _, err := build(t, fresh); err != nil {
		t.Error(err)
	}
	// An older version stays an error until it is named. A newer one is fine.
	older := contract(t)
	must(t, older, "added "+lab+"/tree v0.1.0\n", source, lab+"="+from, lab+"/tree@v0.1.0")
	refused(t, older, "needs "+lab+" v0.2.0 or later, and here is v0.1.0. Name both: tealgo get "+lab+"/set@v0.2.0", all...)
	newer := contract(t)
	must(t, newer, "added "+lab+"/tree v0.3.0-rc.1\n", source, lab+"="+from, lab+"/tree@v0.3.0-rc.1")
	if _, err := try(newer, all...); err != nil {
		t.Error(err)
	}
	if text := snapshot(t, newer)[front.SumFile]; strings.Contains(text, lab+" v0.2.0") || !strings.Contains(text, lab+" v0.3.0-rc.1/set ") {
		t.Errorf("the newer version did not stay:\n%s", text)
	}
	// The other repository moved its tag since.
	publish(t, owner, "v0.1.2", append(files, front.SumFile, strings.Replace(sum, lab+" v0.2.0 h1:", lab+" v0.2.0 h1:x", 1))...)
	refused(t, contract(t), "and the repository has", all...)
	same := contract(t)
	must(t, same, "added "+lab+"/tree v0.2.0\n", source, lab+"="+from, lab+"/tree@v0.2.0")
	refused(t, same, "v0.2.0 has the digest h1:x", all...)
	// A module in a directory of the one that needs it.
	place = "example.org/many=" + many
	nested := contract(t)
	must(t, nested, "added example.org/many/a v0.5.0\n", source, place, "example.org/many/a")
	publish(t, many, "v0.9.1", "go.mod", "module example.org/many\n", "LICENSE", license, "a/go.mod", "module example.org/many/a\n", front.SumFile, snapshot(t, nested)[front.SumFile],
		"b/b.go", pack+"b\n\nimport \"example.org/many/a\"\n\nconst B uint64 = a.A\n")
	must(t, contract(t), "added example.org/many/a v0.5.0\nadded example.org/many/b v0.9.1\n", source, place, "example.org/many/b")
	refused(t, newer, "example.org/owner is named twice", source, "example.org/owner="+owner, "example.org/owner@v0.1.1", "example.org/owner@v0.1.2")
	refused(t, newer, "cannot have v0.1.0 and v0.2.0 in one module", source, lab+"="+from, lab+"/set@v0.1.0", lab+"/tree@v0.2.0")
}

// TestArguments refuses what git could take for an option or another transport,
// before git sees it. Git has to refuse the transports itself too, since an
// address can also come from a redirect or from its settings.
func TestArguments(t *testing.T) {
	isolate(t)
	from, dir := laboratory(t), contract(t)
	mark := filepath.Join(t.TempDir(), "mark")
	for _, c := range [][]string{
		{"malformed import path", "--upload-pack=touch " + mark},
		{"malformed import path", "-x.com/a/b"},
		{"malformed import path", "github.com/some/../lab"},
		{"malformed import path", "github.com/some/lab set"},
		{"malformed import path", "https://github.com/some/lab"},
		{"has no name of a host", "tealgo/math"},
		{"has no name of a host", "fmt"},
		{"belongs to this module", "example.com/shop/lib"},
		{"belongs to this module", "example.com/shop"},
		{"cannot tell the repository", "example.org/a/b"},
		{"a version is a tag", lab + "/set@main"},
		{"a version is a tag", lab + "/set@v1"},
		{"a version is a tag", lab + "/set@v1.0.0+x"},
		{"a version is a tag", lab + "/set@--upload-pack"},
		{"a version is a tag", lab + "/set@"},
		{"is named twice", lab + "/set@none", lab + "/set"},
		{"is no repository", "-from", lab + "=--upload-pack=touch " + mark, lab + "/set"},
		{"no address", "-from", lab + "=ext::sh -c touch% " + mark, lab + "/set"},
		{"no address", "-from", lab + "=git://127.0.0.1/lab", lab + "/set"},
		{"no address", "-from", lab + "=http://127.0.0.1/lab", lab + "/set"},
		{"no address", "-from", lab + "=file://" + from, lab + "/set"},
		{"no address", "-from", lab + "=ssh://-oProxyCommand=touch/x", lab + "/set"},
		{"no address", "-from", lab + "=a@b:-x", lab + "/set"},
		{"no address", "-from", lab + "=" + dir + "/none", lab + "/set"},
		{"no address", "-from", lab, lab + "/set"},
		{"malformed module path", "-from", "-x=" + from, lab + "/set"},
	} {
		if c[0] == "is named twice" {
			must(t, dir, "added "+lab+"/set v0.2.0\nadded "+lab+"/tree v0.2.0\n", "-from", lab+"="+from, lab+"/set")
		}
		refused(t, dir, c[0], c[1:]...)
	}
	// The same addresses without our check, for both commands that take one.
	for _, a := range []string{"ext::sh -c touch% " + mark, "git://127.0.0.1:1/lab", "http://127.0.0.1:1/lab", "ftp://127.0.0.1:1/lab"} {
		r := &repository{root: lab, address: a}
		if err := r.read(context.Background()); err == nil || !strings.Contains(err.Error(), "not allowed") {
			t.Errorf("git reads the tags of %s: %v", a, err)
		}
		at := release{dir: ""}
		at.Path, at.Version.Version = lab, "v0.1.0"
		if _, err := r.fetch(context.Background(), at, t.TempDir()); err == nil || !strings.Contains(err.Error(), "not allowed") {
			t.Errorf("git fetches from %s: %v", a, err)
		}
		// By a setting of the user, which git applies after our check.
		redirect(t, "https://github.com/some/lab", a)
		refused(t, dir, "not allowed", lab+"/set@v0.1.0")
		redirect(t)
	}
	// An option in the place of an address is an address that does not exist.
	strange := regexp.MustCompile("strange (path|host)name '--upload-pack=touch ") // a host on Windows, where mark has a colon
	r := &repository{root: lab, address: "--upload-pack=touch " + mark}
	if err := r.read(context.Background()); err == nil || !strange.MatchString(err.Error()) {
		t.Error("an option passes:", err)
	}
	at := release{}
	at.Path, at.Version.Version = lab, "v0.1.0"
	if _, err := r.fetch(context.Background(), at, t.TempDir()); err == nil || !strange.MatchString(err.Error()) {
		t.Error("an option passes:", err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("git has run a command of an argument")
	}
	none := t.TempDir()
	refused(t, none, "module example.com/shop", lab+"/set")
}

// TestStrangers refuses what another repository names: paths and versions in its
// go.mod and its SumFile, and imports.
func TestStrangers(t *testing.T) {
	isolate(t)
	digest := " h1:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=\n"
	for i, c := range []struct{ want, mod, sum, imports string }{
		{"its go.mod is that of", "module github.com/other/lab\n", "", ""},
		{"its go.mod is that of", "module --upload-pack=x\n", "", ""},
		{"its go.mod is that of", "", "", ""},
		{"malformed import path", "", "", "--upload-pack=x"},
		{"malformed import path", "", "", "../../other"},
		{"no name of a host", "", "", "os/exec"},
		{"belongs to this module", "", "", "example.com/shop/lib"},
		{"names no version of it", "", "", "github.com/other/lib"},
		{"cannot tell the repository", "", "ext::x.com/a v1.0.0" + digest + "example.org/a v1.0.0" + digest, "example.org/a/b"},
		{`"--upload-pack" is no version`, "", "github.com/other/lib --upload-pack" + digest, "github.com/other/lib"},
		{"tealgo.sum:1 is not a line", "", "../lib v1.0.0" + digest, ""},
		{"tealgo.sum:1 is not a line", "", "github.com/other/lib v1.0.0/../x" + digest, ""},
		{"tealgo.sum has no line for github.com/other/lib v1.0.0", "", "github.com/other/lib v1.0.0/x" + digest, ""},
		{"tealgo.sum:1 is not a line", "", "tealgo v1.0.0" + digest, ""},
		{"tealgo.sum:2 is not a line", "", "a.b/c v1.0.0" + digest + "a.b/c v1.1.0" + digest, ""},
	} {
		from := filepath.Join(t.TempDir(), "lab")
		if c.mod == "" && i != 2 {
			c.mod = "module " + lab + "\n"
		}
		text := pack + "set\n"
		if c.imports != "" {
			text += "\nimport \"" + c.imports + "\"\n"
		}
		files := []string{"go.mod", c.mod, "LICENSE", license, "set/set.go", text}
		if c.sum != "" {
			files = append(files, front.SumFile, c.sum)
		}
		publish(t, from, "v0.1.0", files...)
		other := filepath.Join(t.TempDir(), "other")
		publish(t, other, "v1.0.0", "go.mod", "module github.com/other/lib\n")
		redirect(t, "https://github.com/some/lab", filepath.ToSlash(from), "https://github.com/other/lib", filepath.ToSlash(other))
		refused(t, contract(t), c.want, lab+"/set")
	}
}

// TestFind picks the version of a package from the tags of a repository, which
// have no order that counts.
func TestFind(t *testing.T) {
	for _, c := range []struct{ tags, pkg, version, want string }{
		{"v0.9.0-rc.1 v0.8.0 v0.8.1-rc.1", "set", "", "- v0.8.0"},
		{"v0.8.0-rc.1 v0.8.0-rc.10 v0.8.0-rc.9", "set", "", "- v0.8.0-rc.10"},
		{"v0.10.0 v0.9.0", "set", "", "- v0.10.0"},
		{"v2.0.0 v1.0.0", "set", "", "- v1.0.0"},
		{"v2.0.0 v1.0.0", "v2/set", "", "/v2 v2.0.0"},
		{"v2.0.0 v1.0.0", "set", "v2.0.0", ""},
		{"v1 v1.0 1.0.0 v1.0.0+x v01.0.0 release set/v0.1 xset/v0.2.0", "set", "", ""},
		{"v1.0.0 set/v0.1.0", "set", "", "/set v0.1.0"},
		{"v1.0.0 set/v0.1.0", "set/more", "v0.1.0", "/set v0.1.0"},
		{"v1.0.0 set/v0.1.0", "set/more", "v1.0.0", "- v1.0.0"},
		{"v1.0.0 set/v2.1.0", "set/v2/more", "", "/set/v2 v2.1.0"},
	} {
		r := &repository{root: lab, tags: strings.Fields(c.tags)}
		found, err := r.find(lab+"/"+c.pkg, c.version)
		mod, version, _ := strings.Cut(c.want, " ")
		if c.want == "" && err == nil || c.want != "" && (err != nil || found.Path != lab+strings.TrimPrefix(mod, "-") || found.Version.Version != version) {
			t.Errorf("%s %s in %s: %v, %v", c.pkg, c.version, c.tags, found, err)
		}
	}
}

// smaller keeps the time and memory of these tests small.
func smaller[T any](t *testing.T, limit *T, value T) {
	old := *limit
	*limit = value
	t.Cleanup(func() { *limit = old })
}

// TestHostile gets from repositories that git itself would not write. Each has
// to fail or to lose what is hostile, and nothing may change outside.
func TestHostile(t *testing.T) {
	isolate(t)
	good := []string{"100644 go.mod", "module " + lab + "\n", "100644 LICENSE", license}
	set := pack + "set\n"
	many := slices.Clone(good)
	for i := range 30 {
		many = append(many, fmt.Sprintf("100644 set/f%d.go", i), set)
	}
	for _, c := range []struct {
		name, want string
		files      []string // of git's own form: mode, name and content
	}{
		{"good", "", []string{"100644 set/set.go", set}},
		{"path above", "invalid path", []string{"100644 set/set.go", set, "100644 ../evil.go", set}},
		{"path above inside", "invalid path", []string{"100644 set/set.go", set, "100644 set/../../evil.go", set}},
		{"backslash", "malformed file path", []string{"100644 set/set.go", set, "100644 set/..\\evil.go", set}},
		{"git directory", "invalid path", []string{"100644 set/set.go", set, "100644 .git/hooks/post-checkout", "touch evil"}},
		{"device of Windows", "malformed file path", []string{"100644 set/set.go", set, "100644 set/con.go", set}},
		{"names that differ in case", "case-insensitive file name collision", []string{"100644 set/set.go", set, "100644 set/Set.go", set}},
		{"linked source", "no such package", []string{"120000 set/set.go", "../../../../etc/passwd"}},
		{"linked directory", "no such package", []string{"120000 set", "/etc"}},
		{"linked license", "", []string{"100644 set/set.go", set, "120000 set/NOTICE", "/etc/passwd"}},
		{"linked go.mod", "has no go.mod", []string{"120000 go.mod", "x", "100644 set/set.go", set}},
		{"submodule", "no such package", []string{"160000 set", ""}},
		{"large source", "larger than 1 KiB", []string{"100644 set/set.go", set + "//" + strings.Repeat("x", 1<<10)}},
		{"large license", "larger than 1 KiB", []string{"100644 set/set.go", set, "100644 set/COPYING", strings.Repeat("x", 1<<10+1)}},
		{"large in all", "more than 20 files or 0 MiB", []string{"100644 set/a.go", set + "//" + strings.Repeat("x", 900), "100644 set/b.go", set + "//" + strings.Repeat("x", 900), "100644 set/c.go", set + "//" + strings.Repeat("x", 900)}},
		{"large module", "more than 100 files or 0 MiB", []string{"100644 set/set.go", set, "100644 data.bin", strings.Repeat("\x00", 200<<10)}},
		{"many files", "more than 20 files", many[4:]},
		{"no package of TealGo", "has no //tealgo:package", []string{"100644 set/set.go", "package set\n"}},
		{"contract", "has no //tealgo:package", []string{"100644 set/set.go", "//tealgo:app\npackage set\n"}},
		{"mark in a string", "has no //tealgo:package", []string{"100644 set/set.go", "package set\n\n//tealgo:package\nconst a = 1\n"}},
		{"no Go", "illegal character", []string{"100644 set/set.go", "#!/bin/sh\n"}},
		{"not to be exported", "", []string{"100644 set/set.go", set, "100644 .gitattributes", "set/set.go export-ignore\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			smaller(t, &maxFile, 1<<10)
			smaller(t, &maxFiles, 20)
			smaller(t, &maxCopied, 2<<10)
			smaller(t, &maxListed, 100)
			smaller(t, &maxUnpacked, 100<<10)
			base := t.TempDir()
			from := filepath.Join(base, "lab")
			files := c.files
			if !slices.ContainsFunc(files, func(s string) bool { return strings.HasSuffix(s, " go.mod") }) {
				files = append(slices.Clone(good), files...)
			}
			raw(t, from, files)
			dir := filepath.Join(base, "shop")
			write(t, dir, "go.mod", "module example.com/shop\n")
			if runtime.GOOS == "windows" && c.want == "malformed file path" {
				c.want = "invalid path" // Git there refuses these names before us
			}
			if c.want != "" {
				refused(t, dir, c.want, "-from", lab+"="+from, lab+"/set")
			} else {
				must(t, dir, "added "+lab+"/set v0.1.0\n", "-from", lab+"="+from, lab+"/set")
				for name, text := range snapshot(t, dir) {
					if strings.Contains(name, "NOTICE") || strings.Contains(name, ".git/") || strings.HasPrefix(text, "L") {
						t.Errorf("%s was copied", name)
					}
				}
			}
			if entries, err := os.ReadDir(base); err != nil || len(entries) != 2 {
				t.Errorf("%v beside the module, %v", entries, err)
			}
		})
	}
	t.Run("the same directory again and again", func(t *testing.T) {
		from := filepath.Join(t.TempDir(), "lab")
		raw(t, from, good)
		blob := shell(t, from, "x", "hash-object", "-w", "--stdin")
		tree := shell(t, from, "100644 blob "+blob+"\tf\n", "mktree")
		for range 12 { // 10^12 files
			var list strings.Builder
			for i := range 10 {
				fmt.Fprintf(&list, "040000 tree %s\td%d\n", tree, i)
			}
			tree = shell(t, from, list.String(), "mktree")
		}
		shell(t, from, "", "tag", "-f", "v0.1.0", shell(t, from, "x", "commit-tree", tree))
		start := time.Now()
		refused(t, contract(t), "more than 50000 files", "-from", lab+"="+from, lab+"/set")
		if d := time.Since(start); d > time.Minute {
			t.Error("took", d)
		}
	})
	t.Run("large download", func(t *testing.T) {
		smaller(t, &maxDownload, 1<<10)
		refused(t, contract(t), "the download is larger than", "-from", lab+"="+laboratory(t), lab+"/set")
	})
	t.Run("many tags", func(t *testing.T) {
		smaller(t, &maxTags, 100)
		refused(t, contract(t), "too many tags", "-from", lab+"="+laboratory(t), lab+"/set")
	})
	t.Run("no end", func(t *testing.T) {
		smaller(t, &maxTime, time.Nanosecond)
		refused(t, contract(t), "stopped after 1ns", "-from", lab+"="+laboratory(t), lab+"/set")
	})
}

// TestArchive reads zip files that git never made, since they are checked on
// their own too.
func TestArchive(t *testing.T) {
	smaller(t, &maxFile, 1<<10)
	at := release{}
	at.Path, at.Version.Version = lab, "v0.1.0"
	top := lab + "@v0.1.0/"
	type file struct {
		name, text string
		mode       fs.FileMode
	}
	for _, c := range []struct {
		name, want string
		files      []file
	}{
		{"good", "", nil},
		{"path above", "malformed file path", []file{{top + "../evil.go", "x", 0o644}}},
		{"absolute path", "path does not have prefix", []file{{"/etc/evil.go", "x", 0o644}}},
		{"other module", "path does not have prefix", []file{{"github.com/other/lab@v0.1.0/set/a.go", "x", 0o644}}},
		{"drive", "malformed file path", []file{{top + "C:/evil.go", "x", 0o644}}},
		{"twice", "multiple entries", []file{{top + "set/set.go", "x", 0o644}}},
		{"other case", "case-insensitive", []file{{top + "set/SET.go", "x", 0o644}}},
		{"file and directory", "entry .* is both a file and a directory", []file{{top + "set/set.go/a.go", "x", 0o644}}},
		{"link", "set/link.go is not a regular file", []file{{top + "set/link.go", "/etc/passwd", 0o644 | fs.ModeSymlink}}},
		{"device", "set/link.go is not a regular file", []file{{top + "set/link.go", "", 0o644 | fs.ModeDevice}}},
		{"large", "larger than 1 KiB", []file{{top + "set/large.go", strings.Repeat("\x00", 1<<20), 0o644}}},
	} {
		name := filepath.Join(t.TempDir(), "module.zip")
		out, err := os.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(out)
		for _, f := range append([]file{{top + "go.mod", "module " + lab + "\n", 0o644}, {top + "set/set.go", pack + "set\n", 0o644}}, c.files...) {
			h := &zip.FileHeader{Name: f.name, Method: zip.Deflate}
			h.SetMode(f.mode)
			w, err := z.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			w.Write([]byte(f.text))
		}
		if err := errors.Join(z.Close(), out.Close()); err != nil {
			t.Fatal(err)
		}
		s, err := open(at, name)
		if err == nil {
			g := &getter{out: io.Discard}
			_, err = g.copy(s, lab+"/set")
			s.Close()
		}
		if c.want == "" && err != nil || c.want != "" && (err == nil || !regexp.MustCompile(c.want).MatchString(err.Error())) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// raw makes a repository from entries without the checks of git.
func raw(t *testing.T, dir string, files []string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	shell(t, dir, "", "init", "-q")
	type node struct {
		mode, id string
		sub      map[string]*node
	}
	root := &node{sub: map[string]*node{}}
	for i := 0; i < len(files); i += 2 {
		mode, name, _ := strings.Cut(files[i], " ")
		at := root
		part := strings.Split(name, "/")
		for _, p := range part[:len(part)-1] {
			if at.sub[p] == nil {
				at.sub[p] = &node{mode: "40000", sub: map[string]*node{}}
			}
			at = at.sub[p]
		}
		id := strings.Repeat("1", 40)
		if mode != "160000" {
			id = shell(t, dir, files[i+1], "hash-object", "-w", "--stdin")
		}
		at.sub[part[len(part)-1]] = &node{mode: mode, id: id}
	}
	var tree func(n *node) string
	tree = func(n *node) string {
		names := slices.SortedFunc(maps.Keys(n.sub), func(a, b string) int {
			end := func(s string) string {
				if n.sub[s].sub != nil {
					return s + "/"
				}
				return s
			}
			return strings.Compare(end(a), end(b))
		})
		var out bytes.Buffer
		for _, name := range names {
			if n.sub[name].sub != nil {
				n.sub[name].id = tree(n.sub[name])
			}
			var id []byte
			fmt.Sscanf(n.sub[name].id, "%x", &id)
			fmt.Fprintf(&out, "%s %s\x00%s", n.sub[name].mode, name, id)
		}
		return shell(t, dir, out.String(), "hash-object", "-t", "tree", "-w", "--literally", "--stdin")
	}
	shell(t, dir, "", "tag", "v0.1.0", shell(t, dir, "x", "commit-tree", tree(root)))
}

// TestWrite breaks each step of putting the new copies in place.
func TestWrite(t *testing.T) {
	isolate(t)
	from := laboratory(t)
	redirect(t, "https://github.com/some/lab", filepath.ToSlash(from))
	dir := contract(t)
	defer func() { rename = os.Rename }()
	for range 2 { // without and with older copies
		steps := 0
		for fail := 1; ; fail++ {
			steps = 0
			rename = func(a, b string) error {
				if steps++; steps == fail {
					return fs.ErrPermission
				}
				return os.Rename(a, b)
			}
			if fail > 4 {
				break
			}
			refused(t, dir, "permission denied", lab+"/set")
		}
		rename = os.Rename
		must(t, dir, map[bool]string{true: "added " + lab + "/tree v0.1.0\n"}[!exists(dir)], lab+"/tree@v0.1.0")
	}
	// If the way back is broken too, the old copies are still somewhere.
	steps := 0
	rename = func(a, b string) error {
		if steps++; steps > 1 {
			return fs.ErrPermission
		}
		return os.Rename(a, b)
	}
	_, err := try(dir, lab+"/set")
	if err == nil {
		t.Fatal("no error")
	}
	_, place, _ := strings.Cut(err.Error(), "the old copies are in ")
	if _, err := os.Stat(filepath.Join(place, "old-"+front.CopyDir, lab, "tree", "tree.go")); err != nil {
		t.Error(err)
	}
	// The next get finds them.
	rename = os.Rename
	must(t, dir, "note: a tealgo get was stopped before its end, and its changes are taken back\nadded "+lab+"/set v0.2.0\nchanged "+lab+"/tree v0.1.0 to v0.2.0\n", lab+"/set")
}

func exists(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, front.SumFile))
	return err == nil
}

// TestLinks refuses links in the tree of the contract, which could lead a file of
// a stranger to another place.
func TestLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a right there")
	}
	isolate(t)
	from, elsewhere := laboratory(t), t.TempDir()
	args := []string{"-from", lab + "=" + from, lab + "/set"}
	dir := contract(t)
	if err := os.Symlink(elsewhere, filepath.Join(dir, front.CopyDir)); err != nil {
		t.Fatal(err)
	}
	refused(t, dir, "is no directory", args...)
	dir = contract(t)
	if _, err := try(dir, args...); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, front.CopyDir, lab, "set", "set.go")
	if err := os.Rename(file, filepath.Join(elsewhere, "set.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(elsewhere, "set.go"), file); err != nil {
		t.Fatal(err)
	}
	refused(t, dir, "is not a regular file", args...)
	if _, err := build(t, dir); err == nil || !strings.Contains(err.Error(), "is not a regular file") {
		t.Error("built with a link:", err)
	}
}
