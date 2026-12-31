package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	_ "github.com/AlgoNode/tealgo/internal/nofallback"
)

func TestCatalogue(t *testing.T) {
	dir := t.TempDir()
	const (
		shop   = `{"name":"Shop","methods":[{"name":"quote","args":[{"name":"item","type":"uint64"}],"returns":{"type":"uint64"}},{"name":"a.b","args":[],"returns":{"type":"void"}}]}`
		supply = `{"name":"Shop","methods":[{"name":"arc62_get_circulating_supply","args":[{"name":"asset","type":"uint64"}],"returns":{"type":"uint64"}}]}`
	)
	for name, text := range map[string]string{
		"src/ann/one two/arc56/Shop_1.arc56.json": shop,
		"src/ann/one two/arc56/Shop_2.arc56.json": supply,
		"src/bob/copy/Shop.arc56.json":            shop,
		"src/bob/copy/Spaces.arc56.json":          " " + shop,
		"src/bob/.../Shop.arc56.json":             strings.Replace(shop, "quote", "price", 1),
		"src/bob/none/Empty.arc56.json":           `{"name":"tab\there","methods":[]}`,
		"src/bob/none/other.json":                 shop,
	} {
		name = filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "src", "ann"), filepath.Join(dir, "src", "link")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	var notes strings.Builder
	if err := Catalogue(filepath.Join(dir, "src"), out, &notes); err != nil {
		t.Fatal(err)
	}
	if want := "3 interfaces with 3 methods from 5 distinct files, 2 methods left out, 1 files skipped\n"; notes.String() != want {
		t.Errorf("got %q", &notes)
	}
	const index = "directory\tcontract\tstandards\tmethods\tleft out\tfiles\tsignatures\tplaces\n" +
		"ann/one-two/shop\tShop\t\t1\t1\t3\tquote(uint64)uint64\tann/one two/arc56/Shop_1.arc56.json bob/copy/Shop.arc56.json bob/copy/Spaces.arc56.json\n" +
		"ann/one-two/shop2\tShop\tarc62\t1\t0\t1\tarc62_get_circulating_supply(uint64)uint64\tann/one two/arc56/Shop_2.arc56.json\n" +
		"bob/-/shop\tShop\t\t1\t1\t1\tprice(uint64)uint64\tbob/.../Shop.arc56.json\n"
	for name, want := range map[string]string{indexFile: index, skippedFile: "reason\tplaces\nthe file lists no methods\tbob/none/Empty.arc56.json\n"} {
		if got, err := os.ReadFile(filepath.Join(out, name)); err != nil || string(got) != want {
			t.Errorf("%s: %v\n%s", name, err, got)
		}
	}
	// The packages can be imported from where they are.
	contract := filepath.Join(out, "c.go")
	text := "//tealgo:app\npackage c\n\nimport supply \"example.com/x/ann/one-two/shop2\"\n\n//tealgo:method\nfunc F(id uint64) uint64 { return supply.Shop{ApplicationID: id, Fee: 0}.Arc62_get_circulating_supply(1) }\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	if err := os.WriteFile(filepath.Join(out, "go.mod"), []byte("module example.com/x\n\ngo 1.24\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := compiler.BuildWith(contract, []byte(text), compiler.Options{Module: compiler.ModuleOf(contract)}); err != nil {
		t.Error(err)
	}
	for want, args := range map[string][2]string{"exists already": {"src", "out"}, "has no *.arc56.json files": {"src/bob/none2", "new"}} {
		if args[0] != "src" {
			if err := os.Mkdir(filepath.Join(dir, args[0]), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := Catalogue(filepath.Join(dir, args[0]), filepath.Join(dir, args[1]), &notes); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}
