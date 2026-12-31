package tealtest_test

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	_ "github.com/AlgoNode/tealgo/internal/nofallback"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

const guide = "../skills/tealgo/references/"

// The tests here are those that the pages of the guide show.

func TestGuideAssets(t *testing.T) {
	node := tealtest.Start(t)
	admin, ann := node.Account(t, 10_000_000), node.Account(t, 10_000_000)
	app := must[*tealtest.App](t)(node.Create(tealtest.Build(t, examples+"exchange.go", nil), admin, "create", 30))
	gold, silver := node.Asset(t, admin, 1_000_000), node.Asset(t, admin, 1_000_000)
	node.Pay(t, app.Address(), 318_900) // itself, two assets, the box of the first provider
	if _, err := app.Do(admin, 3, "open", gold, silver); err != nil {
		t.Fatal(err)
	}
	node.Execute(t, node.Transfer(t, ann, ann.Address, gold, 0))        // ann opts in
	node.Execute(t, node.Transfer(t, admin, ann.Address, gold, 50_000)) // and gets some
	node.Execute(t, node.Transfer(t, ann, ann.Address, silver, 0))
	if _, err := app.Do(admin, 1, "join", node.Transfer(t, admin, app.Address(), gold, 100_000),
		node.Transfer(t, admin, app.Address(), silver, 100_000), 0); err != nil {
		t.Fatal(err)
	}
	out, err := app.Do(ann, 2, "swap", node.Transfer(t, ann, app.Address(), gold, 10_000), 1)
	if err != nil || node.Units(t, ann.Address, silver) != out {
		t.Fatal(out, err)
	}
}

func TestGuideActions(t *testing.T) {
	node := tealtest.Start(t)
	ann := node.Account(t, 10_000_000)
	app := must[*tealtest.App](t)(node.Create(tealtest.Build(t, examples+"pledges.go", nil), ann, "create"))
	p, err := app.Params(ann, "")
	if err != nil {
		t.Fatal(err)
	}
	p.OnComplete = types.OptInOC
	if _, err := app.Send(p); err != nil {
		t.Fatal(err)
	}
	if visits := app.Local(t, ann.Address, "visits"); visits != uint64(0) {
		t.Error(visits)
	}
}

func TestGuideCosts(t *testing.T) {
	node := tealtest.Start(t)
	ann := node.Account(t, 10_000_000)
	app := must[*tealtest.App](t)(node.Create(tealtest.Build(t, "../starter/testdata/savings.go", nil), ann, "create"))
	node.Pay(t, app.Address(), 100_000)
	must[any](t)(app.Do(ann, 1, "deposit", node.Payment(t, ann, app.Address(), 1_000_000)))
	units, err := app.Cost(ann, 2, "withdraw", 100_000)
	if err != nil || units > 700 {
		t.Error(units, err)
	}
	if held := must[any](t)(app.Do(ann, 1, "balance", ann.Address)); units == 0 || held != uint64(981_100) {
		t.Error(units, held)
	}
	if _, err := app.Cost(ann, 2, "withdraw", 2_000_000); err == nil || !strings.HasPrefix(err.Error(), "../starter/testdata/savings.go:") {
		t.Error(err)
	}
}

