package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/mnemonic"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
	"github.com/creack/pty"
	"github.com/kballard/go-shellquote"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/kit/internal/deploy/deploytest"
	"github.com/AlgoNode/tealgo/kit/internal/keys"
	"github.com/AlgoNode/tealgo/kit/internal/keys/keystest"
	"github.com/AlgoNode/tealgo/kit/internal/localnet"
	"github.com/AlgoNode/tealgo/tealtest"
)

// vault is a contract that its creator can change and delete, unless it is made
// fixed. The value of the state stays through an update, and total tells which
// program runs.
type vault struct {
	name                 string
	version              int
	global, bytes, local int
	pages                int
	fixed                bool
	create               string
	big                  bool // about 9,000 bytes of constants
}

func (v vault) source() string {
	manage := "//tealgo:bare call UpdateApplication,DeleteApplication\nfunc Manage() { Assert(txn.Sender == owner) }\n\n"
	if v.fixed {
		manage = ""
	}
	create := "//tealgo:bare create NoOp\nfunc Create() { owner = txn.Sender; paid = fee }\n\n"
	if v.create != "" {
		create = v.create
	}
	if v.big {
		for i := range 3 {
			manage += fmt.Sprintf("//tealgo:readonly\nfunc Part%d(at uint64) bytes { return Extract(\"%s\", at, 8) }\n\n", i, strings.Repeat(string(rune('a'+i)), 3000))
		}
	}
	return fmt.Sprintf(`//tealgo:app global=%d,%d local=%d,0 extra=%d
package %s

const fee = Template[uint64]("FEE")

var owner = Global[address]("owner")
var paid = Global[uint64]("paid")

%s%s//tealgo:readonly
func Total() uint64 { return paid + %d + fee }

//tealgo:clear
func Clear() bool { return true }
`, max(v.global, 1), max(v.bytes, 1), v.local, v.pages, v.name, create, manage, v.version)
}

// stage is a project with a private node, its indexer and a gate before it.
type stage struct {
	*bench
	avm     int
	node    *tealtest.Node
	gate    *deploytest.Gate
	indexer *deploytest.Indexer
	owner   crypto.Account
	secrets []string
}

func newStage(t *testing.T, version int, files map[string]string) *stage {
	node(t)
	s := &stage{bench: newBench(t, files), avm: version, node: tealtest.StartAVM(t, version)}
	s.gate, s.indexer = deploytest.StartGate(t, s.node.URL), deploytest.StartIndexer(t, s.node.Algod)
	// Nobody listens on port 1. Without it the port after that of algod counts, and
	// there another server of the test can be.
	s.write(map[string]string{".env.localnet": "ALGOD_SERVER=" + s.gate.URL + "\nALGOD_PORT=\nKMD_PORT=1\nALGOD_TOKEN=" + s.node.Token + "\nINDEXER_SERVER=" + s.indexer.URL + "\nINDEXER_PORT=\n"})
	s.owner = s.node.Account(t, 100_000_000)
	s.as(s.owner)
	return s
}

// as makes an account the deployer.
func (s *stage) as(a crypto.Account) { s.set("DEPLOYER_MNEMONIC", s.words(a)) }

// words returns the mnemonic, which no output may have from now on.
func (s *stage) words(a crypto.Account) string {
	words, err := mnemonic.FromPrivateKey(a.PrivateKey)
	if err != nil {
		s.Fatal(err)
	}
	seed, list := a.PrivateKey.Seed(), strings.Fields(words)
	s.secrets = append(s.secrets, words, strings.Join(list[3:6], " "), hex.EncodeToString(seed), base64.StdEncoding.EncodeToString(seed),
		base64.StdEncoding.EncodeToString(a.PrivateKey), string(seed), strings.Trim(fmt.Sprint(seed), "[]"))
	return words
}

func (s *stage) set(name, value string) {
	kept := s.env[:0:0]
	for _, one := range s.env {
		if !strings.HasPrefix(one, name+"=") {
			kept = append(kept, one)
		}
	}
	if s.env = kept; value != "" {
		s.env = append(s.env, name+"="+value)
	}
}

func (s *stage) vault(v vault, fee int) {
	s.Helper()
	s.write(map[string]string{"contracts/" + v.name + ".go": v.source()})
	s.compile(fee)
}

func (s *stage) compile(fee int) {
	s.Helper()
	s.want(0, nil, nil, "compile", "--target-avm-version", strconv.Itoa(s.avm), "-T", "FEE="+strconv.Itoa(fee))
}

// hidden looks for the keys in a text.
func (s *stage) hidden(where, text string) {
	s.Helper()
	for i, secret := range s.secrets {
		if strings.Contains(strings.ToLower(text), strings.ToLower(secret)) {
			s.Errorf("a key is in %s, form %d", where, i)
		}
	}
}

// deploy calls the command, checks that no key is seen, and returns the number
// of groups that it sent.
func (s *stage) deploy(code int, parts []string, args ...string) (all string, sent int) {
	s.Helper()
	s.gate.Sent()
	got, out, diag := s.kit(append([]string{"-v", "project", "deploy", "localnet"}, args...)...)
	all = out + diag
	if got != code {
		s.Errorf("deploy %q: exit code %d, want %d\n%s", args, got, code, all)
	}
	for _, part := range parts {
		if !strings.Contains(all, part) {
			s.Errorf("deploy %q: no %q in\n%s", args, part, all)
		}
	}
	s.hidden(fmt.Sprintf("the output of %q", args), all)
	return all, s.gate.Sent()
}

// state is all that a deployment can change on the ledger.
func (s *stage) state() string {
	s.Helper()
	account, err := s.node.Algod.AccountInformation(s.owner.Address.String()).Do(context.Background())
	if err != nil {
		s.Fatal(err)
	}
	account.Round = 0
	text, err := json.Marshal(account)
	if err != nil {
		s.Fatal(err)
	}
	return fmt.Sprintf("round %d %s", s.node.Round(s), text)
}

// still runs a deployment that must not change the ledger or send anything.
func (s *stage) still(code int, parts []string, args ...string) string {
	s.Helper()
	before := s.state()
	out, sent := s.deploy(code, parts, args...)
	if after := s.state(); after != before || sent != 0 {
		s.Errorf("deploy %q sent %d groups and changed the ledger:\n%s\n%s", args, sent, before, after)
	}
	return out
}

var made = regexp.MustCompile(`(?m)^(\w+): application (\d+) (created|updated|created in place of \d+), transaction \w{52}$`)

// changes runs a deployment that must send one group for each result, and returns
// the applications. The locked balance has to grow as the plan said.
func (s *stage) changes(results []string, args ...string) (ids []uint64) {
	s.Helper()
	locked, _ := deploytest.Locked(s, s.node.Algod, s.owner.Address)
	out, sent := s.deploy(0, nil, args...)
	now, _ := deploytest.Locked(s, s.node.Algod, s.owner.Address)
	var got []string
	for _, m := range made.FindAllStringSubmatch(out, -1) {
		id, _ := strconv.ParseUint(m[2], 10, 64)
		ids, got = append(ids, id), append(got, m[1]+" "+m[3])
	}
	if strings.Join(got, ", ") != strings.Join(results, ", ") || sent != len(results) {
		s.Fatalf("deploy %q did %q with %d groups, want %q\n%s", args, got, sent, results, out)
	}
	said := 0.0
	for _, m := range regexp.MustCompile(`(locks|frees) ([\d.]+) ALGO`).FindAllStringSubmatch(out, -1) {
		n, _ := strconv.ParseFloat(m[2], 64)
		if m[1] == "frees" {
			n = -n
		}
		said += n * 1e6
	}
	if grown := int64(now) - int64(locked); int64(said+0.5) != grown && int64(said-0.5) != grown {
		s.Errorf("deploy %q: the plan locks %.0f, but it was %d\n%s", args, said, grown, out)
	}
	return ids
}

