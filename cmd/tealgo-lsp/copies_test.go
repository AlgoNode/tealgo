package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/owenrumney/go-lsp/lsp"
)

// TestCopiesOfOthers leads from a contract into a package that tealgo get has
// copied, and from a mistake in it to its import.
func TestCopiesOfOthers(t *testing.T) {
	const contract, file = "contracts/shop.go", "_tealgo/x.dev/lab/sum/sum.go"
	e := startShop(t)
	library := "//tealgo:package\npackage sum\n\nfunc Of(a, b uint64) uint64 { return a + b }\n"
	copied := func(text string) {
		t.Helper()
		name := filepath.Join(e.dir, file)
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		c := front.Copy{Module: "x.dev/lab", Version: "v0.1.0", Package: "sum"}
		files, err := c.Files(compiler.ModuleOf(filepath.Join(e.dir, contract)).Files)
		if err != nil {
			t.Fatal(err)
		}
		c.Digest = front.Digest(files)
		if err := os.WriteFile(filepath.Join(e.dir, front.SumFile), []byte(c.String()+"\nx.dev/lab v0.1.0 h1:zip\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	copied(library)
	text := strings.NewReplacer("import own", "import \"x.dev/lab/sum\"\nimport own", "prices.Of(n)", "prices.Of(sum.Of(n, 1))").Replace(shop[contract])
	e.edit(contract, text)
	e.edit(file, library)
	for _, name := range []string{contract, file} {
		if list := e.check(name); len(list) != 0 {
			t.Errorf("%s: %+v", name, list)
		}
	}
	to, err := e.Definition(t.Context(), &lsp.DefinitionParams{TextDocumentPositionParams: lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: e.uri(contract)}, Position: at(t, text, "sum.Of", 4)}})
	if err != nil || len(to) != 1 || to[0].URI != e.uri(file) || to[0].Range.Start != at(t, library, "Of(a", 0) {
		t.Errorf("%+v %v", to, err)
	}
	// An open copy that somebody changes is no longer the copy.
	e.edit(file, library+"\n")
	if list := e.check(contract); len(list) != 1 || list[0].Range.Start != at(t, text, `"x.dev/lab/sum"`, 0) || !strings.Contains(list[0].Message, "tealgo get x.dev/lab/sum@v0.1.0") {
		t.Errorf("%+v", list)
	}
	broken := strings.Replace(library, "a + b", "a + true", 1)
	copied(broken)
	e.edit(file, broken)
	if list := e.check(contract); len(list) != 1 || list[0].Range.Start != at(t, text, `"x.dev/lab/sum"`, 0) || !strings.HasPrefix(list[0].Message, file+":4:") {
		t.Errorf("%+v", list)
	}
}
