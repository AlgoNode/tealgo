package tealtest_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
)

const shares = "testdata/shares.go"

func TestPrivate(t *testing.T) {
	node := tealtest.Start(t)
	ann := node.Account(t, 10_000_000)
	source := must[[]byte](t)(os.ReadFile(shares))
	for _, options := range []compiler.Options{{}, {Plain: true}, {AVM: 13}} {
		t.Run(fmt.Sprintf("AVM %d plain %v", options.AVM, options.Plain), func(t *testing.T) {
			c := tealtest.BuildPrivate(t, shares, options, "share", "split", "wide", "count", "Row.take", "Rate.of")
			app := must[*tealtest.App](t)(node.Create(c, ann, "create"))
			nine := bytes.Repeat([]byte{255}, 9)
			for _, x := range []struct {
				function string
				args     []any
				want     any
				line     string // of a refusal
				message  string
			}{
				{"share", []any{1_000, 25}, uint64(25), "", ""},
				{"share", []any{1, 25}, uint64(1), "", ""},
				{"share", []any{1_000, 1_001}, nil, "Assert(thousandths <= scale", "more than the whole"},
				{"split", []any{7, []byte("x")}, []any{uint64(3), true}, "", ""},
				{"wide", []any{nine, 7}, append([]byte{6}, append(bytes.Repeat([]byte{255}, 8), 249)...), "", ""},
				{"Row_take", []any{[]any{5, true, "a"}, 2}, []any{[]any{uint64(3), true, "a"}, uint64(3)}, "", ""},
				{"Row_take", []any{[]any{5, true, "a"}, 7}, nil, "r.Amount -= amount", ""},
				{"Rate_of", []any{500, 7}, uint64(3), "", ""},
			} {
				for how, call := range map[string]func() (any, error){
					"Try":  func() (any, error) { return app.Try(ann, 1, "private_"+x.function, x.args...) },
					"Call": func() (any, error) { return app.Call(ann, "private_"+x.function, x.args...) },
				} {
					got, err := call()
					if b, ok := got.([]any); ok && x.function == "wide" { // the SDK gives byte[] as a list
						got = []byte{}
						for _, v := range b {
							got = append(got.([]byte), v.(byte))
						}
					}
					if x.line == "" {
						if err != nil || !reflect.DeepEqual(got, x.want) {
							t.Errorf("%s %s%v is %v, not %v: %v", how, x.function, x.args, got, x.want, err)
						}
						continue
					}
					var f *tealtest.Failure
					if !errors.As(err, &f) || f.File != shares || f.Message != x.message {
						t.Fatalf("%s %s%v: %v", how, x.function, x.args, err)
					}
					if lines := strings.Split(string(source), "\n"); !strings.Contains(lines[f.Line-1], x.line) {
						t.Errorf("%s %s%v fails in line %d, not at %q", how, x.function, x.args, f.Line, x.line)
					}
				}
			}
			// A function that writes: Try leaves nothing, Call does.
			for want, call := range []func() (any, error){
				func() (any, error) { return app.Try(ann, 1, "private_count") },
				func() (any, error) { return app.Call(ann, "private_count") },
			} {
				if _, err := call(); err != nil || app.Global(t, "total") != uint64(want) {
					t.Error("total is", app.Global(t, "total"), "not", want, err)
				}
			}
			// The function works on a prepared state too.
			ready := must[*tealtest.App](t)(node.Prepare(c, ann, tealtest.State{Values: tealtest.Values{"total": 41}}))
			if _, err := ready.Call(ann, "private_count"); err != nil || ready.Global(t, "total") != uint64(42) {
				t.Error(ready.Global(t, "total"), err)
			}
		})
	}
	if now := must[[]byte](t)(os.ReadFile(shares)); !bytes.Equal(now, source) {
		t.Error("the source has changed")
	}
}