// is checks an application on the node against the build and calls it.
func (s *stage) is(id uint64, name string, total uint64) {
	s.Helper()
	app := s.app(id)
	built := s.tree("artifacts/contracts/" + name)
	if string(app.Params.ApprovalProgram) != built["approval.bin"] || string(app.Params.ClearStateProgram) != built["clear.bin"] {
		s.Errorf("the application %d has other programs than the build", id)
	}
	if app.Params.Creator != s.owner.Address.String() || app.Params.ApprovalProgram[0] != byte(s.avm) {
		s.Errorf("the application %d has the creator %s and AVM %d", id, app.Params.Creator, app.Params.ApprovalProgram[0])
	}
	attached := s.node.Attach(tealtest.BuildWith(s.T, filepath.Join(s.dir, "contracts", name+".go"), options(s.avm)), id)
	if got, err := attached.Do(s.owner, 1, "total"); err != nil || got != total {
		s.Errorf("total of %d: %v %v, want %d", id, got, err, total)
	}
}

func (s *stage) app(id uint64) models.Application {
	s.Helper()
	app, err := s.node.Algod.GetApplicationByID(id).Do(context.Background())
	if err != nil {
		s.Fatal(err)
	}
	return app
}

const contractFile = "[project]\ntype = 'contract'\nname = 'demo'\n"

func versions(t *testing.T, run func(t *testing.T, version int)) {
	for _, version := range avm.Versions {
		t.Run(fmt.Sprint("AVM", version), func(t *testing.T) { run(t, version) })
	}
}

// TestDeployAddress gives an address to the build. The plan, the project file and
// a build after a change of the source have the same text.
func TestDeployAddress(t *testing.T) {
	const payee, other = "Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAY5HFKQ"
	const source = "//tealgo:app\npackage till\n\nconst payee = Template[address](\"PAYEE\")\n\n//tealgo:bare create NoOp\nfunc Create() {}\n\n//tealgo:readonly\nfunc Payee() address { return payee }\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	s := newStage(t, 13, map[string]string{".algokit.toml": contractFile, "contracts/till.go": source})
	build := func(code int, diag []string, value string) {
		s.want(code, nil, diag, "compile", "--target-avm-version", "13", "-T", "PAYEE="+value)
	}
	build(1, []string{"the value of template PAYEE is no address"}, payee[:57])
	build(1, []string{"the value of template PAYEE is no address"}, `"`+payee+`"`)
	build(0, nil, payee)
	s.still(0, []string{"till: create\n", "templates PAYEE=" + payee}, "--dry-run")
	id := s.changes([]string{"till created"})[0]
	s.want(0, []string{payee}, nil, "project", "call", "payee")
	build(0, nil, other)
	s.still(1, []string{"the programs differ only in constants: values of templates, texts or keys of the state"})
	s.write(map[string]string{"contracts/till.go": source + "\n// more\n"})
	build(0, nil, payee)
	s.still(0, []string{"till: stays as it is, application " + fmt.Sprint(id)})
}

// TestDeploy goes through the table of docs/TEALGOKIT.md with one contract.
func TestDeploy(t *testing.T) {
	versions(t, func(t *testing.T, version int) {
		s := newStage(t, version, map[string]string{".algokit.toml": contractFile})
		v := vault{name: "vault", version: 1}

		// No build, no application.
		s.write(map[string]string{"contracts/vault.go": v.source()})
		s.still(1, []string{"contracts/vault.go: there was no build. Build it first", "nothing was sent"})
		s.compile(5)
		s.still(0, []string{"vault: create\n", "templates FEE=5", "costs     0.001 ALGO of fees, locks 0.1785 ALGO", "Nothing was sent."}, "--dry-run")
		id := s.changes([]string{"vault created"})[0]
		s.is(id, "vault", 5+1+5)

		// The same.
		s.still(0, []string{"vault: stays as it is, application " + fmt.Sprint(id)})

		// Another source without a build, then with one.
		v.version = 2
		s.write(map[string]string{"contracts/vault.go": v.source()})
		s.still(1, []string{"the source has changed since the last build. Build it again: tealgokit compile "}, "--on-update", "update", "--yes")
		s.compile(5)
		s.still(1, []string{"the programs differ", "Choose with --on-update", "append makes a second one"})
		s.still(1, []string{"Choose with --on-update"}, "--yes")
		s.still(1, []string{"Choose with --on-update"}, "--dry-run")
		s.still(1, []string{"Choose with --on-update"}, "--on-schema-break", "update", "--yes")
		s.still(1, []string{"--yes says yes", "Update vault, application " + fmt.Sprint(id)}, "--on-update", "update")
		s.still(1, []string{"--yes says yes"}, "--on-update", "update", "--ci")
		s.still(0, []string{"vault: update " + fmt.Sprint(id)}, "--on-update", "update", "--dry-run")
		if again := s.changes([]string{"vault updated"}, "--on-update", "update", "--yes"); again[0] != id {
			t.Error("updated", again, "and not", id)
		}
		s.is(id, "vault", 5+2+5)

		// Another template value is another program. The state stays.
		s.compile(6)
		s.still(1, []string{"the programs differ only in constants: values of templates, texts or keys of the state"})
		s.changes([]string{"vault updated"}, "--on-update", "update", "--yes")

		// More room that the ledger gives in place.
		v.global, v.bytes, v.pages = 4, 3, 1
		s.vault(v, 5)
		s.still(1, []string{"global numbers: 4 instead of 1, global byte values: 3 instead of 1, extra program pages: 1 instead of 0", "Choose with --on-schema-break: update"}, "--on-update", "update", "--yes")
		s.changes([]string{"vault updated"}, "--on-schema-break", "update", "--yes")
		s.is(id, "vault", 5+2+5)
		if p := s.app(id).Params; p.GlobalStateSchema.NumUint != 4 || p.GlobalStateSchema.NumByteSlice != 3 || p.ExtraProgramPages != 1 {
			t.Errorf("not grown: %+v", p)
		}
		s.still(0, []string{"stays as it is"})

		// Less room than it has is no change, and an update keeps it.
		v.global, v.pages, v.version = 1, 0, 3
		s.vault(v, 5)
		s.changes([]string{"vault updated"}, "--on-update", "update", "--yes")
		if p := s.app(id).Params; p.GlobalStateSchema.NumUint != 4 || p.ExtraProgramPages != 1 {
			t.Errorf("it lost room: %+v", p)
		}

		// More local state never fits in place.
		v.local = 2
		s.vault(v, 5)
		s.still(1, []string{"local numbers: 2 instead of 0", "the ledger never changes the sizes of local state", "append makes"}, "--on-schema-break", "update", "--yes")
		second := s.changes([]string{"vault created"}, "--on-schema-break", "append")[0]
		s.is(second, "vault", 5+3+5)
		s.still(0, []string{"stays as it is, application " + fmt.Sprint(second)}) // the newest counts

		// Two of the same name.
		v.version = 4
		s.vault(v, 5)
		both := fmt.Sprintf("%d, %d", id, second)
		for _, answer := range []string{"update", "replace"} {
			s.still(1, []string{"2 applications named vault (" + both + ")", "--app-id"}, "--on-update", answer, "--yes")
		}
		s.still(1, []string{"did not create the application 999999"}, "--app-id", "999999", "--on-update", "update", "--yes")
		s.changes([]string{"vault updated"}, "--app-id", fmt.Sprint(second), "--on-update", "update", "--yes")
		s.is(second, "vault", 5+4+5)

		// A replacement loses what the application holds.
		s.node.Pay(t, crypto.GetApplicationAddress(id), 1_234_000)
		one := []string{"--app-id", fmt.Sprint(id), "--on-schema-break", "replace"}
		s.still(1, []string{fmt.Sprintf("the application %d holds 1.234 ALGO", id), "--abandon"}, append(one, "--yes")...)
		s.still(1, []string{"--yes says yes", fmt.Sprintf("Delete vault, application %d? Its state and 1.234 ALGO will be lost", id)}, append(one, "--abandon")...)
		third := s.changes([]string{fmt.Sprintf("vault created in place of %d", id)}, append(one, "--abandon", "--yes")...)[0]
		s.is(third, "vault", 5+4+5)
		if _, err := s.node.Algod.GetApplicationByID(id).Do(context.Background()); err == nil {
			t.Error("the replaced application is still there")
		}
		s.hidden("the requests", s.gate.Log())
	})
}

