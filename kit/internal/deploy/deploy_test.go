package deploy

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/kit/internal/deploy/deploytest"
	"github.com/AlgoNode/tealgo/kit/internal/keys"
	"github.com/AlgoNode/tealgo/kit/internal/network"
	"github.com/AlgoNode/tealgo/tealtest"
)

func app(id uint64, name, program string, global, local, pages uint64) App {
	return App{ID: id, Name: name, Params: models.ApplicationParams{
		ApprovalProgram: []byte(program), ClearStateProgram: []byte("c"), ExtraProgramPages: pages,
		GlobalStateSchema: models.ApplicationStateSchema{NumUint: global}, LocalStateSchema: models.ApplicationStateSchema{NumByteSlice: local},
	}}
}

// TestDecide has every row of the table in docs/TEALGOKIT.md that needs no
// network, with each answer.
func TestDecide(t *testing.T) {
	b := &Build{Name: "x", Approval: []byte("new"), Clear: []byte("c"), Global: types.StateSchema{NumUint: 2}, Local: types.StateSchema{NumByteSlice: 1}, Pages: 1}
	same := app(5, "x", "new", 2, 1, 1)
	old, small, local := app(6, "x", "old", 3, 1, 3), app(7, "x", "old", 1, 1, 1), app(8, "x", "new", 2, 0, 1)
	pages, clear := app(9, "x", "old", 2, 1, 0), app(10, "x", "new", 2, 1, 1)
	clear.Params.ClearStateProgram = []byte("d")
	other, nameless := app(11, "y", "new", 2, 1, 1), app(12, "", "new", 2, 1, 1)
	const stops = "stop"
	for i, c := range []struct {
		apps           []App
		update, schema string
		id             uint64
		do             string
		target         uint64
		says           string
	}{
		{nil, "", "", 0, Create, 0, "no application of this name"},
		{[]App{other}, Replace, Replace, 0, Create, 0, "no application of this name"},
		{[]App{nameless}, Replace, Replace, 0, Create, 0, "application 12 has the same programs"},
		{[]App{same}, Replace, Replace, 0, Nothing, 5, "same"},
		{[]App{old, same}, Replace, Replace, 0, Nothing, 5, "same"},
		{[]App{old}, "", Update, 0, stops, 6, "--on-update"},
		{[]App{old}, Fail, Update, 0, stops, 6, "--on-update"},
		{[]App{old}, Update, "", 0, Update, 6, "differ"},
		{[]App{old}, Append, "", 0, Append, 6, "differ"},
		{[]App{old}, Replace, "", 0, Replace, 6, "differ"},
		{[]App{clear}, "", "", 0, stops, 10, "--on-update"},
		{[]App{small}, Update, "", 0, stops, 7, "global numbers: 2 instead of 1 (application 7). Choose with --on-schema-break: update"},
		{[]App{small}, "", Update, 0, Update, 7, "global numbers"},
		{[]App{small}, "", Append, 0, Append, 7, "global numbers"},
		{[]App{pages}, Update, "", 0, stops, 9, "extra program pages: 1 instead of 0"},
		{[]App{pages}, "", Update, 0, Update, 9, "pages"},
		{[]App{local}, Update, "", 0, stops, 8, "local byte values: 1 instead of 0"},
		{[]App{local}, Update, Update, 0, stops, 8, "never changes the sizes of local state"},
		{[]App{local}, "", Replace, 0, Replace, 8, "local"},
		{[]App{same, old}, Update, "", 0, stops, 6, "2 applications named x (5, 6), so name the one to update with --app-id"},
		{[]App{same, old}, Replace, "", 0, stops, 6, "(5, 6)"},
		{[]App{same, old}, Append, "", 0, Append, 6, "differ"},
		{[]App{same, old}, Update, "", 6, Update, 6, "differ"},
		{[]App{old, same}, Replace, "", 6, Replace, 6, "differ"},
		{[]App{old, same}, "", "", 6, stops, 6, "--on-update"},
		{[]App{old, other}, Update, "", 11, stops, 0, `was deployed as "y" and not as "x"`},
		{[]App{old}, Update, "", 99, stops, 0, "did not create the application 99"},
	} {
		p, err := decide(Order{Build: b, OnUpdate: c.update, OnSchemaBreak: c.schema, App: c.id}, c.apps)
		do, target, says := stops, uint64(0), fmt.Sprint(err)
		if p != nil {
			if err == nil {
				do, says = p.Do, p.Why+strings.Join(p.Hints, " ")
			}
			if p.Target != nil {
				target = p.Target.ID
			}
		}
		var s *Stop
		if do != c.do || target != c.target || !strings.Contains(says, c.says) || err != nil && !errors.As(err, &s) {
			t.Errorf("%d: %s %d %q, want %s %d %q", i, do, target, says, c.do, c.target, c.says)
		}
	}
}

