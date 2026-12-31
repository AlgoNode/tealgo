package tealtest

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
)

// TestPublicNetwork gives the private network the place of each public one.
func TestPublicNetwork(t *testing.T) {
	const file = "testdata/shares.go"
	node := Start(t)
	ann := node.Account(t, 10_000_000)
	sp := node.suggested(t)
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	usual := BuildPrivate(t, file, compiler.Options{}, "share")
	for network, hash := range public {
		public[network] = base64.StdEncoding.EncodeToString(sp.GenesisHash)
		c := BuildPrivate(t, file, compiler.Options{}, "share")
		for _, c := range []*Contract{c, usual} {
			if _, err := node.Create(c, ann, "create"); err == nil || !strings.Contains(err.Error(), "not for "+network) {
				t.Errorf("created on %s: %v", network, err)
			}
		}
		if _, err := node.Prepare(Build(t, file, nil), ann, State{}); err == nil || !strings.Contains(err.Error(), "not for "+network) {
			t.Errorf("prepared on %s: %v", network, err)
		}
		// The bytes of the program, sent past the checks of this package.
		text, err := withEntries(file, source, 0, []string{"share"})
		if err != nil {
			t.Fatal(err)
		}
		app, err := node.Create(build(t, file, text, compiler.Options{}), ann, "create")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := app.Call(ann, "private_share", 1_000, 25); err == nil || !strings.Contains(err.Error(), "this program is for tests, not for "+network) {
			t.Errorf("the private function answers on %s: %v", network, err)
		}
		if _, err := app.Call(ann, "label", []byte("x")); err != nil {
			t.Error("the other methods must work:", err)
		}
		public[network] = hash
	}
	app, err := node.Create(usual, ann, "create")
	if err != nil {
		t.Fatal(err)
	}
	if part, err := app.Call(ann, "private_share", 1_000, 25); err != nil || part != uint64(25) {
		t.Error(part, err)
	}
}