// TestDeployState updates a contract whose owner has got another key. After that
// nobody could update or delete it.
func TestDeployState(t *testing.T) {
	s := newStage(t, 13, map[string]string{".algokit.toml": contractFile})
	v := vault{name: "vault"}
	s.vault(v, 5)
	id := s.changes([]string{"vault created"})[0]
	rename := func(from, to string) {
		t.Helper()
		s.write(map[string]string{"contracts/vault.go": strings.ReplaceAll(v.source(), from, to)})
		s.compile(5)
	}
	rename(`"owner"`, `"boss"`)
	const says = `it has the keys "owner", which the new programs do not know, and it does not have the keys "boss" of the new programs`
	s.still(1, []string{"the programs differ only in constants", "The global state differs too: " + says})
	s.still(0, []string{"  state     " + says}, "--on-update", "update", "--dry-run")
	s.still(1, []string{fmt.Sprintf("Update vault, application %d? It keeps its state, so each key has to mean the same as before. The indexer says that it is vault, from round ", id), "And " + says}, "--on-update", "update")

	// A new key is no trouble by itself, but the program has to expect it.
	v.global = 2
	rename("var paid", "var more = Global[uint64](\"more\")\nvar paid")
	_, out, diag := s.start(os.Args[0], "", "project", "deploy", "localnet", "--on-schema-break", "update", "--dry-run")
	if !strings.Contains(out, `  state     it does not have the keys "more" of the new programs`) || strings.Contains(out+diag, "which the new programs") {
		t.Error(out, diag)
	}
}

// TestDeployFileSays has options in the project file. They count, but a foreign
// project must not answer the questions before a loss and before MainNet.
func TestDeployFileSays(t *testing.T) {
	s := newStage(t, 13, map[string]string{".algokit.toml": contractFile})
	file := func(options string) {
		s.write(map[string]string{".algokit.toml": contractFile + "[project.deploy]\ncommand = 'tealgokit project deploy " + options + "'\n"})
	}
	v := vault{name: "vault"}
	s.vault(v, 5)
	id := s.changes([]string{"vault created"})[0]
	next := func() { v.version++; s.vault(v, 5) }

	// An update loses nothing, so the file can answer. The user sees it.
	file("--yes --on-update update --")
	next()
	s.still(0, []string{"options   --yes --on-update update, from .algokit.toml\n"}, "--dry-run")
	s.changes([]string{"vault updated"})
	next()
	s.still(1, []string{"Choose with --on-update"}, "--on-update", "fail")

	// A replacement without anything of value is the same.
	file("--yes --on-update replace --abandon --")
	id = s.changes([]string{fmt.Sprintf("vault created in place of %d", id)})[0]
	next()
	s.node.Pay(t, crypto.GetApplicationAddress(id), 1_234_000)
	loss := fmt.Sprintf("Delete vault, application %d? Its state and 1.234 ALGO will be lost for good", id)
	for _, c := range []struct{ how, args string }{
		{"--yes and --abandon in .algokit.toml is no answer to this. Say --yes --abandon on the command line", ""},
		{"--abandon in .algokit.toml is no answer to this. Say --abandon on the command line", "--yes"},
		{"--yes in .algokit.toml is no answer to this. Say --yes on the command line", "--abandon"},
	} {
		s.still(1, []string{c.how, loss}, strings.Fields(c.args)...)
	}
	s.set("CI", "1") // somebody else says it for all projects
	s.still(1, []string{loss})
	s.set("CI", "")
	s.still(0, []string{"options   --yes --on-update replace --abandon", "lost      1.234 ALGO"}, "--dry-run")
	id = s.changes([]string{fmt.Sprintf("vault created in place of %d", id)}, "--ci")[0]
	next()
	s.node.Pay(t, crypto.GetApplicationAddress(id), 1_000_000)
	s.changes([]string{fmt.Sprintf("vault created in place of %d", id)}, "--yes", "--abandon")

	// The same before MainNet. AlgoKit puts what it does not know after two dashes.
	file("--yes --")
	s.vault(vault{name: "other"}, 5)
	s.gate.Pretend("mainnet")
	s.public("mainnet")
	question := "Deploy 1 contracts to MainNet as " + s.owner.Address.String()
	for args, sent := range map[string]int{
		"mainnet -- other": 0, "mainnet --interactive -- other": 0, "mainnet --yes -- other": 1, "mainnet --ci -- other": 1, "mainnet -- --yes other": 1, "mainnet -- other --yes": 1,
		"mainnet --yes=false -- other": 0, "mainnet -- other --ci=false": 0,
	} {
		code, out, diag := s.kit(append([]string{"project", "deploy"}, strings.Fields(args)...)...)
		if n := s.gate.Sent(); code != 1 || n != sent || strings.Contains(diag, question) != (sent == 0) {
			t.Errorf("%s: exit code %d, sent %d\n%s%s", args, code, n, out, diag)
		}
	}
	// AlgoKit runs the command of the file and puts the rest behind it. It does
	// not name the network.
	s.write(map[string]string{".env": s.tree(".")[".env.mainnet"]})
	for _, options := range []string{"--yes", "--yes --", "--yes --on-update append --"} {
		for _, network := range []string{"", ".mainnet"} {
			s.write(map[string]string{".algokit.toml": contractFile + "[project.deploy" + network + "]\ncommand = 'tealgokit project deploy " + options + "'\n"})
			for more, sent := range map[string]int{"": 0, "--yes": 1, "--ci": 1} {
				args := append(strings.Fields("project deploy "+options), strings.Fields(more)...)
				code, out, diag := s.kit(args...)
				if n := s.gate.Sent(); code != 1 || n != sent || strings.Contains(diag, question) != (sent == 0) || strings.Contains(diag, "with AlgoKit after two dashes") != (sent == 0) || !strings.Contains(out, "options   --yes") {
					t.Errorf("%s, %q: exit code %d, sent %d\n%s%s", network, args, code, n, out, diag)
				}
			}
		}
	}
	file("--")
	if code, out, diag := s.kit("project", "deploy", "mainnet", "--", "--yes", "other"); code != 1 || s.gate.Sent() != 1 {
		t.Error(code, out, diag)
	}
	s.want(2, nil, []string{"unknown flag: --yess"}, "project", "deploy", "mainnet", "--", "--yess")
	s.want(2, nil, []string{"before the two dashes"}, "project", "deploy", "mainnet", "--", "--path", "x")
}

