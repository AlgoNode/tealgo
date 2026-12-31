package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/AlgoNode/tealgo/compiler/front"
	"golang.org/x/mod/sumdb/dirhash"
)

// copiedModule has a contract and copies of three packages of two modules, one of
// them at the root of its module. It gives the digests too.
func copiedModule(more ...string) (*front.Module, []front.Copy) {
	m := module(append([]string{
		"_tealgo/x.dev/lab/LICENSE", "free", "_tealgo/x.dev/lab/set/set.go", lib + "set\nimport \"x.dev/lab/tree\"\nfunc Twice(x uint64) uint64 { return tree.Add(x, x) }",
		"_tealgo/x.dev/lab/set/README.md", "# set", "_tealgo/x.dev/lab/set/notes.txt", "not counted",
		"_tealgo/x.dev/lab/tree/NOTICE.txt", "somebody", "_tealgo/x.dev/lab/tree/tree.go", lib + "tree\nfunc Add(a, b uint64) uint64 { return a + b }",
		"_tealgo/x.dev/one/one.go", lib + "one\nconst One uint64 = 1",
	}, more...)...)
	list := []front.Copy{{Module: "x.dev/lab", Version: "v0.1.0", Digest: "h1:zip"}, {Module: "x.dev/one", Version: "v1.2.3", Digest: "h1:zip"}}
	for _, c := range []front.Copy{{Module: "x.dev/lab", Version: "v0.1.0", Package: "set"}, {Module: "x.dev/lab", Version: "v0.1.0", Package: "tree"}, {Module: "x.dev/one", Version: "v1.2.3", Package: "."}} {
		files, err := c.Files(m.Files)
		if err != nil {
			panic(err)
		}
		c.Digest = front.Digest(files)
		list = append(list, c)
	}
	record(m, list)
	return m, list
}

func record(m *front.Module, list []front.Copy) {
	text := ""
	for _, c := range list {
		text += c.String() + "\n"
	}
	m.Files.(fstest.MapFS)[front.SumFile] = &fstest.MapFile{Data: []byte(text)}
}

const uses = app + "import (\n\"x.dev/lab/set\"\n\"x.dev/one\"\n)"

// TestCopies builds with packages of other repositories by the paths that they
// have there. The programs are those of a copy by hand.
func TestCopies(t *testing.T) {
	m, list := copiedModule()
	src := []byte(uses + fmt.Sprintf(ending, "set.Twice(one.One)"))
	got, err := BuildWith("c.go", src, Options{Module: m})
	if err != nil {
		t.Fatal(err)
	}
	files := m.Files.(fstest.MapFS)
	mine := strings.NewReplacer("x.dev/", "example.com/m/")
	hand := module("lab/set/set.go", mine.Replace(string(files["_tealgo/x.dev/lab/set/set.go"].Data)), "lab/tree/tree.go", string(files["_tealgo/x.dev/lab/tree/tree.go"].Data), "one/one.go", string(files["_tealgo/x.dev/one/one.go"].Data))
	want, err := BuildWith("c.go", []byte(mine.Replace(string(src))), Options{Module: hand})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"approval.bin", "clear.bin"} {
		if !bytes.Equal(got.Files[name], want.Files[name]) {
			t.Errorf("other %s than with a copy by hand", name)
		}
	}
	// The manifest names version and digest, and nothing new for other packages.
	rows := func(a *Artifact) (rows []map[string]any) {
		var m struct{ Imports []map[string]any }
		if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
			t.Fatal(err)
		}
		return m.Imports
	}
	for i, r := range rows(got) {
		at := []int{2, 3, 4}[i]
		if r["package"] != list[at].Path() || r["module"] != list[at].Module || r["version"] != list[at].Version || r["digest"] != list[at].Digest || !strings.HasPrefix(r["name"].(string), "_tealgo/"+list[at].Path()+"/") {
			t.Errorf("row %d of the imports is %v", i, r)
		}
	}
	for _, r := range rows(want) {
		if names := slices.Sorted(maps.Keys(r)); !slices.Equal(names, []string{"name", "package", "sha256", "start"}) {
			t.Errorf("a package of the module has the row %v", r)
		}
	}
}

// TestDigest compares the digest with the one of golang.org/x/mod.
func TestDigest(t *testing.T) {
	for _, files := range []map[string][]byte{{}, {"b.go": []byte("b"), "a/b.go": nil, "a.go": []byte("a\n"), "LICENSE": {0xff}}} {
		want, err := dirhash.Hash1(slices.Collect(maps.Keys(files)), func(name string) (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(files[name])), nil
		})
		if got := front.Digest(files); err != nil || got != want {
			t.Errorf("%s, not %s, %v", got, want, err)
		}
	}
}