// TestPlantedFault changes a private function so that no method shows it: the
// only caller always asks for 25 thousandths.
func TestPlantedFault(t *testing.T) {
	node := tealtest.Start(t)
	ann := node.Account(t, 10_000_000)
	source := string(must[[]byte](t)(os.ReadFile(shares)))
	for _, x := range []struct {
		name, from, to string
		found          bool
	}{
		{"right", "", "", false},
		{"check", "thousandths <= scale", "thousandths <= scale+1", true},
		{"number", "return max(1, MulDiv(amount, thousandths, scale))", "return max(1, MulDiv(amount, thousandths, scale+thousandths/500))", true},
	} {
		text := strings.Replace(source, x.from, x.to, 1)
		if (text == source) != (x.from == "") {
			t.Fatal("nothing to change in", x.name)
		}
		file := filepath.Join(t.TempDir(), "shares.go")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		app := must[*tealtest.App](t)(node.Prepare(tealtest.BuildPrivate(t, file, compiler.Options{}, "share"), ann, tealtest.State{Values: tealtest.Values{"total": 0}, Balance: 1_000_000}))
		if part, err := app.Do(ann, 1, "deposit", 1_000, ""); err != nil || part != uint64(25) {
			t.Error(x.name, "shows in deposit:", part, err)
		}
		half, err := app.Try(ann, 1, "private_share", 1_000, 500)
		_, over := app.Try(ann, 1, "private_share", 1_000, 1_001)
		if found := err != nil || half != uint64(500) || over == nil; found != x.found {
			t.Errorf("%s: found is %v: %v, %v, %v", x.name, found, half, err, over)
		}
	}
}

func TestPrivateRefuses(t *testing.T) {
	router := filepath.Join(t.TempDir(), "router.go")
	if err := os.WriteFile(router, []byte("//tealgo:app\npackage router\n\n//tealgo:router\nfunc Route() bool { return half(4) == 2 }\n\nfunc half(a uint64) uint64 { return a / 2 }\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, x := range [][3]string{
		{shares, "shar", `has no private function "shar", only share, split, wide, count, Row.take, Rate.of, larger, unused`},
		{shares, "Deposit", `has no private function "Deposit"`},
		{shares, "larger", "larger has type parameters"},
		{router, "half", "decides itself which calls it takes"},
	} {
		if text := stopped(t, func(t testing.TB) { tealtest.BuildPrivate(t, x[0], compiler.Options{}, x[1]) }); !strings.Contains(text, x[2]) {
			t.Errorf("%s: %s\nwant %s", x[1], text, x[2])
		}
	}
}

// TestPrivatePages builds a contract that fills the pages of its directive.
func TestPrivatePages(t *testing.T) {
	const file = "../m1/testdata/conformance.go"
	if c := tealtest.Build(t, file, nil); c.App.Extra != 0 || c.Size["approval"] > 2048 {
		t.Fatal("choose another contract, this one has room:", c.Size, c.App.Extra)
	}
	options := compiler.Options{Plain: true}
	c := tealtest.BuildPrivate(t, file, options, "flag")
	if c.App.Extra != 1 {
		t.Error("extra is", c.App.Extra, "for", c.Size)
	}
	node := tealtest.Start(t)
	if _, err := node.Prepare(c, node.Faucet, tealtest.State{}); err != nil {
		t.Error(err)
	}
}

// TestTry asks for more than the ledger allows, and leaves nothing behind.
func TestTry(t *testing.T) {
	file := filepath.Join(t.TempDir(), "dear.go")
	if err := os.WriteFile(file, []byte(`//tealgo:app
package dear

var last = Box[uint64]("last")

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Chain(n uint64) bytes {
	b := Itob(n)
	for i := uint64(0); i < n; i++ {
		b = Hash(sha512_256, b)
	}
	last = n
	return b
}

//tealgo:clear
func Clear() bool { return true }
`), 0o600); err != nil {
		t.Fatal(err)
	}
	node := tealtest.Start(t)
	ann := node.Account(t, 10_000_000)
	app := must[*tealtest.App](t)(node.Prepare(tealtest.Build(t, file, nil), ann, tealtest.State{Balance: 1_000_000}))
	before := node.Round(t)
	if _, err := app.Try(ann, 1, "chain", 500); err != nil {
		t.Error(err)
	}
	if _, err := app.Try(ann, 1, "chain", 500_000); err == nil || !strings.Contains(err.Error(), "budget exceeded") {
		t.Error(err)
	}
	if now := node.Round(t); now != before {
		t.Errorf("round %d after %d", now, before)
	}
	if boxes := len(ledgerOf(t, app).Boxes); boxes != 0 {
		t.Error("Try left a box")
	}
	if _, err := app.Call(ann, "chain", 500); err == nil || !strings.Contains(err.Error(), "budget exceeded") {
		t.Error("a real call has the budget of one call:", err)
	}
}