// TestDeployNote compares the note with the format of AlgoKit.
func TestDeployNote(t *testing.T) {
	s := newStage(t, 13, map[string]string{".algokit.toml": contractFile + "[project.deploy.contracts.vault]\nversion = '2.1'\n"})
	for _, c := range []struct {
		v    vault
		want string
	}{
		{vault{name: "vault"}, `ALGOKIT_DEPLOYER:j{"name":"vault","version":"2.1","deletable":true,"updatable":true}`},
		{vault{name: "fixed", fixed: true}, `ALGOKIT_DEPLOYER:j{"name":"fixed","version":"1.0","deletable":false,"updatable":false}`},
	} {
		s.vault(c.v, 1)
		s.changes([]string{c.v.name + " created"}, "--", c.v.name)
		block, err := s.node.Algod.Block(s.node.Round(t)).Do(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if tx := block.Payset[0].Txn; string(tx.Note) != c.want || tx.Lease == [32]byte{} || tx.LastValid-tx.FirstValid > 100 {
			t.Errorf("%s, lease %x, rounds %d to %d", tx.Note, tx.Lease, tx.FirstValid, tx.LastValid)
		}
	}
}

func options(version int) compiler.Options {
	return compiler.Options{AVM: version, Templates: map[string]string{"FEE": "5"}}
}

// TestDeployRefused has what the ledger or another account does not allow.
func TestDeployRefused(t *testing.T) {
	versions(t, func(t *testing.T, version int) {
		s := newStage(t, version, map[string]string{".algokit.toml": contractFile})
		v := vault{name: "fixed", fixed: true}
		s.vault(v, 5)
		id := s.changes([]string{"fixed created"})[0]

		// Its program takes no update and no deletion.
		v.version = 1
		s.vault(v, 5)
		s.still(1, []string{fmt.Sprintf("the update of the application %d would fail, so nothing is sent. If its program takes no update, append makes", id)}, "--on-update", "update", "--yes")
		s.still(1, []string{fmt.Sprintf("the deletion of the application %d would fail, so nothing is sent", id)}, "--on-update", "replace", "--yes")
		s.changes([]string{"fixed created"}, "--on-update", "append")

		// Another account sees nothing of it, unless the right one is named.
		other := s.node.Account(t, 10_000_000)
		s.as(other)
		s.still(1, []string{"did not create the application " + fmt.Sprint(id)}, "--app-id", fmt.Sprint(id), "--on-update", "update", "--yes")
		s.still(0, []string{"fixed: create\n", " as " + other.Address.String()}, "--dry-run")
		s.set("DEPLOYER_SENDER", s.owner.Address.String())
		s.still(1, []string{s.owner.Address.String() + " needs the key of " + s.owner.Address.String() + ", and this is the key of " + other.Address.String()}, "--on-update", "append")
		s.set("DEPLOYER_SENDER", "")

		// An account without enough funds, and one that pays for it.
		poor, rich := s.node.Account(t, 150_000), s.node.Account(t, 10_000_000)
		s.as(poor)
		if out, sent := s.deploy(1, []string{poor.Address.String() + " has 0.15 ALGO and needs 0.1295 ALGO more"}); sent != 0 {
			t.Error(out)
		}
		s.set("DISPENSER_MNEMONIC", s.words(rich))
		if out, sent := s.deploy(0, []string{"dispenser pays 0.1295 ALGO to the deployer", "fixed: application "}); sent != 1 {
			t.Error(out)
		}
		if left := s.node.Balance(t, poor.Address); left != 278_500 {
			t.Error("the poor account has", left)
		}

		// The account was rekeyed: its own key does not sign any more.
		s.set("DISPENSER_MNEMONIC", "")
		tx := s.node.Payment(t, other, other.Address, 0)
		tx.Txn.RekeyTo, tx.Txn.Fee = rich.Address, 1000
		s.node.Execute(t, tx)
		s.as(other)
		s.deploy(1, []string{"needs the key of " + rich.Address.String()})
		s.as(rich)
		s.set("DEPLOYER_SENDER", other.Address.String())
		if out, sent := s.deploy(0, []string{" as " + other.Address.String(), "fixed: application "}); sent != 1 {
			t.Error(out)
		}
		s.hidden("the requests", s.gate.Log())
	})
}

// TestDeployAVM14 wants AVM 13 where the network runs it.
func TestDeployAVM14(t *testing.T) {
	s := newStage(t, 13, map[string]string{".algokit.toml": contractFile})
	s.avm = 14
	s.vault(vault{name: "vault"}, 5)
	s.still(1, []string{"localnet runs AVM 13 and does not take programs for AVM 14. Build it with --target-avm-version 13"})
	for _, network := range []string{"mainnet", "testnet"} {
		s.gate.Pretend(network)
		s.public(network)
		code, out, diag := s.kit("project", "deploy", network, "--yes")
		if code != 1 || !strings.Contains(diag, network+" runs AVM 13 and does not take programs for AVM 14") || s.gate.Sent() != 0 {
			t.Error(network, code, out, diag)
		}
	}
}

// public makes the gate the node of a public network.
func (s *stage) public(network string) {
	s.write(map[string]string{".env." + network: s.tree(".")[".env.localnet"]})
}

// TestDeployPublic never leaves this machine: a gate says that it is MainNet or
// TestNet, and takes no transaction.
func TestDeployPublic(t *testing.T) {
	s := newStage(t, 13, map[string]string{".algokit.toml": contractFile})
	s.vault(vault{name: "vault"}, 5)
	s.gate.Pretend("mainnet")
	s.public("mainnet")
	s.public("testnet")
	s.public("prod")
	question := "Deploy 1 contracts to MainNet as " + s.owner.Address.String()
	for _, c := range []struct {
		code int
		want []string
		args []string
	}{
		{1, []string{question, "--yes"}, []string{"mainnet"}},
		{1, []string{question, "--yes"}, []string{"mainnet", "--ci"}},
		{0, []string{"mainnet (http://127.0.0.1", "vault: create", "Nothing was sent."}, []string{"mainnet", "--dry-run"}},
		// The hash of the genesis tells, not the name.
		{1, []string{question, "mainnet (http"}, []string{"prod", "--ci"}},
		{1, []string{"is mainnet and not testnet, by the hash of its genesis"}, []string{"testnet", "--yes"}},
		{1, []string{"is mainnet and not localnet, by the hash of its genesis"}, []string{"localnet", "--yes"}},
	} {
		code, out, diag := s.kit(append([]string{"project", "deploy"}, c.args...)...)
		for _, part := range c.want {
			if !strings.Contains(out+diag, part) {
				t.Errorf("%q: no %q in\n%s%s", c.args, part, out, diag)
			}
		}
		if n := s.gate.Sent(); code != c.code || n != 0 {
			t.Errorf("%q: exit code %d, sent %d\n%s%s", c.args, code, n, out, diag)
		}
		s.hidden("the output", out+diag)
	}
	// With the answer it does send, and the gate is where it ends.
	if code, _, diag := s.kit("project", "deploy", "mainnet", "--yes"); code != 1 || s.gate.Sent() != 1 || !strings.Contains(diag, "this is a test, not mainnet") {
		t.Error(code, diag)
	}
	// A creation on TestNet has no question. Without the hash it is refused.
	s.gate.Pretend("testnet")
	if code, _, diag := s.kit("project", "deploy", "testnet"); code != 1 || s.gate.Sent() != 1 || !strings.Contains(diag, "this is a test, not testnet") {
		t.Error(code, diag)
	}
	s.gate.Pretend("")
	if code, _, diag := s.kit("project", "deploy", "mainnet", "--yes"); code != 1 || s.gate.Sent() != 0 || !strings.Contains(diag, "is not mainnet, by the hash of its genesis") {
		t.Error(code, diag)
	}
	s.hidden("the requests", s.gate.Log())
}

// TestDeployHalfWay breaks the way to the node between and in deployments.
func TestDeployHalfWay(t *testing.T) {
	s := newStage(t, 13, map[string]string{".algokit.toml": contractFile})
	for _, name := range []string{"alpha", "beta", "gamma"} {
		s.write(map[string]string{"contracts/" + name + ".go": vault{name: name}.source()})
	}
	s.compile(5)
	s.gate.Fail(func(n int) (bool, int) {
		if n == 2 {
			return false, 400
		}
		return true, 0
	})
	if out, sent := s.deploy(1, []string{"alpha: application ", "Already deployed: alpha. The same command goes on from here", "beta: the node refused the transaction, so nothing happened"}); sent != 2 {
		t.Error(sent, out)
	}
	// The node takes it, but the answer is lost.
	s.gate.Fail(func(n int) (bool, int) {
		if n == 1 {
			return true, 502
		}
		return true, 0
	})
	s.changes([]string{"beta created", "gamma created"})
	s.still(0, []string{"alpha: stays", "beta: stays", "gamma: stays"})
	if _, apps := deploytest.Locked(t, s.node.Algod, s.owner.Address); apps != 3 {
		t.Error(apps, "applications")
	}

	// It never arrives, and the user has no more patience.
	s.write(map[string]string{"contracts/delta.go": vault{name: "delta"}.source()})
	s.compile(5)
	s.gate.Fail(func(int) (bool, int) { return false, 502 })
	c := exec.Command(os.Args[0], "project", "deploy", "localnet")
	var out bytes.Buffer
	c.Dir, c.Env, c.Stdout, c.Stderr = s.dir, s.env, &out, &out
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); s.gate.Sent() == 0 && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	c.Process.Signal(os.Interrupt)
	c.Wait()
	if c.ProcessState.ExitCode() != 1 || !regexp.MustCompile(`delta: nobody knows yet whether the transaction \w{52} arrived: .* It can until round \d+\. Run the command again after`).MatchString(out.String()) {
		t.Error(c.ProcessState.ExitCode(), out.String())
	}
	s.gate.Fail(nil)
	s.changes([]string{"delta created"})
}