func TestGuideSignature(t *testing.T) {
	// The program is the one of the page. Its receiver stays the example.
	page := string(must[[]byte](t)(os.ReadFile(guide + "signatures.md")))
	_, text, _ := strings.Cut(page, "```go\n")
	text, _, _ = strings.Cut(text, "```")
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("testdata", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("testdata/allowance.go", []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	const receiver = "Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA"
	node := tealtest.Start(t)
	program := tealtest.Build(t, "testdata/allowance.go", nil).Files["program.bin"]
	ls, err := crypto.MakeLogicSigAccountEscrowChecked(program, nil) // nil: no arguments
	if err != nil {
		t.Fatal(err)
	}
	account, err := ls.Address()
	if err != nil {
		t.Fatal(err)
	}
	node.Pay(t, account, 5_000_000)

	take := func(amount uint64, first types.Round) error {
		tx, err := transaction.MakePaymentTxn(account.String(), receiver, amount, nil, "", params(t, node))
		if err != nil {
			t.Fatal(err)
		}
		tx.FirstValid, tx.LastValid = first, first+1000
		tx.Lease = sha256.Sum256([]byte("allowance"))
		_, signed, err := crypto.SignLogicSigAccountTransaction(ls, tx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = node.Algod.SendRawTransaction(signed).Do(t.Context())
		return err
	}
	for _, other := range []uint64{0, 1_000_001} {
		if err := take(other, 0); err == nil {
			t.Error("another amount:", other)
		}
	}
	if err := take(1_000_000, 0); err != nil {
		t.Fatal(err)
	}
	if err := take(1_000_000, 0); err == nil {
		t.Error("twice in one period")
	}
}

// example joins blocks of a page, counted from a heading on, to a contract.
func example(t *testing.T, page, part string, blocks ...int) string {
	t.Helper()
	_, text, _ := strings.Cut(string(must[[]byte](t)(os.ReadFile(guide+page))), "\n"+part+"\n")
	all := regexp.MustCompile("(?ms)^```go\n(.*?)^```$").FindAllStringSubmatch(text, -1)
	source := "//tealgo:clear\nfunc Clear() bool { return true }\n"
	for _, i := range blocks {
		if rest, ok := strings.CutPrefix(all[i][1], "import \"tealgo/guard\"\n"); ok {
			source = "import \"tealgo/guard\"\n\n" + source + rest
		} else {
			source += all[i][1]
		}
	}
	return "//tealgo:app\npackage example\n\n" + source
}

// TestGuideContracts calls the examples of two pages. The tests of the compiler
// only build them.
func TestGuideContracts(t *testing.T) {
	node := tealtest.Start(t)
	admin, ann := node.Account(t, 100_000_000), node.Account(t, 100_000_000)
	create := func(page, part string, blocks ...int) *tealtest.App {
		t.Helper()
		source := example(t, page, "## "+part, blocks...)
		if !strings.Contains(source, "//tealgo:method") {
			source = strings.ReplaceAll(source, "\nfunc join(", "\n//tealgo:method\nfunc Join(")
			source = strings.ReplaceAll(source, "\nfunc push(", "\n//tealgo:method\nfunc Push(")
		}
		if !strings.Contains(source, "//tealgo:create") {
			source += "\n//tealgo:create\nfunc Create() {}\n"
		}
		file := filepath.Join(t.TempDir(), "example.go")
		if err := os.WriteFile(file, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		app := must[*tealtest.App](t)(node.Create(tealtest.Build(t, file, nil), admin, "create"))
		node.Pay(t, app.Address(), 50_000_000)
		return app
	}
	good := func(want any, got any, err error) {
		t.Helper()
		if err != nil || want != got {
			t.Errorf("want %v, got %v, %v", want, got, err)
		}
	}
	bad := func(want string, _ any, err error) {
		t.Helper()
		var f *tealtest.Failure
		if !errors.As(err, &f) || f.Message != want {
			t.Errorf("want %q, got %v", want, err)
		}
	}

	orders := create("storage.md", "Read and write", 0)
	got, err := orders.Do(ann, 1, "add", 7, 5)
	good(uint64(5), got, err)
	got, err = orders.Do(ann, 1, "add", 7, 6)
	good(uint64(11), got, err)
	got, err = orders.Do(admin, 1, "add", 7, 6)
	bad("not your order", got, err)
	got, err = orders.Do(ann, 1, "finish", 7)
	good(nil, got, err)
	got, err = orders.Do(ann, 1, "add", 7, 6)
	bad("not your order", got, err)
	got, err = orders.Do(ann, 1, "remove", 7)
	good(nil, got, err)
	got, err = orders.Do(ann, 1, "pointsOf", ann.Address)
	good(uint64(11), got, err)

	lists := create("storage.md", "Lists", 0, 1)
	for i := range 2 {
		got, err = lists.Do(ann, 1, "push", ann.Address)
		good(uint64(i), got, err)
	}
	for _, who := range []crypto.Account{ann, admin} {
		got, err = lists.Do(ann, 1, "join", who.Address)
		good(nil, got, err)
	}
	got, err = lists.Do(ann, 1, "join", ann.Address)
	bad("member already", got, err)

	seats := create("storage.md", "Lists", 2)
	got, err = seats.Do(admin, 1, "open")
	good(nil, got, err)
	got, err = seats.Do(ann, 1, "take", 499)
	good(nil, got, err)
	got, err = seats.Do(admin, 1, "take", 499)
	bad("taken", got, err)

	shop := create("safety.md", "Settings and a new owner", 0)
	for _, method := range []string{"setPrice", "offer"} {
		arg := map[string]any{"setPrice": 5, "offer": ann.Address}[method]
		got, err = shop.Do(ann, 1, method, arg)
		bad("only the owner", got, err)
		got, err = shop.Do(admin, 1, method, arg)
		good(nil, got, err)
	}
	got, err = shop.Do(admin, 1, "setPrice", 0)
	bad("price", got, err)
	got, err = shop.Do(admin, 1, "accept")
	bad("not offered to you", got, err)
	got, err = shop.Do(ann, 1, "accept")
	good(nil, got, err)
	got, err = shop.Do(ann, 1, "setPrice", 6)
	good(nil, got, err)
	got, err = shop.Do(admin, 1, "setPrice", 7)
	bad("only the owner", got, err)

	money := create("payments.md", "Receive", 1, 3)
	gold := node.Asset(t, admin, 1000)
	got, err = money.Do(admin, 2, "accept", gold, node.Payment(t, admin, money.Address(), 100_000))
	good(nil, got, err)
	node.Execute(t, node.Transfer(t, admin, money.Address(), gold, 50))
	got, err = money.Do(admin, 3, "refund", gold, 50)
	good(nil, got, err)
	got, err = money.Do(ann, 3, "refund", gold, 50)
	bad("only the creator", got, err)
	if got, err = money.Do(admin, 2, "mint"); err != nil || node.Units(t, money.Address(), got.(uint64)) != 1_000_000 {
		t.Error(got, err)
	}
	got, err = money.Do(admin, 2, "mint")
	bad("once, by the creator", got, err)
}

// TestGuidePayments has what payments.md says about payments that fail and about
// those that bring more than their amount.
func TestGuidePayments(t *testing.T) {
	node := tealtest.StartAVM(t, 13)
	admin, eve := node.Account(t, 100_000_000), node.Account(t, 5_000_000)
	create := func(source string) *tealtest.App {
		t.Helper()
		file := filepath.Join(t.TempDir(), "example.go")
		if err := os.WriteFile(file, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		app := must[*tealtest.App](t)(node.Create(tealtest.BuildWith(t, file, compiler.Options{AVM: 13}), admin, "create"))
		node.Pay(t, app.Address(), 10_000_000)
		return app
	}
	fails := func(want string, _ any, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	// closing sends 0 and gives the receiver all the rest. It pays the fee of the
	// next call too, for which its account has nothing left.
	closing := func(from crypto.Account, to types.Address) transaction.TransactionWithSigner {
		tx := must[types.Transaction](t)(transaction.MakePaymentTxn(from.Address.String(), to.String(), 0, nil, to.String(), params(t, node)))
		tx.Fee = 2_000
		return transaction.TransactionWithSigner{Txn: tx, Signer: transaction.BasicAccountTransactionSigner{Account: from}}
	}

	refunds := create(example(t, "payments.md", "### Pay somebody who does not call", 0) + `
//tealgo:create
func Create() {}

//tealgo:method
func Force(who address, amount uint64) {
	itxn.Submit(itxn.Payment{Receiver: who, Amount: amount, Fee: 0})
}

//tealgo:method
func ForceAsset(id uint64, who address, amount uint64) {
	itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: who, Amount: amount, Fee: 0})
}

//tealgo:method
func Owe(who address, amount uint64) { owe(who, amount) }
`)
	must[any](t)(refunds.Do(admin, 2, "force", eve.Address, 99_999))
	node.Execute(t, closing(eve, admin.Address)) // on purpose
	got, err := refunds.Do(admin, 2, "force", eve.Address, 99_999)
	fails("balance 99999 below min 100000", got, err)
	before := node.Balance(t, refunds.Address())
	must[any](t)(refunds.Do(admin, 1, "owe", eve.Address, 99_999)) // the way around it
	must[any](t)(refunds.Do(admin, 2, "force", eve.Address, 100_000))
	node.Pay(t, eve.Address, 1_000_000)
	if got, err = refunds.Do(eve, 2, "collect"); err != nil || got != uint64(99_999) {
		t.Error(got, err)
	}
	if now := node.Balance(t, refunds.Address()); now != before-199_999 {
		t.Error(before, now)
	}
	got, err = refunds.Do(eve, 2, "collect")
	fails("assert failed", got, err)
	gold := node.Asset(t, admin, 1000)
	node.Execute(t, node.Transfer(t, eve, eve.Address, gold, 0))
	must[any](t)(refunds.Do(admin, 2, "forceAsset", gold, refunds.Address(), 0)) // the application opts in
	node.Execute(t, node.Transfer(t, admin, refunds.Address(), gold, 5))
	must[any](t)(refunds.Do(admin, 2, "forceAsset", gold, eve.Address, 1))
	leave := must[types.Transaction](t)(transaction.MakeAssetTransferTxn(eve.Address.String(), admin.Address.String(), 0, nil, params(t, node), admin.Address.String(), gold))
	node.Execute(t, transaction.TransactionWithSigner{Txn: leave, Signer: transaction.BasicAccountTransactionSigner{Account: eve}})
	got, err = refunds.Do(admin, 2, "forceAsset", gold, eve.Address, 1)
	fails("missing from", got, err)

	// The amount is 0, and 2 Algos less the fees arrive.
	bob := node.Account(t, 2_000_000)
	shop := create(example(t, "storage.md", "### Price of a new box", 0) + `
//tealgo:create
func Create() {}

//tealgo:method
func Loose(payment pay) uint64 {
	Assert(payment.Receiver == app.Address, "payment to another account")
	return payment.Amount
}
`)
	got, err = shop.Do(bob, 0, "save", closing(bob, shop.Address()), []byte("x"))
	fails("closes the account or holding", got, err)
	before = node.Balance(t, shop.Address())
	if got, err = shop.Do(bob, 0, "loose", closing(bob, shop.Address())); err != nil || got != uint64(0) {
		t.Error(got, err)
	}
	if now := node.Balance(t, shop.Address()); now != before+1_998_000 {
		t.Error(before, now)
	}
}

func params(t *testing.T, node *tealtest.Node) types.SuggestedParams {
	return must[types.SuggestedParams](t)(node.Algod.SuggestedParams().Do(t.Context()))
}

// TestGuideCommands runs the commands of the README and of AGENTS.md as a new
// user does, in an empty home directory. The node is not downloaded again.
func TestGuideCommands(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	root := must[string](t)(filepath.Abs(".."))
	node := must[string](t)(exec.LookPath(cmp.Or(os.Getenv("TEALGO_ALGOD"), "algod")))
	pages := ".." // of the public repository
	if _, err := os.Stat("../release/public/tree"); err == nil {
		pages = "../release/public/tree"
	}
	cache := strings.Fields(string(must[[]byte](t)(exec.Command("go", "env", "GOMODCACHE", "GOCACHE").Output())))
	for name, parts := range map[string][]string{"README.md": {"## Install", "## Your first contract"}, "AGENTS.md": {"## Set up", "## The loop"}} {
		page := string(must[[]byte](t)(os.ReadFile(filepath.Join(pages, name))))
		script := "set -euxo pipefail\ncd " + root + "\n"
		for i, part := range parts {
			_, text, ok := strings.Cut(page, "\n"+part+"\n")
			text, _, _ = strings.Cut(text, "\n## ")
			blocks := regexp.MustCompile("(?ms)^```sh\n(.*?)^```$").FindAllStringSubmatch(text, -1)
			if !ok || len(blocks) == 0 {
				t.Fatalf("%s: no commands under %s", name, part)
			}
			if i == 1 && name == "README.md" {
				script += "cd ~\n"
			}
			for _, m := range blocks {
				script += m[1]
			}
		}
		script = strings.ReplaceAll(script, "REPO=/path/to/this/repository", "cd ~; REPO="+root)
		// The README leaves the node to tealgokit init. Neither gets one here.
		if n, want := strings.Count(script, "node.sh\")\""), map[string]int{"AGENTS.md": 1}[name]; n != want {
			t.Fatalf("%s gets the node %d times, want %d", name, n, want)
		}
		script = strings.ReplaceAll(script, "eval \"$(\"$REPO/tealtest/node.sh\")\"", "")
		if _, err := exec.LookPath("jq"); err != nil {
			script = regexp.MustCompile("(?m)^jq .*$").ReplaceAllString(script, "")
		}
		home := t.TempDir()
		if err := os.MkdirAll(filepath.Join(home, ".local/bin"), 0o700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bash, "-c", script)
		cmd.Env = append(os.Environ(), "HOME="+home, "PATH="+home+"/.local/bin:"+os.Getenv("PATH"), "GOWORK=off", "TEALGO_ALGOD="+node, "GOMODCACHE="+cache[0], "GOCACHE="+cache[1])
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "ok  \texample.com/savings") {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
}

// TestGuideText finds each test of the pages in a test that runs.
func TestGuideText(t *testing.T) {
	var tests string
	for _, name := range append(must[[]string](t)(filepath.Glob("*_test.go")), "../starter/savings_test.go") {
		tests += string(must[[]byte](t)(os.ReadFile(name)))
	}
	found := 0
	for _, name := range must[[]string](t)(filepath.Glob(guide + "*.md")) {
		page := string(must[[]byte](t)(os.ReadFile(name)))
		for _, m := range regexp.MustCompile("(?ms)^```go\n(.*?)^```$").FindAllStringSubmatch(page, -1) {
			if !strings.HasPrefix(m[1], "\t") {
				continue // a contract, which the tests of the compiler build
			}
			if found++; !strings.Contains(tests, m[1]) {
				t.Errorf("%s: no test has\n%s", name, m[1])
			}
		}
	}
	if found < 6 {
		t.Error("only", found, "examples")
	}
}

// TestGuidePrivate is the example for private functions in testing.md.
func TestGuidePrivate(t *testing.T) {
	node := tealtest.Start(t)
	ann := node.Account(t, 10_000_000)
	contract := tealtest.BuildPrivate(t, "testdata/shares.go", compiler.Options{}, "share", "Row.take")
	app, err := node.Prepare(contract, ann, tealtest.State{})
	if err != nil {
		t.Fatal(err)
	}
	if part, err := app.Try(ann, 1, "private_share", 1_000, 25); err != nil || part != uint64(25) {
		t.Error(part, err)
	}
	row := []any{5, true, "a note"}
	if left, err := app.Try(ann, 1, "private_Row_take", row, 6); err == nil {
		t.Error("more than the row has:", left)
	}
}

// The box of the page is paid with its measured price and not with less, and
// what comes back is what was paid.
func TestGuideBoxPrice(t *testing.T) {
	page := string(must[[]byte](t)(os.ReadFile(guide + "storage.md")))
	_, text, _ := strings.Cut(page, "### Price of a new box")
	_, text, _ = strings.Cut(text, "```go\n")
	text, _, _ = strings.Cut(text, "```")
	source := filepath.Join(t.TempDir(), "notes.go")
	text = "//tealgo:app\npackage notes\n" + text + "//tealgo:create\nfunc Create() {}\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	if err := os.WriteFile(source, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	node := tealtest.Start(t)
	ann := node.Account(t, 10_000_000)
	app := must[*tealtest.App](t)(node.Create(tealtest.Build(t, source, nil), ann, "create"))
	node.Pay(t, app.Address(), 1_000_000)
	save := func(paid uint64, note string) error {
		_, err := app.Do(ann, 1, "save", node.Payment(t, ann, app.Address(), paid), []byte(note))
		return err
	}
	const name, head = 1 + 32, 8 + 2 + 2 // the key, then Paid, the place of the text and its length
	price := uint64(2_500 + 400*(name+head+len("hello")))
	var f *tealtest.Failure
	if err := save(price-1, "hello"); !errors.As(err, &f) || f.Message != "does not pay for the box" {
		t.Error(err)
	}
	for _, more := range []uint64{0, 777} {
		if err := save(price+more, "hello"); err != nil {
			t.Fatal(err)
		}
		if held := node.Balance(t, app.Address()); held != 1_000_000+price+more {
			t.Error("the contract has", held)
		}
		if err := save(price, "again"); !errors.As(err, &f) || f.Message != "one note for each account" {
			t.Error(err)
		}
		must[any](t)(app.Do(ann, 2, "remove"))
		if held := node.Balance(t, app.Address()); held != 1_000_000 {
			t.Error("the contract has", held, "after the refund")
		}
	}
}