// TestChangedCopies refuses every copy that is not what its line says, before
// anything in it is read as a source.
func TestChangedCopies(t *testing.T) {
	const lab = "_tealgo/x.dev/lab/"
	call := fmt.Sprintf(ending, "set.Twice(one.One)")
	other := "are not those of v0.1.0 in tealgo.sum. Get them again with: tealgo get x.dev/lab/set@v0.1.0"
	for _, c := range []struct {
		name, want string
		change     func(files fstest.MapFS)
	}{
		{"source", other, func(f fstest.MapFS) { f[lab+"set/set.go"].Data = append(f[lab+"set/set.go"].Data, ' ') }},
		{"source that is no Go", other, func(f fstest.MapFS) { f[lab+"set/set.go"].Data = []byte("}") }},
		{"readme", other, func(f fstest.MapFS) { f[lab+"set/README.md"].Data = nil }},
		{"license", other, func(f fstest.MapFS) { f[lab+"LICENSE"].Data = []byte("mine") }},
		{"no license", other, func(f fstest.MapFS) { delete(f, lab+"LICENSE") }},
		{"no source", other, func(f fstest.MapFS) { delete(f, lab+"set/set.go") }},
		{"one more source", other, func(f fstest.MapFS) { f[lab+"set/more.go"] = &fstest.MapFile{Data: []byte(lib + "set")} }},
		{"nothing", "cannot read _tealgo/x.dev/lab/set: ", func(f fstest.MapFS) {
			for _, name := range []string{"set.go", "README.md", "notes.txt"} {
				delete(f, lab+"set/"+name)
			}
		}},
		{"package that it needs", "E_INPUT: cannot import x.dev/lab/tree: the files in _tealgo/x.dev/lab/tree are not", func(f fstest.MapFS) { f[lab+"tree/tree.go"].Data = append(f[lab+"tree/tree.go"].Data, ' ') }},
		{"license of that", "tealgo get x.dev/lab/tree@v0.1.0", func(f fstest.MapFS) { f[lab+"tree/NOTICE.txt"].Data = nil }},
		{"link", "is not a regular file", func(f fstest.MapFS) { f[lab+"set/set.go"].Mode = 1 << 27 }},
		{"name with a line", "is not a regular file", func(f fstest.MapFS) { f[lab+"set/a\n.go"] = &fstest.MapFile{} }},
		{"no line", "only packages below example.com/m/ can be imported, and those that tealgo get has copied", func(f fstest.MapFS) {
			f["tealgo.sum"].Data = bytes.Replace(f["tealgo.sum"].Data, []byte("/set h1"), []byte("/sets h1"), 1)
		}},
		{"no file with lines", "only packages below", func(f fstest.MapFS) { delete(f, "tealgo.sum") }},
		{"line of two words", "tealgo.sum:1 is not a line", func(f fstest.MapFS) { f["tealgo.sum"].Data = []byte("x.dev/lab v0.1.0") }},
		{"other kind of digest", "tealgo.sum:1 is not a line", func(f fstest.MapFS) { f["tealgo.sum"].Data = []byte("x.dev/lab v0.1.0/set h2:x") }},
		{"path above", "tealgo.sum:1 is not a line", func(f fstest.MapFS) { f["tealgo.sum"].Data = []byte("x.dev/lab v0.1.0/../set h1:x") }},
		{"module above", "tealgo.sum:1 is not a line", func(f fstest.MapFS) { f["tealgo.sum"].Data = []byte("../lab v0.1.0/set h1:x") }},
		{"two lines for one path", "tealgo.sum:7 is not a line", func(f fstest.MapFS) {
			f["tealgo.sum"].Data = append(f["tealgo.sum"].Data, "\nx.dev v0.1.0/lab/set h1:x"...)
		}},
		{"no line of the module", "tealgo.sum has no line for x.dev/lab v0.1.0, which x.dev/lab/set needs", func(f fstest.MapFS) {
			f["tealgo.sum"].Data = bytes.Replace(f["tealgo.sum"].Data, []byte("x.dev/lab v0.1.0 h1:zip\n"), nil, 1)
		}},
		{"version of nobody", "tealgo.sum has no line for x.dev/lab v9.9.9", func(f fstest.MapFS) {
			f["tealgo.sum"].Data = bytes.Replace(f["tealgo.sum"].Data, []byte("v0.1.0/set"), []byte("v9.9.9/set"), 1)
		}},
		{"no version", `tealgo.sum:1 is not a line that tealgo get writes: "latest" is no version`, func(f fstest.MapFS) {
			f["tealgo.sum"].Data = bytes.ReplaceAll(f["tealgo.sum"].Data, []byte("v0.1.0"), []byte("latest"))
		}},
		{"name like the library", "tealgo.sum:7 is not a line that tealgo get writes: tealgo has no name of a host", func(f fstest.MapFS) {
			f["tealgo.sum"].Data = append(f["tealgo.sum"].Data, "\ntealgo v1.0.0 h1:x\ntealgo v1.0.0/access/v2 h1:x"...)
		}},
		{"name like Go", "tealgo.sum:7 is not a line that tealgo get writes: fmt has no name of a host", func(f fstest.MapFS) {
			f["tealgo.sum"].Data = append(f["tealgo.sum"].Data, "\nfmt v1.0.0/. h1:x\nfmt v1.0.0 h1:x"...)
		}},
		{"own module", "tealgo.sum:7 is not a line that tealgo get writes: example.com/m/lab belongs to this module", func(f fstest.MapFS) {
			f["tealgo.sum"].Data = append(f["tealgo.sum"].Data, "\nexample.com v1.0.0/m/lab h1:x\nexample.com v1.0.0 h1:x"...)
		}},
	} {
		m, _ := copiedModule()
		c.change(m.Files.(fstest.MapFS))
		_, err := BuildWith("c.go", []byte(uses+call), Options{Module: m})
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "E_INPUT") {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	// What is no part of a copy does not count, nor a copy that nothing uses.
	m, _ := copiedModule()
	files := m.Files.(fstest.MapFS)
	files[lab+"set/notes.txt"].Data, files["_tealgo/x.dev/one/one.go"].Data = nil, nil
	if _, err := BuildWith("c.go", []byte(app+"import \"x.dev/lab/set\""+fmt.Sprintf(ending, "set.Twice(1)")), Options{Module: m}); err != nil {
		t.Error(err)
	}
}

// overtaken is a tree that a tealgo get replaces after SumFile was read once.
type overtaken struct {
	fs.FS
	next  fs.FS
	reads int
}

func (r *overtaken) Open(name string) (fs.File, error) {
	if r.reads > 0 {
		return r.next.Open(name)
	}
	if name == front.SumFile {
		r.reads++
	}
	return r.FS.Open(name)
}

// TestCopiesOfOneTime builds while a tealgo get changes all copies. No build has
// some of the old and some of the new ones, also not in a program that it embeds.
func TestCopiesOfOneTime(t *testing.T) {
	inside := app + "import \"x.dev/lab/set\"" + fmt.Sprintf(ending, "set.Twice(1)")
	for name, src := range map[string]string{
		"imports": uses + fmt.Sprintf(ending, "set.Twice(one.One)"),
		"embeds":  app + "import \"x.dev/one\"\nvar child = Program(\"child.go\")" + fmt.Sprintf(ending, "one.One + Len(child.Approval())"),
	} {
		old, _ := copiedModule("child.go", inside)
		// The next versions differ in the name alone, so that only the lines tell.
		next, list := copiedModule("child.go", inside)
		for i := range list {
			list[i].Version = "v2.0.0"
		}
		record(next, list)
		tree := &overtaken{FS: old.Files, next: next.Files}
		m := &front.Module{Path: old.Path, Files: tree, File: "c.go"}
		for build, want := range []string{"v0.1.0 v1.2.3", "v2.0.0"} { // the next build has the new ones
			a, err := BuildWith("c.go", []byte(src), Options{Module: m})
			if err != nil {
				t.Fatal(name, err)
			}
			got := map[string]bool{}
			apps := []*front.App{a.App}
			for _, c := range a.App.Programs {
				apps = append(apps, c.App)
			}
			for _, app := range apps {
				for _, s := range app.Sources {
					if s.Copy != nil {
						got[s.Copy.Version] = true
					}
				}
			}
			if versions := strings.Join(slices.Sorted(maps.Keys(got)), " "); versions != want {
				t.Errorf("%s, build %d: the copies are of %s, not %s", name, build, versions, want)
			}
		}
		if tree.reads != 1 {
			t.Errorf("%s: read %d times", name, tree.reads)
		}
	}
}

// TestCopyPlaces keeps the packages of the module itself first, and refuses a
// program in a copy, whose path would mean another tree.
func TestCopyPlaces(t *testing.T) {
	m, list := copiedModule("set/set.go", lib+"set\nconst Mine uint64 = 7", "_tealgo/example.com/m/set/set.go", lib+"set\nconst Mine uint64 = 8", "vault.go", app+fmt.Sprintf(ending, "1"),
		"_tealgo/x.dev/maker/maker.go", lib+"maker\nvar child = Program(\"vault.go\")\nfunc Size() uint64 { return Len(child.Approval()) }")
	maker := front.Copy{Module: "x.dev/maker", Version: "v1.0.0", Package: "."}
	files, err := maker.Files(m.Files)
	if err != nil {
		t.Fatal(err)
	}
	maker.Digest = front.Digest(files)
	record(m, append(list, maker, front.Copy{Module: "x.dev/maker", Version: "v1.0.0", Digest: "h1:zip"}))
	a, err := BuildWith("c.go", []byte(app+"import \"example.com/m/set\""+fmt.Sprintf(ending, "set.Mine")), Options{Module: m})
	if err != nil || a.App.Sources[1].Name != "set/set.go" {
		t.Error("the package of the module is not the first one:", err)
	}
	_, err = BuildWith("c.go", []byte(app+"import \"x.dev/maker\""+fmt.Sprintf(ending, "maker.Size()")), Options{Module: m})
	if err == nil || !strings.Contains(err.Error(), "_tealgo/x.dev/maker/maker.go:3:21: E_INPUT: a package of another repository cannot embed a program") {
		t.Error(err)
	}
}