// TestDeployIndexer needs one as soon as the account has an application.
func TestDeployIndexer(t *testing.T) {
	s := newStage(t, 13, map[string]string{".algokit.toml": contractFile})
	s.vault(vault{name: "vault"}, 5)
	env := s.tree(".")[".env.localnet"]
	s.write(map[string]string{".env.localnet": strings.ReplaceAll(env, "INDEXER_SERVER="+s.indexer.URL, "INDEXER_SERVER=")})
	s.changes([]string{"vault created"})
	s.still(1, []string{"has 1 applications, and without an indexer nobody knows their names"})
	s.write(map[string]string{".env.localnet": env})
	s.indexer.Behind(1)
	s.still(1, []string{"the indexer is at round ", "Try again later"})
	s.indexer.Behind(0)
	s.still(0, []string{"stays as it is"})
}

// TestDeployCreate gives the creation its arguments from the project file.
func TestDeployCreate(t *testing.T) {
	s := newStage(t, 14, nil)
	create := "//tealgo:create\nfunc Make(who address, n uint64, open bool, title string) { Assert(open); Assert(title == \"a b\"); owner = who; paid = n }\n\n"
	s.vault(vault{name: "vault", create: create}, 5)
	toml := func(general, own string) {
		s.write(map[string]string{".algokit.toml": contractFile + "[project.deploy.contracts.vault]\n" + general + "\n[project.deploy.localnet.contracts.vault]\n" + own + "\n"})
	}
	toml("", "")
	s.still(1, []string{"the methods to create it are make(address,uint64,bool,string)void. Name one with its arguments"})
	good := fmt.Sprintf("create = ['make', '%s', 7, true, 'a b']", s.owner.Address)
	for text, want := range map[string]string{
		"create = [7]":                            "a call starts with the name of its method",
		"create = ['make', 1]":                    "takes 4 arguments and got 1",
		"create = ['other', 1]":                   "the methods to create it are",
		"create = ['make', 'x', 7, true, 'a b']":  "argument 1 of make(address,uint64,bool,string)void is no address",
		strings.Replace(good, "true", "false", 1): "the creation would fail, so nothing is sent",
	} {
		toml(good, text)
		s.still(1, []string{want})
	}
	toml("create = ['make', 'x', 7, true, 'a b']", good)
	s.is(s.changes([]string{"vault created"})[0], "vault", 7+0+5)
}

// TestDeploySettings takes the answers from the project file, for one network
// and one contract before all.
func TestDeploySettings(t *testing.T) {
	s := newStage(t, 13, map[string]string{".algokit.toml": contractFile})
	s.vault(vault{name: "vault"}, 5)
	s.changes([]string{"vault created"})
	s.vault(vault{name: "vault", version: 1}, 5)
	for text, want := range map[string]string{
		"[project.deploy]\non_update = 'update'":                                                 "Update vault",
		"[project.deploy]\non_update = 'fail'\n[project.deploy.localnet]\non_update = 'replace'": "Delete vault",
		"[project.deploy]\non_update = 'replace'\n[project.deploy.localnet]\non_update = 'replace'\n[project.deploy.contracts.vault]\non_update = 'fail'": "Choose with --on-update",
		"[project.deploy]\non_update = 'replace'\n[project.deploy.testnet]\non_update = 'update'":                                                         "Delete vault",
		"[project.deploy]\non_update = 'maybe'": `"maybe" is not one of fail, append, replace, update`,
		"[project.deploy]\non_update = 1":       "on_update",
	} {
		s.write(map[string]string{".algokit.toml": contractFile + text + "\n"})
		s.still(1, []string{want})
	}
	s.write(map[string]string{".algokit.toml": contractFile})
	s.want(2, nil, []string{"Invalid value for '--on-update'"}, "project", "deploy", "localnet", "--on-update", "maybe")
	for _, id := range []string{"12abc", "0", "-1", "x"} {
		s.want(2, nil, []string{"Invalid value for '--app-id'"}, "project", "deploy", "localnet", "--app-id="+id)
	}
	s.want(2, nil, []string{"unknown flag: --dry-rum"}, "project", "deploy", "localnet", "--dry-rum")
	s.want(1, nil, []string{"no such file: ", ".env.other"}, "project", "deploy", "other")
	s.want(1, nil, []string{"there is no ALGOD_SERVER"}, "project", "deploy")
}

type answer struct {
	question string
	give     func() string
}

func typed(text string) func() string { return func() string { return text } }

// screen runs tealgokit in a terminal. It waits for each question before it
// types the answer, and returns all that the screen got.
func (s *stage) screen(answers []answer, args ...string) (code int, out string) {
	s.Helper()
	c := exec.Command(os.Args[0], args...)
	c.Env = append(s.env, "TERM=xterm")
	return s.play(c, 200, answers)
}

// terminal skips a test that needs one.
func terminal(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("NOT RUN: the package that makes a terminal for a test makes none on Windows")
	}
}

// play runs a program in a terminal of that width, as screen does.
func (s *stage) play(c *exec.Cmd, width uint16, answers []answer) (code int, out string) {
	s.Helper()
	terminal(s.T)
	args := c.Args[1:]
	c.Dir = s.dir
	screen, err := pty.StartWithSize(c, &pty.Winsize{Rows: 40, Cols: width})
	if err != nil {
		s.Fatal(err)
	}
	defer screen.Close()
	read := make(chan string)
	go func() {
		defer close(read)
		for part := make([]byte, 4096); ; {
			n, err := screen.Read(part)
			read <- string(part[:n])
			if err != nil {
				return
			}
		}
	}()
	limit := time.After(60 * time.Second)
	for {
		if len(answers) > 0 && strings.Contains(out, answers[0].question) {
			time.Sleep(200 * time.Millisecond)
			screen.WriteString(answers[0].give())
			answers = answers[1:]
		}
		select {
		case part, ok := <-read:
			if !ok {
				c.Wait()
				if len(answers) > 0 {
					s.Errorf("%q never asked %q:\n%s", args, answers[0].question, out)
				}
				return c.ProcessState.ExitCode(), out
			}
			out += part
			if strings.Contains(part, "\x1b[6n") { // where is the cursor: a terminal answers, else the program waits for 5 seconds
				screen.WriteString("\x1b[1;1R")
			}
		case <-limit:
			c.Process.Kill()
			s.Fatalf("%q does not end:\n%s", args, out)
		}
	}
}

// TestDeployAsks answers the questions at a terminal.
func TestDeployAsks(t *testing.T) {
	s := newStage(t, 13, map[string]string{".algokit.toml": contractFile})
	s.vault(vault{name: "vault"}, 5)
	s.set("DEPLOYER_MNEMONIC", "")
	words := s.words(s.owner)
	// A key that is typed does not show.
	code, out := s.screen([]answer{{"DEPLOYER_MNEMONIC", typed(words + "\r")}}, "project", "deploy", "localnet")
	if s.hidden("the screen", out); code != 0 || !strings.Contains(out, "vault: application ") {
		t.Fatal(code, out)
	}
	wrong := strings.Replace(words, " ", " hunter2 ", 1)
	code, out = s.screen([]answer{{"DEPLOYER_MNEMONIC", typed(wrong + "\r")}}, "project", "deploy", "localnet")
	if s.hidden("the screen", out); code != 1 || strings.Contains(out, "hunter2") {
		t.Error(code, out)
	}
	s.as(s.owner)
	s.vault(vault{name: "vault", version: 1}, 5)
	s.gate.Sent()
	update := []string{"project", "deploy", "localnet", "--on-update", "update"}
	if code, out = s.screen([]answer{{"Update vault, application", typed("n")}}, update...); code != 1 || s.gate.Sent() != 0 || !strings.Contains(out, "nothing was sent") {
		t.Error(code, out)
	}
	if code, out = s.screen([]answer{{"Update vault, application", typed("\r")}}, update...); code != 1 || s.gate.Sent() != 0 {
		t.Error("Enter alone is a yes:", code, out)
	}
	if code, out = s.screen([]answer{{"Update vault, application", typed("y")}}, update...); code != 0 || s.gate.Sent() != 1 {
		t.Error(code, out)
	}
	s.gate.Pretend("mainnet")
	s.public("mainnet")
	s.vault(vault{name: "other"}, 5)
	if code, out = s.screen([]answer{{"to MainNet as", typed("n")}}, "project", "deploy", "mainnet", "--", "other"); code != 1 || s.gate.Sent() != 0 {
		t.Error(code, out)
	}
	if code, _ = s.screen([]answer{{"to MainNet as", typed("y")}}, "project", "deploy", "mainnet", "--", "other"); code != 1 || s.gate.Sent() != 1 {
		t.Error("the yes does not count:", code)
	}

	// A question can wait while somebody else deploys.
	s.gate.Pretend("")
	s.vault(vault{name: "vault", version: 2}, 5)
	meantime := func() string {
		s.changes([]string{"vault updated"}, "--on-update", "update", "--yes", "--", "vault")
		return "y"
	}
	code, out = s.screen([]answer{{"Update vault, application", meantime}}, append(update, "--", "vault")...)
	if code != 1 || s.gate.Sent() != 0 || !strings.Contains(out, "changed on the network in the meantime") {
		t.Error(code, out)
	}
}