func TestEncode(t *testing.T) {
	for _, c := range []struct {
		signature string
		values    []any
		want      string
	}{
		{"a()void", nil, ""},
		{"a(uint64,bool,string)void", []any{int64(258), true, "hé"}, "0000000000000102 80 000368c3a9"},
		{"a((uint8,uint16),uint64[])void", []any{[]any{int64(1), int64(2)}, []any{int64(3)}}, "010002 00010000000000000003"},
		{"a(address)void", []any{types.ZeroAddress.String()}, strings.Repeat("00", 32)},
		{"a(" + strings.Repeat("uint8,", 15) + "uint8)void", []any{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, "01 02 03 04 05 06 07 08 09 0a 0b 0c 0d 0e 0f10"},
		{"a(uint8)void", []any{int64(256)}, "error"},
		{"a(uint64)void", []any{int64(-1)}, "error"},
		{"a(uint64)void", []any{"1"}, "error"},
		{"a(pay)void", []any{int64(1)}, "error"},
		{"a(account)void", []any{int64(1)}, "error"},
		{"a(uint64)void", nil, "error"},
	} {
		args, err := encode(c.signature, c.values)
		var got []string
		for i, arg := range args {
			if i > 0 {
				got = append(got, hex.EncodeToString(arg))
			}
		}
		if text := strings.Join(got, " "); err != nil && c.want != "error" || err == nil && (text != c.want || len(args[0]) != 4) {
			t.Errorf("%s %v: %q %v, want %q", c.signature, c.values, text, err, c.want)
		}
	}
}

func TestConstants(t *testing.T) {
	program := func(source string, templates map[string]string) []byte {
		a, err := compiler.BuildWith("x.go", []byte("//tealgo:app\npackage x\n\n"+source+"\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"), compiler.Options{AVM: 13, Templates: templates})
		if err != nil {
			t.Fatal(err)
		}
		return a.Files["approval.bin"]
	}
	const fee = "const fee = Template[uint64](\"FEE\")\n\n//tealgo:bare create NoOp\nfunc Create() {}\n\n//tealgo:readonly\nfunc Total(n uint64) uint64 { if n > 3 { return fee }; return n }"
	one := program(fee, map[string]string{"FEE": "7"})
	// The larger value moves the labels.
	if !constants(one, program(fee, map[string]string{"FEE": "70000000"})) {
		t.Error("another value is not seen as one")
	}
	if constants(one, one) || constants(one, program(strings.Replace(fee, "n > 3", "n < 3", 1), map[string]string{"FEE": "7"})) || constants(one, nil) || constants([]byte{1, 2}, []byte{1, 3}) {
		t.Error("another program is seen as another value")
	}
}

func TestAlgos(t *testing.T) {
	for n, want := range map[uint64]string{0: "0 ALGO", 1: "0.000001 ALGO", 1_000_000: "1 ALGO", 10_500_000: "10.5 ALGO"} {
		if got := Algos(n); got != want {
			t.Error(got, want)
		}
	}
}

// TestLease sends two creations that were planned at the same time, as two
// machines do. The ledger must take only one.
func TestLease(t *testing.T) {
	program := os.Getenv("TEALGO_ALGOD")
	if program == "" {
		program = "algod"
	}
	if _, err := exec.LookPath(program); err != nil {
		t.Skip("NOT RUN: there is no node, see docs/CLIENTS.md")
	}
	node := tealtest.StartAVM(t, 13)
	owner := node.Account(t, 10_000_000)
	key, err := keys.FromPrivate(owner.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	index := deploytest.StartIndexer(t, node.Algod)
	net, err := network.Open(ctx, "", func(name string) string {
		return map[string]string{"ALGOD_SERVER": node.URL, "ALGOD_TOKEN": node.Token, "INDEXER_SERVER": index.URL}[name]
	})
	if err != nil {
		t.Fatal(err)
	}
	d := &Deployer{Net: net, Sender: owner.Address, Key: key}
	if err := d.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	build := func(name string, value int) *Build {
		a, err := compiler.BuildWith(name+".go", fmt.Appendf(nil, "//tealgo:app\npackage %s\n\n//tealgo:bare create NoOp\nfunc Create() {}\n\n//tealgo:readonly\nfunc Total() uint64 { return %d }\n\n//tealgo:clear\nfunc Clear() bool { return true }\n", name, value), compiler.Options{AVM: 13})
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		for file, text := range a.Files {
			if err := os.WriteFile(filepath.Join(dir, file), text, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		b, err := Read(dir)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	send := func(p *Plan) error {
		_, signed, err := key.Sign(p.txns[0])
		if err != nil {
			t.Fatal(err)
		}
		_, err = node.Algod.SendRawTransaction(signed).Do(ctx)
		return err
	}
	var plans []*Plan
	for _, b := range []*Build{build("one", 1), build("one", 2), build("two", 1)} {
		p, err := d.Plan(ctx, Order{Build: b}, nil)
		if err != nil {
			t.Fatal(err)
		}
		plans = append(plans, p)
	}
	if err := send(plans[0]); err != nil {
		t.Fatal(err)
	}
	if err := send(plans[1]); err == nil || !strings.Contains(err.Error(), "overlapping lease") {
		t.Error("the ledger took a second application of the name:", err)
	}
	// Who plans now with what was there before must not take the refusal for that
	// of a deleted application.
	if _, err := d.Plan(ctx, Order{Build: build("one", 2)}, nil); err == nil || !strings.Contains(err.Error(), "another deployment of one has just made it") {
		t.Error(err)
	}
	if err := send(plans[2]); err != nil {
		t.Error("another name is refused:", err)
	}
	if account, _ := node.Algod.AccountInformation(owner.Address.String()).Do(ctx); len(account.CreatedApps) != 2 {
		t.Error(len(account.CreatedApps), "applications")
	}
}

// TestRead refuses a build whose files are not those of its manifest.
func TestRead(t *testing.T) {
	files := func(change string) error {
		a, err := compiler.BuildWith("one.go", []byte("//tealgo:app\npackage one\n\n//tealgo:bare create NoOp\nfunc Create() {}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"), compiler.Options{AVM: 13})
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		for file, text := range a.Files {
			if file == change {
				text = append(text[:len(text):len(text)], ' ')
			}
			if err := os.WriteFile(filepath.Join(dir, file), text, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		_, err = Read(dir)
		return err
	}
	if err := files(""); err != nil {
		t.Error(err)
	}
	for _, file := range []string{"approval.bin", "clear.bin", "contract.arc56.json"} {
		if err := files(file); err == nil || !strings.Contains(err.Error(), "is not the file that the compiler wrote") {
			t.Error(file, err)
		}
	}
	if _, err := Read(t.TempDir()); err == nil {
		t.Error("an empty directory is a build")
	}
}

func TestState(t *testing.T) {
	b := &Build{keys: [][]byte{[]byte("owner"), {0, 1}}, prefixes: [][]byte{[]byte("v:")}}
	has := func(keys ...string) (all []models.TealKeyValue) {
		for _, k := range keys {
			all = append(all, models.TealKeyValue{Key: base64.StdEncoding.EncodeToString([]byte(k))})
		}
		return all
	}
	for _, c := range []struct {
		has  []models.TealKeyValue
		want string
	}{
		{has("owner", "\x00\x01", "v:1", "v:"), "[] [] <nil>"},
		{has("owner", "v"), `[0x0001] ["v"] <nil>`},
		{has("\x00\x01", "a\x1b[2J", "z", "a"), `["owner"] ["a" "z" 0x611b5b324a] <nil>`},
		{nil, `["owner" 0x0001] [] <nil>`},
	} {
		missing, unknown, err := b.state(c.has)
		if got := fmt.Sprint(missing, unknown, err); got != c.want {
			t.Errorf("%v: %s", c.has, got)
		}
	}
	if _, _, err := b.state([]models.TealKeyValue{{Key: "?"}}); err == nil {
		t.Error("it read what is no key")
	}
}