// TestDeployKeys takes the accounts from the key store.
func TestDeployKeys(t *testing.T) {
	s := newStage(t, 13, map[string]string{".algokit.toml": contractFile})
	s.vault(vault{name: "vault"}, 5)
	s.set("DEPLOYER_MNEMONIC", "")
	was := keys.System
	keys.System = keystest.File(filepath.Join(filepath.Dir(s.home), "keys.json"))
	defer func() { keys.System = was }()
	ring := keys.Open(filepath.Join(s.home, "config", "tealgokit"))
	s.words(s.owner)
	key, err := keys.FromPrivate(s.owner.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(ring.Add("me", key.Address(), key), ring.Add("watch", s.owner.Address, keys.Key{})); err != nil {
		t.Fatal(err)
	}
	poor := s.node.Account(t, 100_000)
	s.still(1, []string{"nobody: no such account"}, "--deployer", "nobody")
	s.still(1, []string{"missing DEPLOYER_MNEMONIC environment variable"}, "--ci")
	s.still(1, []string{"there is no terminal to ask"})
	s.changes([]string{"vault created"}, "--deployer", "me", "--ci")
	s.set("DEPLOYER_SENDER", poor.Address.String())
	s.still(1, []string{"needs the key of " + poor.Address.String()}, "--deployer", "me")
	// A dry run needs no key, only the address.
	s.still(1, []string{"has 0.1 ALGO and needs"}, "--dry-run")
	s.set("DEPLOYER_SENDER", s.owner.Address.String())
	s.still(0, []string{"stays as it is"}, "--dry-run")
	if text, err := os.ReadFile(filepath.Join(s.home, "config", "tealgokit", "accounts.toml")); err != nil {
		t.Error(err)
	} else {
		s.hidden("the settings", string(text))
	}
}

// deployers are the calls of project deploy with a command of the project, and
// their exit codes. AlgoKit gets the same calls.
var deployers = []struct {
	code int
	dir  string
	args string
	env  string // a variable
	runs int    // how often the command runs
}{
	{0, "one", "localnet", "", 1},
	{1, "one", "testnet --ci", "", 0}, // no key
	{0, "one", "testnet --ci", "DEPLOYER_MNEMONIC=words", 1},
	{0, "one", "testnet --non-interactive -- --x y", "DEPLOYER_MNEMONIC=words", 1},
	{0, "one", "testnet", "DEPLOYER_MNEMONIC=words", 1},
	{0, "one", "--ci", "DEPLOYER_MNEMONIC=words", 1},
	{1, "one", "mainnet", "DEPLOYER_MNEMONIC=words", 0}, // nobody to ask
	{0, "one", "mainnet --ci", "DEPLOYER_MNEMONIC=words", 1},
	{0, "one", "other --ci", "DEPLOYER_MNEMONIC=words", 1},
	{0, "one", "other --ci", "X_B=process", 1},
	{1, "one", "nowhere --ci", "DEPLOYER_MNEMONIC=words", 0},
	{1, "one", "localnet", "X_CODE=7", 1},
	{0, "one", "localnet a b", "", 1},
	{0, "one", "localnet -C './dump other'", "", 1},
	{0, "one", "localnet -c './dump other' -- z", "", 1},
	{1, "one", "localnet --command nosuchprogram", "", 0},
	{2, "one", "localnet -C ./dump -p one", "", 0},
	{0, "one", "localnet -p one", "", 1},
	{1, "one", "localnet -p two", "", 0},
	{2, "one", "localnet -P nodir", "", 0},
	{0, ".", "localnet -P one", "", 1},
	{1, "one", "localnet --deployer nobody", "", 0},
	{0, "space", "localnet", "", 2},
	{0, "space", "localnet -p b", "", 1},
	{1, "space", "localnet", "X_CODE=3", 1},
	{0, "space/projects/b", "localnet", "", 1},
}

func deployFiles() map[string]string {
	files := map[string]string{
		"one/.algokit.toml": "[project]\ntype = 'contract'\nname = 'one'\n[project.deploy]\ncommand = './dump \"a b\" $HOME'\nenvironment_secrets = ['DEPLOYER_MNEMONIC']\n" +
			"on_update = 'fail'\n[project.deploy.contracts.x]\nversion = '2'\n[project.deploy.localnet]\nenvironment_secrets = []\n[project.deploy.other]\ncommand = './dump theirs'\n",
		"one/.env":                       "X_A=general\nX_B=general\n",
		"one/.env.other":                 "X_B=other\nX_C='o t h e r'\nDEPLOYER_MNEMONIC=file\n",
		"one/.env.testnet":               "X_B=test\n",
		"space/.algokit.toml":            "[project]\ntype = 'workspace'\nprojects_root_path = 'projects'\n",
		"space/projects/f/x":             "",
		"space/projects/f/.algokit.toml": "[project]\ntype = 'frontend'\nname = 'f'\n",
	}
	for _, name := range []string{"a", "b"} {
		files["space/projects/"+name+"/.algokit.toml"] = "[project]\ntype = 'contract'\nname = '" + name + "'\n[project.deploy]\ncommand = './dump " + name + "'\n"
	}
	return files
}

// deployers makes all calls with a program and returns what each one ran.
func (b *bench) deployers(program string, first ...string) (dumps []string) {
	b.Helper()
	env := b.env
	defer func() { b.env = env }()
	for i, c := range deployers {
		words, err := shellquote.Split(c.args)
		if err != nil {
			b.Fatal(err)
		}
		file := filepath.Join(b.dir, fmt.Sprintf("dump%d", i))
		os.Remove(file)
		b.env = append(env[:len(env):len(env)], "DUMP="+file)
		if c.env != "" {
			b.env = append(b.env, c.env)
		}
		code, out, diag := b.start(program, c.dir, append(append(first, "project", "deploy"), words...)...)
		text, _ := os.ReadFile(file)
		if runs := strings.Count(string(text), plain(b.dir)+"/"); code != c.code || runs != c.runs {
			b.Errorf("%s: project deploy %s with %q: exit code %d and %d runs, want %d and %d\n%s%s", c.dir, c.args, c.env, code, runs, c.code, c.runs, out, diag)
		}
		dumps = append(dumps, string(text))
	}
	return dumps
}

func newDeployers(t *testing.T) *bench {
	b := newBench(t, deployFiles())
	for _, dir := range []string{"one", "space/projects/a", "space/projects/b"} {
		b.put(dir + "/dump")
	}
	return b
}

// TestDeployCommand runs the command of a project.
func TestDeployCommand(t *testing.T) {
	b := newDeployers(t)
	dumps := b.deployers(os.Args[0])
	aaa := strings.Repeat("a", 64)
	if want := plain(b.dir) + "/one\narg a b\narg $HOME\nALGOD_PORT=4001\nALGOD_SERVER=http://localhost\nALGOD_TOKEN=" + aaa +
		"\nINDEXER_PORT=8980\nINDEXER_SERVER=http://localhost\nINDEXER_TOKEN=" + aaa + "\nX_A=general\nX_B=general\n"; dumps[0] != want {
		t.Errorf("got\n%swant\n%s", dumps[0], want)
	}

	// What the environment has already comes before each file.
	for i, c := range deployers {
		if want := map[string]string{"X_B=process": "X_B=process", "": "X_B=general"}[c.env]; c.dir == "one" && c.runs > 0 && want != "" && !strings.Contains(dumps[i], "\n"+want+"\n") {
			t.Errorf("%s: no %s in\n%s", c.args, want, dumps[i])
		}
	}

	// The files of the project come before the defaults, unlike in AlgoKit 2.10.2.
	b.write(map[string]string{"one/.env.localnet": "ALGOD_SERVER=http://other\n"})
	b.env = append(b.env, "DUMP="+filepath.Join(b.dir, "dump"))
	if code, _, diag := b.start(os.Args[0], "one", "project", "deploy", "localnet"); code != 0 {
		t.Error(diag)
	}
	text, _ := os.ReadFile(filepath.Join(b.dir, "dump"))
	if !strings.Contains(string(text), "ALGOD_SERVER=http://other\n") {
		t.Error("the server of the project is not used:", string(text))
	}

	// Our own options never run it, least of all a dry run.
	os.Remove(filepath.Join(b.dir, "dump"))
	for _, option := range []string{"--dry-run", "--yes", "--on-update=append", "--on-schema-break=append", "--app-id=1", "--abandon"} {
		if code, _, diag := b.start(os.Args[0], "one", "project", "deploy", "localnet", option); code != 2 || !strings.Contains(diag, "is for the builds of a project, and one has a command that deploys") {
			t.Error(option, code, diag)
		}
	}
	if exists := b.tree(".")["dump"]; exists != "" {
		t.Error("the command ran:", exists)
	}

	// The key of the store goes to the command in a variable and nowhere else.
	was := keys.System
	keys.System = keystest.File(filepath.Join(filepath.Dir(b.home), "keys.json"))
	defer func() { keys.System = was }()
	s := &stage{bench: b}
	ring := keys.Open(filepath.Join(b.home, "config", "tealgokit"))
	variables := map[string]string{}
	for _, name := range []string{"deployer", "dispenser"} {
		account := crypto.GenerateAccount()
		variables[name] = s.words(account)
		key, err := keys.FromPrivate(account.PrivateKey)
		if err != nil {
			t.Fatal(err)
		}
		if err := ring.Add(name, key.Address(), key); err != nil {
			t.Fatal(err)
		}
	}
	code, out, diag := b.start(os.Args[0], "one", "-v", "project", "deploy", "testnet", "--deployer", "deployer", "--dispenser", "dispenser", "--ci")
	text, _ = os.ReadFile(filepath.Join(b.dir, "dump"))
	if code != 0 || !strings.Contains(string(text), "\nDEPLOYER_MNEMONIC="+variables["deployer"]+"\nDISPENSER_MNEMONIC="+variables["dispenser"]+"\n") {
		t.Error("the command does not get the keys:", code, diag)
	}
	if told := `gets the key of deployer, as 25 words in DEPLOYER_MNEMONIC: ./dump "a b"`; !strings.Contains(strings.ReplaceAll(diag, "'", `"`), told) || !strings.Contains(diag, "gets the key of dispenser, as 25 words in DISPENSER_MNEMONIC: ") {
		t.Errorf("no %s in\n%s", told, diag)
	}
	s.hidden("the output", out+diag)
	if lines, err := os.ReadFile(filepath.Join(b.dir, "dump.lines")); err == nil && strings.Contains(string(lines), "/one/dump ") {
		s.hidden("the arguments of a program", string(lines))
	} else if _, err := os.Stat("/proc/self/cmdline"); err == nil {
		t.Error("the arguments of the programs were not seen")
	}

	// A password manager can give it on the input.
	c := exec.Command(os.Args[0], "project", "deploy", "testnet")
	c.Dir, c.Env, c.Stdin = filepath.Join(b.dir, "one"), b.env, strings.NewReader(variables["deployer"]+"\n")
	if out, err := c.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	} else {
		s.hidden("the output", string(out))
	}
}

// TestAlgoKitDeploy makes the same calls to AlgoKit 2.10.2 and compares what the
// command gets.
func TestAlgoKitDeploy(t *testing.T) {
	algokit := os.Getenv("ALGOKIT")
	if algokit == "" {
		t.Skip("ALGOKIT is not set")
	}
	b := newDeployers(t)
	b.env = append(b.env, "PYTHON_KEYRING_BACKEND=keyring.backends.null.Keyring") // and not the one of whoever runs the tests
	ours, theirs := b.deployers(os.Args[0]), b.deployers(algokit, "--skip-version-check")
	for i, c := range deployers {
		if ours[i] != theirs[i] {
			t.Errorf("%s: project deploy %s with %q runs\n%sAlgoKit\n%s", c.dir, c.args, c.env, ours[i], theirs[i])
		}
	}
}

// TestDeployThroughAlgoKit has one project for both programs: its command is
// tealgokit itself. ALGOKIT is AlgoKit, or without it only tealgokit calls.
func TestDeployThroughAlgoKit(t *testing.T) {
	s := newStage(t, 13, map[string]string{".algokit.toml": contractFile + "[project.deploy]\ncommand = 'tealgokit project deploy --on-update append --'\nenvironment_secrets = ['DEPLOYER_MNEMONIC']\n[project.deploy.localnet]\non_schema_break = 'append'\n"})
	for _, name := range []string{"alpha", "beta"} {
		s.write(map[string]string{"contracts/" + name + ".go": vault{name: name}.source()})
	}
	s.compile(5)
	s.changes([]string{"alpha created"}, "--", "alpha")
	s.vault(vault{name: "alpha", version: 1}, 5)
	// The command of the project appends, and the call comes before it.
	s.still(1, []string{"Choose with --on-update"}, "--on-update", "fail", "--", "alpha")
	s.changes([]string{"alpha created", "beta created"})
	s.vault(vault{name: "alpha", version: 1, local: 1}, 5)
	s.still(0, []string{"alpha: create a second one", "beta: stays"}, "--dry-run")
	algokit := os.Getenv("ALGOKIT")
	if algokit == "" {
		t.Skip("ALGOKIT is not set")
	}
	// AlgoKit takes its own address of the network before that of the file.
	for _, line := range strings.Split(strings.TrimSpace(s.tree(".")[".env.localnet"]), "\n") {
		s.env = append(s.env, line)
	}
	s.env = append(s.env, "PYTHON_KEYRING_BACKEND=keyring.backends.null.Keyring")
	code, out, diag := s.start(algokit, "", "--skip-version-check", "project", "deploy", "localnet")
	s.hidden("the output of AlgoKit", out+diag)
	if code != 0 || !regexp.MustCompile(`alpha: application \d+ created`).MatchString(out+diag) || !strings.Contains(out+diag, "beta: stays as it is") {
		t.Error(code, out, diag)
	}
	// Before MainNet AlgoKit asks itself, and our question needs a yes too.
	s.write(map[string]string{".algokit.toml": contractFile + "[project.deploy]\ncommand = 'tealgokit project deploy --yes --'\n"})
	s.vault(vault{name: "gamma"}, 5)
	s.gate.Pretend("mainnet")
	s.public("mainnet")
	s.gate.Sent()
	for _, c := range []struct {
		sent int
		args []string
	}{{0, nil}, {1, []string{"--", "--yes"}}} {
		run := exec.Command(algokit, append([]string{"--skip-version-check", "project", "deploy", "mainnet"}, c.args...)...)
		run.Dir, run.Env, run.Stdin = s.dir, s.env, strings.NewReader("y\n")
		text, err := run.CombinedOutput()
		s.hidden("the output of AlgoKit", string(text))
		if n := s.gate.Sent(); err == nil || n != c.sent || strings.Contains(string(text), "to MainNet as") != (n == 0) {
			t.Errorf("%q: %v, sent %d\n%s", c.args, err, n, text)
		}
	}
}

// TestDeployDocker deploys to a local network of tealgokit with its KMD and its
// indexer, which makes a block every few seconds.
func TestDeployDocker(t *testing.T) {
	if os.Getenv("TEALGOKIT_DOCKER") == "" {
		t.Skip("TEALGOKIT_DOCKER is not set")
	}
	const project = "tealgokit_localnet_deploy"
	if out, err := exec.Command("docker", "ps", "--all", "--quiet", "--filter", "name=^tealgokit_localnet").Output(); err != nil || len(out) > 0 {
		t.Fatalf("there is a network of tealgokit already, see docker ps --all: %v", err)
	}
	b := newBench(t, map[string]string{".algokit.toml": contractFile, "contracts/vault.go": vault{name: "vault"}.source()})
	b.compose()
	t.Cleanup(func() { exec.Command("docker", "compose", "--project-name", project, "down", "--volumes").Run() })
	settings := localnet.Settings{AVM: 14, Offset: localnet.Offset()}
	b.want(0, nil, nil, "localnet", "start", "--name", "deploy", "--no-dev", "--port-offset", fmt.Sprint(settings.Offset))
	b.write(map[string]string{".env.localnet": "ALGOD_SERVER=" + settings.URL("algod") + "\nALGOD_PORT=\nINDEXER_SERVER=" + settings.URL("indexer") + "\nINDEXER_PORT=\n"})
	b.want(0, nil, nil, "compile", "-T", "FEE=5")
	deploy := func(want string, args ...string) string {
		t.Helper()
		out, _ := b.want(0, []string{want}, nil, append([]string{"project", "deploy", "localnet"}, args...)...)
		return out
	}
	deploy("makes the account DEPLOYER with 1,000 ALGO", "--dry-run")
	deploy("makes the account DEPLOYER with 1,000 ALGO", "--dry-run") // so the first one made nothing
	id := made.FindStringSubmatch(deploy("vault: application "))[2]
	deploy("vault: stays as it is, application " + id)
	b.write(map[string]string{"contracts/vault.go": vault{name: "vault", version: 1, pages: 1, global: 3}.source()})
	b.want(0, nil, nil, "compile", "-T", "FEE=5")
	deploy("vault: application "+id+" updated", "--on-schema-break", "update", "--yes")
	b.write(map[string]string{"contracts/vault.go": vault{name: "vault", version: 2, local: 1}.source()})
	b.want(0, nil, nil, "compile", "-T", "FEE=5")
	next := made.FindStringSubmatch(deploy("created in place of "+id, "--on-schema-break", "replace", "--yes"))[2]
	deploy("vault: stays as it is, application " + next)
	if keep := os.Getenv("TEALGOKIT_KEEP"); keep != "" { // to look at it by hand
		t.Log(settings.URL("algod"), settings.URL("indexer"), next, b.dir)
		time.Sleep(10 * time.Minute)
	}
}

// TestDeployTemplate deploys the project that init makes. With ALGOKIT it does
// so through AlgoKit too.
func TestDeployTemplate(t *testing.T) {
	s := newStage(t, 13, nil)
	env := s.tree(".")[".env.localnet"]
	s.want(0, nil, nil, "init", "-n", "shop", "--defaults", "--no-workspace", "--no-git", "--no-bootstrap")
	s.write(map[string]string{"shop/.env.localnet": env, "shop/.env": "A=1\n", "shop/.env.template": "A=\n"})
	s.dir = filepath.Join(s.dir, "shop")
	s.git("", "init", "--quiet")
	if files := s.git("", "status", "--short", "--untracked-files=all"); strings.Contains(strings.ReplaceAll(files, ".env.template", ""), ".env") || !strings.Contains(files, ".env.template") {
		t.Error("Git takes the environment files:", files)
	}
	s.want(0, nil, nil, "project", "run", "build")
	id := s.changes([]string{"savings created"})[0]
	s.still(0, []string{fmt.Sprintf("savings: stays as it is, application %d", id)})
	// The first steps of the README, with a small deposit. All of it comes back.
	call := func(want string, args ...string) {
		t.Helper()
		s.want(0, []string{"result  " + want + "\n"}, nil, append([]string{"project", "call"}, args...)...)
	}
	call("81100", "deposit", "--pay", "0.2")
	call("131100", "deposit", "--pay", "0.05")
	call("0", "withdraw", "131100")
	call("31100", "deposit", "--pay", "0.05")
	if algokit := os.Getenv("ALGOKIT"); algokit != "" {
		s.env = append(append(s.env, strings.Fields(env)...), "PYTHON_KEYRING_BACKEND=keyring.backends.null.Keyring")
		code, out, diag := s.start(algokit, "", "--skip-version-check", "project", "deploy", "localnet")
		if s.hidden("the output of AlgoKit", out+diag); code != 0 || !strings.Contains(out+diag, "savings: stays as it is") {
			t.Error(code, out, diag)
		}
	}
}

// TestDeployTogether has what only shows with several contracts, or with one
// that is large.
func TestDeployTogether(t *testing.T) {
	versions(t, func(t *testing.T, version int) {
		s := newStage(t, version, map[string]string{".algokit.toml": contractFile})
		s.vault(vault{name: "alpha"}, 5)
		s.vault(vault{name: "beta"}, 5)

		// The funds are enough for each of them, but not for both.
		s.owner = s.node.Account(t, 400_000)
		s.as(s.owner)
		s.still(1, []string{"alpha: create", "beta: " + s.owner.Address.String() + " has 0.4 ALGO and needs 0.059 ALGO more", "nothing was sent, because 1 of 2 contracts cannot go on"})
		s.changes([]string{"alpha created"}, "--", "alpha")

		// One that cannot go on stops the others too.
		s.owner = s.node.Account(t, 100_000_000)
		s.as(s.owner)
		s.changes([]string{"alpha created"}, "--", "alpha")
		s.vault(vault{name: "alpha", version: 1}, 5)
		s.still(1, []string{"beta: create", "Choose with --on-update", "nothing was sent, because 1 of 2 contracts cannot go on"})
		s.changes([]string{"alpha updated", "beta created"}, "--on-update", "update", "--yes")

		// Program bytes over 8,192 have a fee of their own.
		s.vault(vault{name: "large", big: true, pages: 4}, 5)
		out := s.still(0, []string{"large: create"}, "--dry-run", "--", "large")
		var program, clear, fee int
		m := regexp.MustCompile(`programs +(\d+) and (\d+) bytes`).FindStringSubmatch(out)
		if m == nil {
			t.Fatal(out)
		}
		program, _ = strconv.Atoi(m[1])
		clear, _ = strconv.Atoi(m[2])
		if fee = 1000 + (program+clear-8192+9)/10; program+clear <= 8192 || !strings.Contains(out, fmt.Sprintf("0.%06d ALGO of fees", fee)) {
			t.Error("the fee is not", fee, out)
		}
		id := s.changes([]string{"large created"}, "--", "large")[0]
		s.vault(vault{name: "large", big: true, pages: 4, version: 1}, 5)
		s.changes([]string{"large updated"}, "--on-update", "update", "--yes", "--", "large")
		s.vault(vault{name: "large", big: true, pages: 4, version: 2}, 5)
		s.changes([]string{fmt.Sprintf("large created in place of %d", id)}, "--on-update", "replace", "--yes", "--", "large")
	})
}

// TestDeployAgain deletes an application without tealgokit. The lease of its
// creation is still there for 100 rounds, and it must not stop a new one. This
// was seen on TestNet.
func TestDeployAgain(t *testing.T) {
	versions(t, func(t *testing.T, version int) {
		s := newStage(t, version, map[string]string{".algokit.toml": contractFile})
		s.vault(vault{name: "vault"}, 5)
		s.vault(vault{name: "other"}, 5)
		remove := func(id uint64) {
			t.Helper()
			sp, err := s.node.Algod.SuggestedParams().Do(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			tx, err := transaction.MakeApplicationDeleteTx(id, nil, nil, nil, nil, sp, s.owner.Address, nil, types.Digest{}, [32]byte{}, types.Address{})
			if err != nil {
				t.Fatal(err)
			}
			s.node.Execute(t, transaction.TransactionWithSigner{Txn: tx, Signer: transaction.BasicAccountTransactionSigner{Account: s.owner}})
		}
		for i := range 4 {
			if i == 2 { // from here on the account has another application
				s.changes([]string{"other created"}, "--", "other")
			}
			id := s.changes([]string{"vault created"}, "--", "vault")[0]
			s.still(0, []string{fmt.Sprintf("stays as it is, application %d", id)}, "--", "vault")
			remove(id)
		}
		s.changes([]string{"vault created"}, "--", "vault")
	})
}
