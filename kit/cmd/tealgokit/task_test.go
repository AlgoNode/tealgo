package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/mnemonic"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
	"github.com/creack/pty"
	"github.com/ipfs/go-cid"
	"github.com/multiformats/go-multihash"

	"github.com/AlgoNode/tealgo/kit/internal/ipfs"
	"github.com/AlgoNode/tealgo/kit/internal/nfd"
)

// No test asks the real services: without an address of a test there is none.
func init() {
	nfd.API = cmp.Or(os.Getenv("TEALGOKIT_TEST_NFD"), "http://127.0.0.1:1")
	ipfs.API = cmp.Or(os.Getenv("TEALGOKIT_TEST_PINATA"), "http://127.0.0.1:1")
}

// tasks is a stage where every network is the node of the test, and its gate
// says which one it is. After each call it looks for keys in all that was seen.
type tasks struct {
	*stage
	alice, bob crypto.Account
}

func newTasks(t *testing.T) *tasks { return tasksOn(t, 14) }

func tasksOn(t *testing.T, version int) *tasks {
	s := &tasks{stage: newStage(t, version, nil)}
	s.set("DEPLOYER_MNEMONIC", "")
	for _, name := range []string{"testnet", "mainnet"} {
		s.write(map[string]string{".env." + name: "ALGOD_SERVER=" + s.gate.URL + "\nALGOD_TOKEN=" + s.node.Token + "\nINDEXER_SERVER=\n"})
	}
	s.alice, s.bob = s.node.Account(t, 100_000_000), s.node.Account(t, 10_000_000)
	s.store("alice", s.alice)
	s.store("bob", s.bob)
	return s
}

// store adds an alias with its key, which comes from the input.
func (s *tasks) store(name string, a crypto.Account) {
	s.Helper()
	code, out, diag := s.input(s.words(a)+"\n", "task", "wallet", "add", name, "-a", a.Address.String(), "-m")
	if code != 0 || !strings.Contains(out, "Alias '"+name+"' added successfully.") {
		s.Fatal(code, out, diag)
	}
}

// input runs tealgokit with a text on its input.
func (s *stage) input(text string, args ...string) (code int, out, diag string) {
	s.Helper()
	c := exec.Command(os.Args[0], args...)
	var stdout, stderr bytes.Buffer
	c.Dir, c.Env, c.Stdin, c.Stdout, c.Stderr = s.dir, s.env, strings.NewReader(text), &stdout, &stderr
	if err := c.Run(); c.ProcessState == nil {
		s.Fatal(err)
	}
	s.hidden("the output of "+strings.Join(args, " "), stdout.String()+stderr.String())
	return c.ProcessState.ExitCode(), stdout.String(), stderr.String()
}

// task runs one and checks its exit code, its texts and how many groups it sent.
func (s *tasks) task(code, sent int, parts []string, args ...string) (out, diag string) {
	s.Helper()
	s.gate.Sent()
	got, out, diag := s.input("", append([]string{"task"}, args...)...)
	if n := s.gate.Sent(); got != code || n != sent {
		s.Errorf("task %q: exit code %d and %d groups, want %d and %d\n%s%s", args, got, n, code, sent, out, diag)
	}
	for _, part := range parts {
		if !strings.Contains(out+diag, part) {
			s.Errorf("task %q: no %q in\n%s%s", args, part, out, diag)
		}
	}
	return out, diag
}

func (s *tasks) params() types.SuggestedParams {
	s.Helper()
	sp, err := s.node.Algod.SuggestedParams().Do(context.Background())
	if err != nil {
		s.Fatal(err)
	}
	return sp
}

func (s *tasks) pay(from crypto.Account, to types.Address, amount uint64, change func(*types.Transaction)) types.Transaction {
	s.Helper()
	tx, err := transaction.MakePaymentTxn(from.Address.String(), to.String(), amount, nil, "", s.params())
	if err != nil {
		s.Fatal(err)
	}
	if change != nil {
		change(&tx)
	}
	return tx
}

func (s *tasks) sent(from crypto.Account, tx types.Transaction) {
	s.Helper()
	_, data, err := crypto.SignTransaction(from.PrivateKey, tx)
	if err == nil {
		_, err = s.node.Algod.SendRawTransaction(data).Do(context.Background())
	}
	if err != nil {
		s.Fatal(err)
	}
}

func unsigned(all ...types.Transaction) (data string) {
	for _, tx := range all {
		data += string(msgpack.Encode(types.SignedTxn{Txn: tx}))
	}
	return data
}

func b64(data string) string { return base64.StdEncoding.EncodeToString([]byte(data)) }

const nobody = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAY5HFKQ"

// pasted is a text as a terminal gives it when it comes from the clipboard.
func pasted(text string) string { return "\x1b[200~" + text + "\x1b[201~" }

// TestTaskWallet compares the texts with those of AlgoKit 2.10.2, read once.
func TestTaskWallet(t *testing.T) {
	s := &tasks{stage: &stage{bench: newBench(t, nil)}}
	a, b := crypto.GenerateAccount(), crypto.GenerateAccount()
	at := a.Address.String()
	s.want(0, []string{"wallet", "send", "sign", "transfer", "opt-in", "opt-out", "mint", "ipfs", "nfd-lookup", "vanity-address", "analyze"}, nil, "task")
	s.want(0, []string{"You don't have any aliases stored yet. Create one using `tealgokit task wallet add`."}, nil, "task", "wallet", "list")
	for _, c := range []struct {
		code int
		want string
		args string
	}{
		{2, "No such command 'nope'.", "nope"}, {2, "Missing argument 'ALIAS_NAME'.", "add"}, {2, "Missing option '--address' / '-a'.", "add x"},
		{2, "unexpected extra argument (y)", "add x y -a " + at}, {1, "`nope` is an invalid account address", "add x -a nope"},
		{1, "invalid account address", "add x -a " + at[:57] + "7"}, {1, "a name has 1 to 50 letters", "add a/b -a " + at},
		{2, "Missing argument 'ALIAS'.", "get"}, {1, "Alias `x` does not exist.", "get x"}, {1, "Alias `x` does not exist.", "remove x -f"},
		{0, "No aliases available to reset.", "reset"}, {0, "No aliases available to reset.", "reset -f"},
	} {
		s.want(c.code, nil, nil, append([]string{"task", "wallet"}, strings.Fields(c.args)...)...)
		if _, out, diag := s.kit(append([]string{"task", "wallet"}, strings.Fields(c.args)...)...); !strings.Contains(out+diag, c.want) {
			t.Errorf("%s: no %q in\n%s%s", c.args, c.want, out, diag)
		}
	}
	s.want(0, []string{"Alias 'watch' added successfully.\n"}, nil, "task", "wallet", "add", "watch", "-a", at)
	s.want(0, []string{"Address for alias `watch`: " + at + "\n"}, nil, "task", "wallet", "get", "watch")
	s.store("mine", a)
	s.want(0, []string{"Address for alias `mine`: " + at + " (with its private key)\n"}, nil, "task", "wallet", "get", "mine")

	// A mnemonic with a mistake, or of another account, stores nothing.
	words := s.words(b)
	// The checksum has 11 bits, so one other word in 2,048 fits by chance.
	broken := ""
	for _, word := range []string{"abandon", "ability", "able"} {
		if broken = word + words[strings.Index(words, " "):]; !strings.HasPrefix(words, word+" ") {
			if _, err := mnemonic.ToPrivateKey(broken); err != nil {
				break
			}
		}
	}
	for text, want := range map[string]string{
		words + "\n":                             "this mnemonic is that of " + b.Address.String(),
		strings.Replace(words, " ", " zzzz ", 1): "a mnemonic has 25 words, and this has 26",
		broken:                                   "this is no mnemonic of an account",
		"":                                       "there is no terminal to ask",
	} {
		code, out, diag := s.input(text, "task", "wallet", "add", "other", "-m", "-a", at)
		if code != 1 || !strings.Contains(diag, want) || strings.Contains(out+diag, "zzzz") {
			t.Errorf("%s: %d %s%s", want, code, out, diag)
		}
	}
	// An alias is only replaced with a yes.
	s.want(1, nil, []string{"nobody could answer", "--force", "Alias mine exists", "The key of " + at + " leaves the key store"}, "task", "wallet", "add", "mine", "-a", b.Address.String())
	s.want(0, []string{at + " (with"}, nil, "task", "wallet", "get", "mine")
	s.want(0, []string{"added successfully"}, nil, "task", "wallet", "add", "mine", "-f", "-a", b.Address.String())
	s.want(0, []string{b.Address.String() + "\n"}, nil, "task", "wallet", "get", "mine")
	s.store("mine2", a)

	out, _ := s.want(0, nil, nil, "task", "wallet", "list")
	want := fmt.Sprintf(`[
  {
    "alias": "mine",
    "address": "%s",
    "has_private_key": false
  },
  {
    "alias": "mine2",
    "address": "%s",
    "has_private_key": true
  },
  {
    "alias": "watch",
    "address": "%s",
    "has_private_key": true
  }
]
`, b.Address, at, at)
	if out != want {
		t.Errorf("%s, want %s", out, want)
	}
	for name, text := range s.tree("../home") {
		s.hidden(name, text)
	}
	s.want(1, nil, []string{"nobody could answer", "Remove the alias mine2?"}, "task", "wallet", "remove", "mine2")
	s.want(0, []string{"Alias `mine2` removed successfully.\n"}, nil, "task", "wallet", "remove", "mine2", "-f")
	s.want(1, nil, []string{"Remove all 2 aliases?"}, "task", "wallet", "reset")
	s.want(0, []string{"All aliases have been cleared.\n"}, nil, "task", "wallet", "reset", "-f")
	if text := s.tree("..")["keys.json"]; text != "{}" {
		t.Error("the key store still has something:", len(text))
	}
	// The key does not show while it is typed, also if the output goes elsewhere.
	code, seen := s.screen([]answer{{"Mnemonic", typed(pasted(s.words(a)) + "\r")}}, "task", "wallet", "add", "typed", "-m", "-a", at)
	if s.hidden("the screen", seen); code != 0 || !strings.Contains(seen, "added successfully") {
		t.Error(code, seen)
	}
	for _, c := range []struct {
		keys string
		want int
	}{{"n", 1}, {"\r", 1}, {"\x03", 1}, {"y", 0}} {
		if code, seen := s.screen([]answer{{"Remove the alias typed?", typed(c.keys)}}, "task", "wallet", "remove", "typed"); code != c.want {
			t.Errorf("%q: %d %s", c.keys, code, seen)
		}
		s.want(c.want^1, nil, nil, "task", "wallet", "get", "typed")
	}
}

// seenWords reports whether a text has a word with its number, or two words that
// follow each other.
func seenWords(words, text string) bool {
	all := strings.Fields(words)
	for i, word := range all {
		if strings.Contains(text, fmt.Sprintf("%2d %s", i+1, word)) || i > 0 && regexp.MustCompile(`\b`+all[i-1]+`\W+`+word+`\b`).MatchString(text) {
			return true
		}
	}
	return false
}

// TestTaskBackup reads the terminal: the words are on it only after a yes, and
// only until a key.
func TestTaskBackup(t *testing.T) {
	terminal(t)
	s := &tasks{stage: &stage{bench: newBench(t, nil)}}
	a, b := crypto.GenerateAccount(), crypto.GenerateAccount()
	words, at := s.words(a), a.Address.String()
	s.store("mine", a)
	s.want(0, nil, nil, "task", "wallet", "add", "watch", "-a", b.Address.String())
	const asks, shown = "Show the words of mine now?", "Press a key to remove them."
	run := func(term string, width uint16, script string, answers ...answer) (int, string) {
		t.Helper()
		c := exec.Command("sh", "-c", script)
		c.Env = append(s.env, "TERM="+term, "KIT="+os.Args[0])
		return s.play(c, width, answers)
	}
	key := func() string { time.Sleep(600 * time.Millisecond); return " " }

	// All words, in order, on a screen that goes away with them. What comes
	// before and after stays on the first one.
	for _, script := range []string{`"$KIT" task wallet backup mine`, `"$KIT" -v task wallet backup mine 2>log`} {
		code, out := run("xterm", 80, script, answer{asks, typed("y")}, answer{shown, key})
		before, rest, _ := strings.Cut(out, "\x1b[?1049h")
		page, after, left := strings.Cut(rest, "\x1b[?1049l")
		var numbered []string
		for _, m := range regexp.MustCompile(`(\d+) ([a-z]+) `).FindAllStringSubmatch(page, -1) {
			if numbered = append(numbered, m[2]); m[1] != fmt.Sprint(len(numbered)) {
				t.Error("not in order:", m[1])
			}
		}
		if code != 0 || !left || strings.Join(numbered, " ") != words {
			t.Errorf("%s: exit code %d, %d words", script, code, len(numbered))
		}
		if seenWords(words, before+after) || seenWords(words, s.tree("")["log"]) {
			t.Error(script, ": words are elsewhere too")
		}
		address, warning, question := strings.Index(before, "mine: "+at), strings.Index(before, "Whoever sees the 25 words owns the account"), strings.Index(before, asks)
		if address < 0 || warning < address || question < warning || !strings.Contains(before, "If the account was rekeyed") {
			t.Error("not said before:", before)
		}
	}
	// A terminal without a second screen erases them where they are, and says so.
	for _, env := range []string{"", "STY=1 "} {
		term := map[bool]string{true: "vt100", false: "xterm"}[env == ""]
		code, out := run(term, 80, env+`"$KIT" task wallet backup mine`, answer{asks, typed("y")}, answer{shown, key})
		before, _, _ := strings.Cut(out, asks)
		page, erased, cleared := strings.Cut(out, shown)
		if code != 0 || strings.Contains(out, "1049") || !strings.Contains(before, "This terminal has no second screen") || !seenWords(words, page) || !cleared || !regexp.MustCompile(`\x1b\[\d+A[^a-z]*\x1b\[J`).MatchString(erased) || seenWords(words, erased) {
			t.Errorf("%s %d %q", term, code, out)
		}
	}
	// Whoever does not say yes sees nothing.
	for _, keys := range []string{"\r", "n", "\x03", " \r"} {
		if code, out := run("xterm", 80, `"$KIT" task wallet backup mine`, answer{asks, typed(keys)}); code != 1 || !strings.Contains(out, "nothing was shown") || seenWords(words, out) {
			t.Errorf("%q: %d %s", keys, code, out)
		}
	}
	// No file, no pipe and no option. The question does not come either.
	for script, want := range map[string]string{
		`"$KIT" task wallet backup mine | cat`:      "shown only on a terminal",
		`"$KIT" -v task wallet backup mine >file`:   "shown only on a terminal",
		`echo y | "$KIT" task wallet backup mine`:   "shown only on a terminal",
		`"$KIT" task wallet backup mine </dev/null`: "shown only on a terminal",
		`CI=1 "$KIT" task wallet backup mine`:       "with the variable CI",
		`"$KIT" task wallet backup mine --yes`:      "unknown flag: --yes",
		`"$KIT" task wallet backup mine --force`:    "unknown flag: --force",
		`"$KIT" task wallet backup mine -f`:         "unknown shorthand flag: 'f'",
		`"$KIT" task wallet backup watch`:           "the alias watch has only an address, " + b.Address.String() + ", and no private key",
		`"$KIT" task wallet backup nobody`:          "Alias `nobody` does not exist.",
		`"$KIT" task wallet backup`:                 "Missing argument 'ALIAS'.",
	} {
		code, out := run("xterm", 200, script+` && echo went well`)
		if !strings.Contains(out, want) || strings.Contains(out, asks) || seenWords(words, out+s.tree("")["file"]) || !strings.HasSuffix(script, "cat") && code == 0 {
			t.Errorf("%s: %d %s", script, code, out)
		}
	}
	code, out := run("xterm", 200, `"$KIT" task wallet backup watch`)
	if code != 1 || !strings.Contains(out, "make a backup of the alias that has its new key") {
		t.Error(code, out)
	}
	// A window that cuts a word off shows none.
	code, out = run("xterm", 50, `"$KIT" task wallet backup mine`, answer{asks, typed("y")}, answer{"Make the window larger", key})
	if code != 1 || !strings.Contains(out, "too small for the words") || seenWords(words, out) {
		t.Error(code, out)
	}
	// A signal erases them too.
	for _, term := range []string{"xterm", "vt100"} {
		c := exec.Command(os.Args[0], "task", "wallet", "backup", "mine")
		c.Env = append(s.env, "TERM="+term)
		_, out := s.play(c, 80, []answer{{asks, typed("y")}, {shown, func() string { c.Process.Signal(syscall.SIGTERM); return "" }}})
		if _, after, _ := strings.Cut(out, shown); !strings.Contains(after, "\x1b[J") {
			t.Errorf("%s: the words stay after a signal: %q", term, after)
		}
	}
	// A key store that has another key for the address shows nothing.
	store := s.tree("..")["keys.json"]
	other := base64.StdEncoding.EncodeToString(b.PrivateKey.Seed())
	wrong := regexp.MustCompile(`"`+at+`":"[^"]+"`).ReplaceAllString(store, `"`+at+`":"`+other+`"`)
	if err := os.WriteFile(filepath.Join(s.dir, "..", "keys.json"), []byte(wrong), 0o600); err != nil || wrong == store {
		t.Fatal(err)
	}
	if code, out := run("xterm", 200, `"$KIT" task wallet backup mine`); code != 1 || seenWords(s.words(b), out) {
		t.Error(code, out)
	}
}

// TestTaskSign reads the terminal: what it shows is what is signed.
func TestTaskSign(t *testing.T) {
	s := newTasks(t)
	bob := s.bob.Address.String()
	plain := s.pay(s.alice, s.bob.Address, 1_500_000, func(tx *types.Transaction) { tx.Note = []byte("rent\x1b[2J") })
	call := []string{"task", "sign", "-a", "alice", "-t", b64(unsigned(plain))}

	code, seen := s.screen([]answer{{"Sign this as", typed("y")}}, call...)
	s.hidden("the screen", seen)
	for _, want := range []string{"1.500000 ALGO", bob + " (bob)", s.alice.Address.String() + " (alice)", "0.001000 ALGO", `"rent\x1b[2J"`, crypto.GetTxID(plain), "unknown, with the genesis"} {
		if !strings.Contains(seen, want) {
			t.Errorf("no %q on the screen:\n%s", want, seen)
		}
	}
	_, want, err := crypto.SignTransaction(s.alice.PrivateKey, plain)
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 || !strings.Contains(seen, b64(string(want))) {
		t.Error("not the signature of the transaction that was shown", code)
	}
	if code, seen = s.screen([]answer{{"Sign this as", typed("\r")}}, call...); code != 1 || strings.Contains(seen, "content") {
		t.Error("Enter alone is a yes", code, seen)
	}
	s.task(1, 0, []string{"nobody could answer", "--force"}, call[1:]...)
	out, _ := s.task(0, 0, nil, append(call[1:], "--force")...)
	if wanted := fmt.Sprintf("[\n  {\n    \"transaction_id\": %q,\n    \"content\": %q\n  }\n]\n", crypto.GetTxID(plain), b64(string(want))); out != wanted {
		t.Errorf("%s, want %s", out, wanted)
	}

	// The public networks are known by their genesis.
	public := plain
	raw, _ := base64.StdEncoding.DecodeString("wGHE2Pwdvd7S12BL5FaOP20EGYesN73ktiC1qzkkit8=")
	copy(public.GenesisHash[:], raw)
	s.task(1, 0, []string{"network          MainNet\n"}, "sign", "-a", "alice", "-t", b64(unsigned(public)))

	// To close or to rekey needs an option of its own, also with --force.
	danger := []struct {
		option, line string
		change       func(*types.Transaction)
	}{
		{"--allow-close", "CLOSES THE ACCOUNT " + s.alice.Address.String() + " (alice): all that is left goes to " + bob, func(tx *types.Transaction) { tx.CloseRemainderTo = s.bob.Address }},
		{"--allow-rekey", "REKEY: from then on only " + bob + " (bob) can sign for " + s.alice.Address.String(), func(tx *types.Transaction) { tx.RekeyTo = s.bob.Address }},
		{"--allow-close", "CLOSES THE HOLDING of asset 77", func(tx *types.Transaction) {
			tx.Type, tx.PaymentTxnFields = types.AssetTransferTx, types.PaymentTxnFields{}
			tx.XferAsset, tx.AssetCloseTo = 77, s.bob.Address
		}},
	}
	for _, d := range danger {
		text := b64(unsigned(s.pay(s.alice, s.bob.Address, 0, d.change)))
		out, _ := s.task(1, 0, []string{d.line, "say " + d.option}, "sign", "-a", "alice", "-t", text, "--force")
		if out != "" {
			t.Error("it was signed:", out)
		}
		other := map[string]string{"--allow-close": "--allow-rekey", "--allow-rekey": "--allow-close"}[d.option]
		s.task(1, 0, []string{"say " + d.option}, "sign", "-a", "alice", "-t", text, "--force", other)
		s.task(1, 0, []string{"nobody could answer", d.line}, "sign", "-a", "alice", "-t", text, d.option)
		s.task(0, 0, []string{d.line, "content"}, "sign", "-a", "alice", "-t", text, "--force", d.option)
	}

	// Files with several transactions, and what is no such file.
	two := []types.Transaction{plain, s.pay(s.alice, s.bob.Address, 2, nil)}
	s.write(map[string]string{"two.txn": unsigned(two...), "bad.txn": unsigned(plain)[1:], "empty.txn": ""})
	s.task(0, 0, []string{"Transaction 2 of 2", "Signed transaction written to " + filepath.Join(s.dir, "two.stxn")}, "sign", "-a", "alice", "-f", "two.txn", "-o", "two.stxn", "--force")
	_, second, _ := crypto.SignTransaction(s.alice.PrivateKey, two[1])
	if got := s.tree("")["two.stxn"]; got != string(want)+string(second) {
		t.Error("another file")
	}
	for _, c := range []struct {
		code int
		want string
		args []string
	}{
		{2, "Missing option '--account' / '-a'.", []string{"-t", "x"}}, {1, "name a file with --file", []string{"-a", "alice"}},
		{2, "mutually exclusive", []string{"-a", "alice", "-t", "x", "-f", "two.txn"}}, {1, "not in base64", []string{"-a", "alice", "-t", "%"}},
		{1, "no transactions in the encoding", []string{"-a", "alice", "-t", "eHh4"}}, {2, "Invalid value for '--file'", []string{"-a", "alice", "-f", "none.txn"}},
		{1, "no transactions in the encoding", []string{"-a", "alice", "-f", "bad.txn"}}, {1, "no transactions in the encoding", []string{"-a", "alice", "-f", "empty.txn"}},
		{1, "has a signature already", []string{"-a", "alice", "-f", "two.stxn"}}, {1, "no address and no alias", []string{"-a", "carol", "-f", "two.txn"}},
	} {
		s.task(c.code, 0, []string{c.want}, append(append([]string{"sign"}, c.args...), "--force")...)
	}
	s.want(0, nil, nil, "task", "wallet", "add", "watch", "-a", crypto.GenerateAccount().Address.String())
	s.task(1, 0, []string{"the alias watch has no private key"}, "sign", "-a", "watch", "-f", "two.txn", "--force")
	s.task(0, 0, []string{"Transaction 1 is from " + s.alice.Address.String(), "only if it was rekeyed"}, "sign", "-a", "bob", "-f", "two.txn", "--force")

	// An address without an alias asks for the mnemonic, and wants the right one.
	c := crypto.GenerateAccount()
	mine := unsigned(s.pay(c, s.bob.Address, 1, nil))
	if code, out, diag := s.input(s.words(c), "task", "sign", "-a", c.Address.String(), "-t", b64(mine), "--force"); code != 0 || !strings.Contains(out, "content") {
		t.Error(code, out, diag)
	}
	if code, out, diag := s.input(s.words(s.bob), "task", "sign", "-a", c.Address.String(), "-t", b64(mine), "--force"); code != 1 || !strings.Contains(diag, "this mnemonic is that of "+bob) {
		t.Error(code, out, diag)
	}
}

func TestTaskSend(t *testing.T) {
	s := newTasks(t)
	first, second := s.pay(s.alice, s.bob.Address, 11, nil), s.pay(s.alice, s.bob.Address, 12, nil)
	s.write(map[string]string{"two.txn": unsigned(first, second)})
	s.task(0, 0, nil, "sign", "-a", "alice", "-f", "two.txn", "-o", "two.stxn", "--force")
	before := s.node.Balance(t, s.bob.Address)
	s.task(0, 2, []string{"Sending 2/2", "successfully sent with txid: " + crypto.GetTxID(first), "https://lora.algokit.io/localnet/transaction/" + crypto.GetTxID(second)}, "send", "-f", "two.stxn")
	if got := s.node.Balance(t, s.bob.Address); got != before+23 {
		t.Error("bob got", got-before)
	}
	s.task(1, 1, []string{"already in ledger"}, "send", "-f", "two.stxn")

	// One call signs, the other one sends. A group arrives as a whole.
	group, err := transaction.AssignGroupID([]types.Transaction{s.pay(s.alice, s.bob.Address, 21, nil), s.pay(s.alice, s.bob.Address, 1<<60, nil)}, "")
	if err != nil {
		t.Fatal(err)
	}
	good, err := transaction.AssignGroupID([]types.Transaction{s.pay(s.alice, s.bob.Address, 21, nil), s.pay(s.alice, s.bob.Address, 22, nil)}, "")
	if err != nil {
		t.Fatal(err)
	}
	sign := func(all ...types.Transaction) string {
		out, _ := s.task(0, 0, nil, "sign", "-a", "alice", "-t", b64(unsigned(all...)), "--force")
		return out
	}
	pipe := func(text string, code, sent int, want string, args ...string) {
		t.Helper()
		s.gate.Sent()
		got, out, diag := s.input(text, append([]string{"task", "send"}, args...)...)
		if n := s.gate.Sent(); got != code || n != sent || !strings.Contains(out+diag, want) {
			t.Errorf("%d and %d groups, want %d, %d and %s\n%s%s", got, n, code, sent, want, out, diag)
		}
	}
	before = s.node.Balance(t, s.bob.Address)
	pipe(sign(group...), 1, 1, "overspend")
	pipe(sign(good...), 0, 1, "successfully sent with txid: "+crypto.GetTxID(good[1]))
	if got := s.node.Balance(t, s.bob.Address); got != before+43 {
		t.Error("bob got", got-before)
	}
	pipe(sign(good[1]), 1, 0, "not complete")
	pipe(sign(good[1], good[0]), 1, 0, "not complete")
	pipe("[]", 1, 0, "not the output of tealgokit task sign")
	pipe("", 1, 0, "not the output of tealgokit task sign")
	pipe(`[{"content":"%"}]`, 1, 0, "not in base64")
	pipe(sign(first), 1, 0, "Look at ALGOD_SERVER", "-n", "testnet") // the gate says that it is none

	// A signature for another transaction does not even go to the node.
	_, data, err := crypto.SignTransaction(s.alice.PrivateKey, first)
	if err != nil {
		t.Fatal(err)
	}
	var one types.SignedTxn
	if err := msgpack.Decode(data, &one); err != nil {
		t.Fatal(err)
	}
	one.Txn.Amount++
	pipe(fmt.Sprintf(`[{"content":%q}]`, b64(string(msgpack.Encode(one)))), 1, 0, "transaction 1: the signature is not that of "+s.alice.Address.String()+" for this transaction. Nothing was sent")

	closing := sign(s.pay(s.bob, s.alice.Address, 5, nil)) // to have one of bob, signed by alice
	pipe(closing, 1, 1, "should have been authorized by")
	out, _ := s.task(0, 0, nil, "sign", "-a", "bob", "-t", b64(unsigned(s.pay(s.bob, s.alice.Address, 0, func(tx *types.Transaction) { tx.CloseRemainderTo = s.alice.Address }))), "--force", "--allow-close")
	pipe(out, 1, 0, "say --allow-close")
	pipe(out, 1, 0, "CLOSES THE ACCOUNT", "--allow-close")
	pipe(out, 0, 1, "successfully sent", "--allow-close", "--yes")
	if s.node.Balance(t, s.bob.Address) != 0 {
		t.Error("the account is still there")
	}
	for _, c := range []struct {
		code int
		want string
		args []string
	}{
		{1, "has no signature", []string{"-f", "two.txn"}}, {1, "no transactions", []string{"-t", "eHh4"}}, {2, "Invalid value for '--file'", []string{"-f", "none"}},
		{2, "'betanet' is not one of", []string{"-f", "two.stxn", "-n", "betanet"}}, {2, "mutually exclusive", []string{"-t", "x", "-f", "two.txn"}},
	} {
		s.task(c.code, 0, []string{c.want}, append([]string{"send"}, c.args...)...)
	}
}

// TestTaskPipe signs with a file as the output, and sends from a pipe with the
// question at the terminal.
func TestTaskPipe(t *testing.T) {
	s := newTasks(t)
	c := exec.Command("sh", "-c", `"$KIT" task sign -a alice -t "$TX" --allow-close >signed.json && "$KIT" task send --allow-close <signed.json`)
	tx := s.pay(s.alice, s.bob.Address, 3, func(tx *types.Transaction) { tx.CloseRemainderTo = s.bob.Address })
	c.Dir, c.Env = s.dir, append(s.env, "TERM=xterm", "KIT="+os.Args[0], "TX="+b64(unsigned(tx)))
	screen, err := pty.StartWithSize(c, &pty.Winsize{Rows: 60, Cols: 200})
	if err != nil {
		t.Fatal(err)
	}
	defer screen.Close()
	var seen strings.Builder
	var lock sync.Mutex
	done := make(chan struct{})
	go func() {
		defer close(done)
		for part := make([]byte, 4096); ; {
			n, err := screen.Read(part)
			lock.Lock()
			seen.Write(part[:n])
			lock.Unlock()
			if err != nil {
				return
			}
		}
	}()
	text := func() string { lock.Lock(); defer lock.Unlock(); return seen.String() }
	for _, question := range []string{"Sign this as", "Send this to LocalNet?"} {
		for limit := time.Now().Add(30 * time.Second); !strings.Contains(text(), question); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(limit) {
				c.Process.Kill()
				t.Fatalf("no %q on the screen:\n%s", question, text())
			}
		}
		time.Sleep(200 * time.Millisecond)
		screen.WriteString("y")
	}
	<-done
	if err := c.Wait(); err != nil || !strings.Contains(text(), "successfully sent with txid: "+crypto.GetTxID(tx)) || strings.Contains(text(), `"content"`) {
		t.Error(err, text())
	}
}

func TestTaskTransfer(t *testing.T) {
	s := newTasks(t)
	bob := s.bob.Address.String()
	before := s.node.Balance(t, s.bob.Address)
	s.task(0, 1, []string{"Successfully performed transfer. See details at https://lora.algokit.io/localnet/transaction/"}, "transfer", "-s", "alice", "-r", bob, "-a", "7")
	s.task(0, 1, nil, "transfer", "-s", "alice", "-r", "bob", "-a", "2", "--whole-units")
	if got := s.node.Balance(t, s.bob.Address) - before; got != 2_000_007 {
		t.Error("bob got", got)
	}
	asset := s.asset(s.alice, 1_000_000, 2)
	id := fmt.Sprint(asset)
	s.task(1, 0, []string{"has not opted in to asset " + id}, "transfer", "-s", "alice", "-r", "bob", "-a", "7", "--id", id)
	s.node.Execute(t, s.node.Transfer(t, s.bob, s.bob.Address, asset, 0))
	s.task(0, 1, nil, "transfer", "-s", "alice", "-r", "bob", "-a", "7", "--id", id)
	s.task(0, 1, nil, "transfer", "-s", "alice", "-r", "bob", "-a", "3", "--asset", id, "--whole-units")
	if got := s.node.Units(t, s.bob.Address, asset); got != 307 {
		t.Error("bob has", got)
	}
	c := crypto.GenerateAccount()
	s.want(0, nil, nil, "task", "wallet", "add", "watch", "-a", c.Address.String())
	for _, one := range []struct {
		code, sent int
		want, args string
	}{
		{2, 0, "Missing option '--sender' / '-s'.", "-r bob -a 1"}, {2, 0, "Missing option '--receiver' / '-r'.", "-s alice -a 1"}, {2, 0, "Missing option '--amount' / '-a'.", "-s alice -r bob"},
		{2, 0, "invalid argument", "-s alice -r bob -a 1.5"}, {2, 0, "invalid argument", "-s alice -r bob -a -5"}, {2, 0, "invalid argument", "-s alice -r bob -a 99999999999999999999"},
		{1, 0, "the amount is too large", "-s alice -r bob -a 18446744073710 --whole-units"}, {1, 0, "no address and no alias", "-s carol -r bob -a 1"},
		{1, 0, "no address and no alias", "-s alice -r carol -a 1"}, {1, 0, "there is no asset 99999", "-s alice -r bob -a 1 --id 99999"},
		{1, 0, "the alias watch has no private key", "-s watch -r bob -a 1"}, {1, 1, "overspend", "-s alice -r bob -a 999999999999"},
		{1, 1, "underflow on subtracting", "-s bob -r alice -a 999 --id " + id}, {2, 0, "is not one of 'localnet', 'testnet', 'mainnet'", "-s alice -r bob -a 1 -n fnet"},
		{1, 0, "is not testnet, by the hash of its genesis", "-s alice -r bob -a 1 -n testnet"},
	} {
		s.task(one.code, one.sent, []string{one.want}, append([]string{"transfer"}, strings.Fields(one.args)...)...)
	}
	// After a rekey the other key signs, wherever it is.
	s.sent(s.alice, s.pay(s.alice, s.alice.Address, 0, func(tx *types.Transaction) { tx.RekeyTo = c.Address }))
	s.task(1, 0, []string{"was rekeyed", "the key of " + c.Address.String() + " is needed"}, "transfer", "-s", "alice", "-r", "bob", "-a", "1")
	s.store("new", c)
	s.task(0, 1, []string{"was rekeyed, " + c.Address.String()}, "transfer", "-s", "alice", "-r", "bob", "-a", "1")
	s.task(0, 1, nil, "transfer", "-s", s.alice.Address.String(), "-r", "bob", "-a", "1")
	// Without any alias the mnemonic comes from the input.
	d := s.node.Account(t, 1_000_000)
	if code, out, diag := s.input(s.words(d), "task", "transfer", "-s", d.Address.String(), "-r", "bob", "-a", "1"); code != 0 {
		t.Error(code, out, diag)
	}
}

// asset makes one with decimals.
func (s *tasks) asset(by crypto.Account, total uint64, decimals uint32) uint64 {
	s.Helper()
	tx, err := transaction.MakeAssetCreateTxn(by.Address.String(), nil, s.params(), total, decimals, false, by.Address.String(), "", "", "", "BRD", "Bird", "", "")
	if err != nil {
		s.Fatal(err)
	}
	tx.Note = fmt.Append(nil, time.Now())
	s.sent(by, tx)
	return s.made(crypto.GetTxID(tx))
}

func (s *tasks) made(id string) uint64 {
	s.Helper()
	info, _, err := s.node.Algod.PendingTransactionInformation(id).Do(context.Background())
	if err != nil || info.AssetIndex == 0 {
		s.Fatal(info.AssetIndex, err)
	}
	return info.AssetIndex
}

func (s *tasks) holdings(who types.Address) (all []uint64) {
	s.Helper()
	info, err := s.node.Algod.AccountInformation(who.String()).Do(context.Background())
	if err != nil {
		s.Fatal(err)
	}
	for _, one := range info.Assets {
		all = append(all, one.AssetId)
	}
	return all
}

func TestTaskOpt(t *testing.T) {
	s := newTasks(t)
	var assets []uint64
	in, out := []string{"opt-in", "-a", "bob"}, []string{"opt-out", "-a", "bob"}
	for range 18 {
		id := s.asset(s.alice, 100, 1)
		assets = append(assets, id)
		in = append(in, fmt.Sprint(id))
	}
	one := in[3]
	s.task(1, 0, []string{"there is no asset 99999"}, append(in[:4:4], "99999")...)
	s.task(0, 2, []string{"Successfully performed opt-in of asset " + one + ". See details at https://lora.algokit.io/localnet/transaction/"}, in...)
	if got := s.holdings(s.bob.Address); !slices.Equal(got, assets) {
		t.Error(got)
	}
	s.task(0, 0, []string{"has opted in to asset " + one + " already", "There is nothing to do."}, "opt-in", "-a", "bob", one, one)
	for _, c := range []struct {
		code       int
		want, args string
	}{
		{2, "Missing argument 'ASSET_IDS...'.", "opt-in -a bob"}, {2, "Missing option '--account' / '-a'.", "opt-in 5"}, {2, "'x' is not the ID", "opt-in -a bob x"}, {2, "'0' is not the ID", "opt-in -a bob 0"},
		{2, "asset_ids or --all must be specified", "opt-out -a bob"}, {2, "exclude each other", "opt-out -a bob --all 5"}, {2, "Missing option '--account' / '-a'.", "opt-out 5"},
		{1, "has not opted in to asset 5", "opt-out -a bob 5"}, {1, "made asset " + one, "opt-out -a alice " + one},
	} {
		s.task(c.code, 0, []string{c.want}, strings.Fields(c.args)...)
	}
	// A holding with units stays, and so does each one without a yes.
	s.task(0, 1, nil, "transfer", "-s", "alice", "-r", "bob", "-a", "15", "--id", one)
	s.task(1, 0, []string{"has 1.5 BRD of asset " + one}, append(out, one, "--yes")...)
	s.task(1, 0, []string{"nobody could answer", "CLOSES THE HOLDING of asset " + in[4]}, append(out, in[4])...)
	code, seen := s.screen([]answer{{"Send this to LocalNet?", typed("n")}}, append([]string{"task"}, append(out, in[4])...)...)
	if code != 1 || !strings.Contains(seen, "opt out of asset "+in[4]) || len(s.holdings(s.bob.Address)) != 18 {
		t.Error(code, seen)
	}
	s.task(0, 1, []string{"Successfully performed opt-out of asset " + in[4]}, append(out, in[4], "--yes")...)
	// An asset that is gone can go too.
	tx, err := transaction.MakeAssetDestroyTxn(s.alice.Address.String(), nil, s.params(), assets[2])
	if err != nil {
		t.Fatal(err)
	}
	s.sent(s.alice, tx)
	s.task(1, 0, []string{"Send these 16 transactions to LocalNet?", "The list above has the amount and the receiver of each one", "READ THE WARNINGS of transaction 1, 2, 3,", "CLOSES THE HOLDING of asset " + in[5]}, append(out, "--all")...)
	s.task(0, 1, nil, append(out, "--all", "--yes")...)
	if got := s.holdings(s.bob.Address); !slices.Equal(got, assets[:1]) {
		t.Error("left:", got)
	}
	own := s.asset(s.bob, 5, 0)
	s.task(0, 1, nil, "transfer", "-s", "bob", "-r", "bob", "-a", "0", "--id", fmt.Sprint(own))
	s.task(0, 0, []string{"There is nothing to do."}, append(out, "--all", "--yes")...)
	if got := s.holdings(s.bob.Address); len(got) != 2 {
		t.Error("left:", got)
	}
}

// posted is what the gate got as transactions.
func (s *tasks) posted(before int) (all []types.SignedTxn) {
	s.Helper()
	log := s.gate.Log()[before:]
	for _, part := range strings.Split(log, "POST /v2/transactions\n")[1:] {
		d := msgpack.NewLenientDecoder(strings.NewReader(part))
		for {
			var one types.SignedTxn
			if d.Decode(&one) != nil || one.Txn.Type == "" {
				break
			}
			all = append(all, one)
			if one.Txn.Group == (types.Digest{}) {
				break
			}
		}
	}
	return all
}

// TestTaskMainNet never leaves this machine: the gate says that it is MainNet,
// and takes no transaction.
func TestTaskMainNet(t *testing.T) {
	s := newTasks(t)
	asset := s.asset(s.alice, 1000, 2)
	id := fmt.Sprint(asset)
	s.gate.Pretend("mainnet")
	alice, bob := s.alice.Address.String(), s.bob.Address.String()
	pin := startPinata(t)
	s.set("TEALGOKIT_TEST_PINATA", pin.URL)
	s.login()
	s.write(map[string]string{"i.png": "PNG"})
	main := s.pay(s.alice, s.bob.Address, 4_000_000, func(tx *types.Transaction) {
		raw, _ := base64.StdEncoding.DecodeString("wGHE2Pwdvd7S12BL5FaOP20EGYesN73ktiC1qzkkit8=")
		copy(tx.GenesisHash[:], raw)
	})
	_, data, err := crypto.SignTransaction(s.alice.PrivateKey, main)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		say  []string
		args []string
	}{
		{[]string{"Send this to MainNet?", "1.250000 ALGO to " + bob + " (bob) from " + alice + " (alice)"}, []string{"transfer", "-s", "alice", "-r", "bob", "-a", "1250000", "-n", "mainnet"}},
		{[]string{"Send this to MainNet?", "4.000000 ALGO to " + bob}, []string{"send", "-t", b64(string(data)), "-n", "mainnet"}},
		{[]string{"Send this to MainNet?", "opt in to asset " + id}, []string{"opt-in", "-a", "bob", id, "-n", "mainnet"}},
		{[]string{"i.png and its metadata", "MainNet?"}, []string{"mint", "--creator", "alice", "--name", "Bird", "-u", "B", "-i", "i.png", "-n", "mainnet"}},
	} {
		before := len(s.gate.Log())
		s.task(1, 0, append([]string{"nobody could answer", "--yes"}, c.say...), c.args...)
		code, seen := s.screen([]answer{{c.say[0], typed("n")}}, append([]string{"task"}, c.args...)...)
		if code != 1 || !strings.Contains(seen, "nothing was done") || len(s.posted(before)) != 0 || pin.count() != 0 {
			t.Errorf("%q: %d %s", c.args, code, seen)
		}
		for _, want := range c.say {
			if !strings.Contains(seen, want) {
				t.Errorf("%q: no %q on the screen:\n%s", c.args, want, seen)
			}
		}
		_, diag := s.task(1, 1, []string{"this is a test, not mainnet"}, append(c.args, "--yes")...)
		all := s.posted(before)
		if len(all) != 1 || !strings.Contains(diag, crypto.GetTxID(all[0].Txn)) {
			t.Errorf("%q: what was shown was not sent: %v\n%s", c.args, all, diag)
		}
	}
	// A name that is wrong does not avoid the question.
	s.task(1, 0, []string{"is mainnet and not localnet"}, "transfer", "-s", "alice", "-r", "bob", "-a", "1")
	s.task(1, 0, []string{"is mainnet and not testnet"}, "transfer", "-s", "alice", "-r", "bob", "-a", "1", "-n", "testnet")
	s.gate.Pretend("testnet")
	s.task(1, 1, []string{"this is a test, not testnet"}, "transfer", "-s", "alice", "-r", "bob", "-a", "1", "-n", "testnet")
	s.task(1, 0, []string{"is for MainNet, not for TestNet. Nothing was sent"}, "send", "-t", b64(string(data)), "-n", "testnet")
	s.hidden("the requests", s.gate.Log())
}

// pinata is a service that keeps what it gets, and answers with the CID.
type pinata struct {
	URL    string
	mu     sync.Mutex
	files  [][]byte
	names  []string
	status int
	codec  uint64
	large  bool // a file over 256 KiB gets the CID of a tree of blocks
}

func (p *pinata) count() int { p.mu.Lock(); defer p.mu.Unlock(); return len(p.files) }

const jwt = "eyJhbGciOiJIUzI1NiJ9.eyJzZWNyZXQiOjF9.c2lnbmF0dXJl"

func startPinata(t *testing.T) *pinata {
	p := &pinata{codec: cid.Raw}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+jwt || r.FormValue("network") != "public" {
			t.Error("a call without the JWT, or for a private file")
		}
		f, h, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		data, _ := io.ReadAll(f)
		if p.status != 0 {
			w.WriteHeader(p.status)
			io.WriteString(w, "no: "+r.Header.Get("Authorization"))
			return
		}
		p.files, p.names = append(p.files, data), append(p.names, h.Filename)
		codec := p.codec
		if p.large && len(data) > 256<<10 {
			codec = cid.DagProtobuf
		}
		c, _ := cid.V1Builder{Codec: codec, MhType: multihash.SHA2_256}.Sum(data)
		fmt.Fprintf(w, `{"data":{"cid":%q}}`, c)
	}))
	t.Cleanup(server.Close)
	p.URL = server.URL
	return p
}

func (s *tasks) login() {
	s.Helper()
	s.secrets = append(s.secrets, jwt)
	if code, out, diag := s.input(jwt+"\n", "task", "ipfs", "login"); code != 0 || !strings.Contains(out, "Login successful") {
		s.Fatal(code, out, diag)
	}
}

func TestTaskIPFS(t *testing.T) {
	s := &tasks{stage: &stage{bench: newBench(t, map[string]string{"a.txt": "hello\n"})}}
	pin := startPinata(t)
	s.set("TEALGOKIT_TEST_PINATA", pin.URL)
	s.want(0, nil, []string{"Already logged out"}, "task", "ipfs", "logout")
	s.want(1, nil, []string{"you are not logged in"}, "task", "ipfs", "upload", "-f", "a.txt")
	s.want(2, nil, []string{"Missing option '--file' / '-f'."}, "task", "ipfs", "upload")
	s.want(2, nil, []string{"File 'none' does not exist."}, "task", "ipfs", "upload", "-f", "none")
	if code, _, diag := s.input("hunter2\n", "task", "ipfs", "login"); code != 1 || !strings.Contains(diag, "this is no JWT") || strings.Contains(diag, "hunter2") {
		t.Error(code, diag)
	}
	s.login()
	s.want(0, nil, []string{"already logged in"}, "task", "ipfs", "login")
	s.want(0, []string{"File uploaded successfully!\nCID: bafkreicysg23kiwv34eg2d7qweipxwosdo2py4ldv42nbauguluen5v6am\n"}, nil, "task", "ipfs", "upload", "-f", "a.txt")
	s.want(0, nil, nil, "task", "ipfs", "upload", "-f", "a.txt", "-n", "greeting")
	if !slices.Equal(pin.names, []string{"a.txt", "greeting"}) || string(pin.files[1]) != "hello\n" {
		t.Errorf("%q %q", pin.names, pin.files)
	}
	for status, want := range map[int]string{401: "does not accept the JWT", 500: "500"} {
		pin.status = status
		_, diag := s.want(1, nil, []string{want}, "task", "ipfs", "upload", "-f", "a.txt")
		s.hidden("an error", diag)
	}
	if err := os.Truncate(filepath.Join(s.dir, "a.txt"), 100_000_001); err != nil {
		t.Fatal(err)
	}
	s.want(1, nil, []string{"larger than 100 MB"}, "task", "ipfs", "upload", "-f", "a.txt")
	s.write(map[string]string{"a.txt": "hello\n"})
	s.want(0, []string{"Logout successful"}, nil, "task", "ipfs", "logout")
	s.want(1, nil, []string{"you are not logged in"}, "task", "ipfs", "upload", "-f", "a.txt")
	code, seen := s.screen([]answer{{"JWT of Pinata", typed(jwt + "\r")}}, "task", "ipfs", "login")
	if s.hidden("the screen", seen); code != 0 {
		t.Error(code, seen)
	}
}

func (s *tasks) minted(out string) (id uint64, p models.AssetParams) {
	s.Helper()
	m := regexp.MustCompile(`Successfully minted the asset (\d+)!\nBrowse your asset at: https://lora.algokit.io/localnet/asset/(\d+)\n`).FindStringSubmatch(out)
	if m == nil || m[1] != m[2] {
		s.Fatal(out)
	}
	fmt.Sscan(m[1], &id)
	a, err := s.node.Algod.GetAssetByID(id).Do(context.Background())
	if err != nil {
		s.Fatal(err)
	}
	return id, a.Params
}

// TestTaskMint reads the assets from the ledger as a wallet does: from the URL
// and the reserve address to the file, and from there to the image.
func TestTaskMint(t *testing.T) {
	s := newTasks(t)
	pin := startPinata(t)
	s.set("TEALGOKIT_TEST_PINATA", pin.URL)
	s.write(map[string]string{"i.png": "PNGtest", "note.txt": "text", "m.json": `{"name":"Bird","properties":{"wings":2}}`, "bad.json": "{", "three.json": `{"decimals":3}`})
	base := []string{"mint", "--creator", "alice", "--name", "Bird", "-u", "BRD", "-i", "i.png"}
	s.task(1, 0, []string{"you are not logged in"}, base...)
	s.login()
	image := sha256.Sum256([]byte("PNGtest"))
	about := func() (file map[string]any, data []byte) {
		t.Helper()
		if len(pin.files) != 2 || string(pin.files[0]) != "PNGtest" {
			t.Fatalf("%q", pin.files)
		}
		data = pin.files[1]
		if err := json.Unmarshal(data, &file); err != nil {
			t.Fatal(err)
		}
		pin.files = nil
		if file["image"] != "ipfs://bafkreihtyct7etgaxljjcgug32pcitpfya3nl4sa2acvt3cbnbmdrtiba4" || file["image_mimetype"] != "image/png" || file["image_integrity"] != "sha256-"+base64.StdEncoding.EncodeToString(image[:]) {
			t.Error(file)
		}
		return file, data
	}

	// ARC-19 is the default. The URL is the one that AlgoKit writes.
	out, _ := s.task(0, 1, []string{"Image: ipfs://bafkreihtyct7etgaxljjcgug32pcitpfya3nl4sa2acvt3cbnbmdrtiba4"}, base...)
	_, p := s.minted(out)
	file, data := about()
	alice := s.alice.Address.String()
	if p.Url != "template-ipfs://{ipfscid:1:raw:reserve:sha2-256}#arc3" || p.Reserve != types.Address(sha256.Sum256(data)).String() || p.Manager != alice || p.Freeze != "" || p.Clawback != "" || len(p.MetadataHash) != 0 ||
		p.Name != "Bird" || p.UnitName != "BRD" || p.Total != 1 || p.Decimals != 0 || p.Creator != alice || file["name"] != "Bird" || file["decimals"] != 0.0 {
		t.Errorf("%+v %v", p, file)
	}
	// ARC-3: nobody can change it, and the hash is that of the file.
	out, _ = s.task(0, 1, nil, append(base, "--immutable", "--ft", "-t", "1234", "-d", "2", "-m", "m.json")...)
	_, p = s.minted(out)
	file, data = about()
	hash := sha256.Sum256(data)
	c, _ := cid.V1Builder{Codec: cid.Raw, MhType: multihash.SHA2_256}.Sum(data)
	if p.Url != "ipfs://"+c.String()+"#arc3" || !bytes.Equal(p.MetadataHash, hash[:]) || p.Manager+p.Reserve+p.Freeze+p.Clawback != "" || p.Total != 1234 || p.Decimals != 2 || file["decimals"] != 2.0 || fmt.Sprint(file["properties"]) != "map[wings:2]" {
		t.Errorf("%+v %v", p, file)
	}
	// A small file is a single block, so another kind of CID is not its own. Of a
	// large one nobody knows, and that is said.
	pin.codec = cid.DagProtobuf
	s.task(1, 0, []string{"which cannot be the CID of this file"}, append(base, "-t", "100", "-d", "2")...)
	pin.codec, pin.files, pin.large = cid.Raw, nil, true
	s.write(map[string]string{"large.png": strings.Repeat("a", 300_000)})
	large := slices.Clone(base)
	large[slices.Index(large, "-i")+1] = "large.png"
	s.task(0, 1, []string{"is the CID of a tree of blocks, so nobody compared it to the file"}, append(large, "-t", "100", "-d", "2")...)
	s.want(0, nil, []string{"is the CID of a tree of blocks, so nobody compared it to the file"}, "task", "ipfs", "upload", "-f", "large.png")
	pin.files = nil

	poor := s.node.Account(t, 150_000)
	s.store("poor", poor)
	with := func(args ...string) []string { return append(slices.Clone(base), args...) }
	for _, c := range []struct {
		code int
		want string
		args []string
	}{
		{2, "Missing option '--creator'.", []string{"mint"}}, {2, "Missing option '--name'.", []string{"mint", "--creator", "alice"}},
		{2, "Missing option '--unit' / '-u'.", []string{"mint", "--creator", "alice", "--name", "x"}}, {2, "Missing option '--image' / '-i'.", []string{"mint", "--creator", "alice", "--name", "x", "-u", "x"}},
		{2, "must be 8 bytes or less", with("-u", "TOOLONGUN")}, {2, "must be 32 bytes or less", with("--name", strings.Repeat("n", 33))}, {2, "note.txt is no image", with("-i", "note.txt")},
		{2, "Invalid value for '--image'", with("-i", "none.png")}, {2, "at least one unit", with("-t", "0", "--ft")}, {2, "the limit is 19", with("-d", "20", "--ft")},
		{2, "--nft and --ft exclude each other", with("--nft", "--ft")}, {2, "--mutable and --immutable exclude each other", with("--mutable", "--immutable")},
		{1, "not that of an NFT", with("-t", "1000", "-d", "2")}, {1, "no JSON object", with("-m", "bad.json")}, {1, "3 decimals and the asset 0", with("-m", "three.json")}, {2, "Invalid value for '--metadata'", with("-m", "none.json")},
		{1, "no address and no alias", with("--creator", "carol")}, {1, "above the minimum balance, and there is 0.050000 ALGO", with("--creator", "poor")},
	} {
		s.task(c.code, 0, []string{c.want}, c.args...)
	}
	if pin.count() != 0 {
		t.Errorf("a call that fails made %d files public", pin.count())
	}
	pin.status = 500
	s.task(1, 0, []string{"Pinata answers with 500"}, base...)
	pin.status = 0

	// At a terminal it asks for what is missing.
	code, seen := s.screen([]answer{{"Address or alias of the creator", typed("alice\r")}, {"Name of the asset", typed("Asked\r")}, {"Name of the unit", typed("ASK\r")}, {"File with the image", typed("i.png\r")},
		{"Supply in the smallest unit", typed("\r")}, {"Decimals", typed("\r")}, {"that of an NFT?", typed("\r")}, {"mutable (ARC-19)?", typed("n")}, {"Network", typed("\r")}}, "task", "mint")
	if code != 0 || !strings.Contains(seen, "Successfully minted the asset") {
		t.Fatal(code, seen)
	}
	var id uint64
	fmt.Sscan(regexp.MustCompile(`minted the asset (\d+)`).FindStringSubmatch(seen)[1], &id)
	if a, err := s.node.Algod.GetAssetByID(id).Do(context.Background()); err != nil || a.Params.Name != "Asked" || a.Params.UnitName != "ASK" || a.Params.Total != 1 || !strings.HasPrefix(a.Params.Url, "ipfs://") {
		t.Errorf("%+v %v", a.Params, err)
	}
}

func TestTaskNFD(t *testing.T) {
	a := crypto.GenerateAccount().Address.String()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "tealgokit" {
			t.Error(r.UserAgent())
		}
		switch r.URL.String() {
		case "/nfd/bird.algo?view=tiny":
			fmt.Fprintf(w, `{"name":"bird.algo","depositAccount":%q}`, a)
		case "/nfd/bird.algo?view=full":
			fmt.Fprintf(w, "{\"name\":\"bird.algo\",\"bio\":\"\u009b2J<b>\",\"depositAccount\":%q}", a)
		case "/nfd/lookup?address=" + a + "&view=tiny":
			fmt.Fprintf(w, `{%q:{"name":"bird.algo"}}`, a)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	b := newBench(t, nil)
	b.want(1, nil, []string{"no answer from the API of NFD"}, "task", "nfd-lookup", "bird.algo")
	b.env = append(b.env, "TEALGOKIT_TEST_NFD="+server.URL)
	for _, c := range []struct {
		code      int
		args, out string
		diag      []string
	}{
		{0, "bird.algo", a + "\n", nil}, {0, a, "bird.algo\n", nil}, {0, "bird.algo -o address", a + "\n", nil},
		{0, "bird.algo -o tiny", "{\n  \"name\": \"bird.algo\",\n  \"depositAccount\": \"" + a + "\"\n}\n", nil},
		{1, "none.algo", "", []string{"not found"}}, {1, "Bird", "", []string{"Must be either a valid NFD domain or an Algorand address"}}, {2, "", "", []string{"Missing argument 'VALUE'."}},
		{2, "bird.algo -o bad", "", []string{"'bad' is not one of 'full', 'tiny', 'address'"}},
	} {
		if out, _ := b.want(c.code, nil, c.diag, append([]string{"task", "nfd-lookup"}, strings.Fields(c.args)...)...); out != c.out {
			t.Errorf("%s: %q, want %q", c.args, out, c.out)
		}
	}
	if out, _ := b.want(0, nil, nil, "task", "nfd-lookup", "bird.algo", "-o", "full"); strings.Contains(out, "\u009b") || !strings.Contains(out, "<b>") {
		t.Errorf("%q", out)
	}
}

func TestTaskVanity(t *testing.T) {
	s := &tasks{stage: &stage{bench: newBench(t, nil)}}
	find := func(args ...string) (address, alias string) {
		t.Helper()
		out, diag := s.want(0, nil, []string{"One of ", " addresses matches", "Found after "}, append([]string{"task", "vanity-address", "-j", "2"}, args...)...)
		var got struct{ Address, Alias string }
		if err := json.Unmarshal([]byte(out), &got); err != nil || strings.Contains(out+diag, "mnemonic") || strings.Contains(out, "private") {
			t.Fatal(err, out, diag)
		}
		if !strings.Contains(diag, "For a backup: tealgokit task wallet backup "+got.Alias+"\n") {
			t.Error("no way to a backup:", diag)
		}
		return got.Address, got.Alias
	}
	address, alias := find("AB")
	if !strings.HasPrefix(address, "AB") || alias != "vanity-AB" {
		t.Error(address, alias)
	}
	// The key in the store is that of the address.
	seed, err := base64.StdEncoding.DecodeString(regexp.MustCompile(`"` + address + `":"([^"]+)"`).FindStringSubmatch(s.tree("..")["keys.json"])[1])
	if err != nil || types.Address(ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)).String() != address {
		t.Error("another key", err)
	}
	if address, alias := find("A", "-m", "end"); !strings.HasSuffix(address, "A") || alias != "vanity-A" {
		t.Error(address, alias)
	}
	if address, alias := find("AB", "-m", "anywhere"); !strings.Contains(address, "AB") || alias != "vanity-AB-2" {
		t.Error(address, alias)
	}
	if address, alias := find("B", "-a", "mine"); !strings.HasPrefix(address, "B") || alias != "mine" {
		t.Error(address, alias)
	}
	s.want(1, nil, []string{"Alias mine exists", "--force", "leaves the key store, unless another alias has it. Without a copy of its mnemonic the account is lost. tealgokit task wallet backup mine shows it"}, "task", "vanity-address", "C", "-o", "alias", "-a", "mine")
	s.want(0, []string{" has the alias mine\n"}, nil, "task", "vanity-address", "C", "-o", "alias", "-a", "mine", "-f")
	s.want(0, []string{"Address for alias `mine`: C", "(with its private key)"}, nil, "task", "wallet", "get", "mine")
	s.want(0, []string{"Output written to v.json\n"}, nil, "task", "vanity-address", "D", "-o", "file", "--file-path", "v.json")
	if text := s.tree("")["v.json"]; !regexp.MustCompile(`^\{\n  "address": "D\w{57}",\n  "alias": "vanity-D"\n\}\n$`).MatchString(text) {
		t.Error(text)
	}
	for args, want := range map[string]struct {
		code int
		text string
	}{
		"": {2, "Missing argument 'KEYWORD'."}, "abc": {1, "Allowed: uppercase letters A-Z and numbers 2-7"}, "A1": {1, "Allowed: uppercase"},
		"AB -m end": {1, "no address ends with B: the last character is always one of A, E, I, M, Q, U, Y, 4"}, "AB -m middle": {2, "'middle' is not one of"},
		"ABC -a a/b": {1, "a name has 1 to 50 letters"}, "AB -o alias": {1, "--alias"}, "AB -o file": {1, "--file-path"}, "AB -o x": {2, "'x' is not one of"}, "AB -j 0": {2, "this machine has 1 to"}, "AB -j 100000": {2, "this machine has 1 to"},
	} {
		s.want(want.code, nil, []string{want.text}, append([]string{"task", "vanity-address"}, strings.Fields(args)...)...)
	}
	// Without a place for the key it does not begin.
	store := filepath.Join(s.dir, "..", "keys.json")
	kept, err := os.ReadFile(store)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Remove(store), os.Mkdir(store, 0o700)); err != nil {
		t.Fatal(err)
	}
	if _, diag := s.want(1, nil, nil, "task", "vanity-address", "ABC"); strings.Contains(diag, "One of") {
		t.Error("it began to search:", diag)
	}
	if err := errors.Join(os.Remove(store), os.WriteFile(store, kept, 0o600)); err != nil {
		t.Fatal(err)
	}
	// A long search says what to expect, and Ctrl-C ends it.
	before := s.tree("..")["keys.json"]
	code, seen := s.screen([]answer{{"From now on half of all searches end within", typed("\x03")}}, "task", "vanity-address", "ABCDEFGHIJ", "-j", "1")
	if code != 1 || !strings.Contains(seen, "nothing was found") || !strings.Contains(seen, " years, 95 of 100 within ") || s.tree("..")["keys.json"] != before {
		t.Error(code, seen)
	}
}

func TestTaskAnalyze(t *testing.T) {
	b := newBench(t, map[string]string{"a/open.go": open, "a/sub/open.go": strings.Replace(open, "InitOpen", "InitOther", 1), "b/hints.go": hints, "c/counter.go": text(t, counter), "x.teal": "int 1\n", "d/broken.go": broken})
	const reports = ".algokit/static-analysis/snapshots/"
	b.want(2, nil, []string{"Missing argument 'INPUT_PATHS...'."}, "task", "analyze")
	b.want(2, nil, []string{"none"}, "task", "analyze", "none")
	b.want(2, nil, []string{"not TEAL"}, "task", "analyze", "x.teal")
	b.want(1, nil, []string{"there is no last report for a/open.go"}, "task", "analyze", "a", "--diff")
	out, _ := b.want(1, []string{"a/open.go:10:6: finding: open-update: "}, []string{"1 contracts, 1 findings. Reports: "}, "task", "analyze", "a", "--force")
	if strings.Contains(out, "sub") {
		t.Error("it looked below the directory without -r:", out)
	}
	b.want(1, []string{"a/sub/open.go:10:6: finding"}, []string{"2 contracts, 2 findings"}, "task", "analyze", "a", "-r")
	files := b.tree(reports)
	if len(files) != 2 || !strings.Contains(files["a/open.go.json"], `"rule": "open-update"`) || files["a/sub/open.go.json"] == "" {
		t.Error(files)
	}
	b.want(0, nil, nil, "task", "analyze", "b", "c")
	b.want(0, nil, []string{"--exclude rekey-to changed nothing"}, "task", "analyze", "a", "-r", "-e", "open-update", "-e", "rekey-to", "-o", "other")
	b.want(1, nil, []string{"1 of 1 contracts could not be checked", "E_TYPE"}, "task", "analyze", "d")

	// With --diff a known finding passes, and a new or a missing one does not.
	b.want(0, nil, nil, "task", "analyze", "a", "--diff")
	b.write(map[string]string{"a/open.go": strings.Replace(open, "func Update() {}", "func Update() { Assert(txn.Sender == app.Creator) }", 1)})
	b.want(1, nil, []string{"the report is other than the last one", "- a/open.go:10:6: finding: open-update"}, "task", "analyze", "a", "--diff")
	b.want(0, nil, nil, "task", "analyze", "a", "--diff")
	b.write(map[string]string{"a/open.go": open})
	b.want(1, nil, []string{"+ a/open.go:10:6: finding: open-update"}, "task", "analyze", "a", "--diff")
}

// TestTaskAlgoKit gives the same calls to the AlgoKit that the environment names
// in ALGOKIT. Its Python needs keyrings.alt, so that it has a key store of its
// own. No call reaches a network.
func TestTaskAlgoKit(t *testing.T) {
	algokit := os.Getenv("ALGOKIT")
	if algokit == "" {
		t.Skip("ALGOKIT is not set")
	}
	s := newTasks(t)
	s.set("DBUS_SESSION_BUS_ADDRESS", "")
	s.set("PYTHON_KEYRING_BACKEND", "keyrings.alt.file.PlaintextKeyring")
	a, tx := s.alice.Address.String(), s.pay(s.alice, s.bob.Address, 1_500_000, nil)
	text := b64(unsigned(tx))
	s.write(map[string]string{"two.txn": unsigned(tx, s.pay(s.alice, s.bob.Address, 2, nil)), "a.txt": "text", "i.png": "PNG"})
	theirs := func(input string, args ...string) (int, string) {
		t.Helper()
		c := exec.Command(algokit, append([]string{"--skip-version-check", "task"}, args...)...)
		var out, diag bytes.Buffer
		c.Dir, c.Env, c.Stdin, c.Stdout, c.Stderr = s.dir, s.env, strings.NewReader(input), &out, &diag
		if err := c.Run(); c.ProcessState == nil {
			t.Fatal(err)
		}
		if c.ProcessState.ExitCode() > 0 && strings.Contains(diag.String(), "Traceback") {
			t.Fatal(diag.String())
		}
		return c.ProcessState.ExitCode(), out.String()
	}
	if code, out := theirs(s.words(s.alice)+"\n", "wallet", "add", "alice", "-a", a, "-m"); code != 0 {
		t.Fatal(code, out)
	}
	s.task(0, 0, nil, "wallet", "remove", "bob", "-f")
	sign := []string{"sign", "-a", "alice", "--force"}
	for _, args := range [][]string{
		{}, {"nope"}, {"wallet"}, {"wallet", "nope"}, {"wallet", "list"}, {"wallet", "add"}, {"wallet", "add", "x"}, {"wallet", "add", "x", "-a", "nope"}, {"wallet", "add", "a/b", "-a", a},
		{"wallet", "add", "x", "-a", a}, {"wallet", "add", "x", "-a", a}, {"wallet", "add", "x", "-a", a, "-f"}, {"wallet", "get"}, {"wallet", "get", "x"}, {"wallet", "get", "y"}, {"wallet", "get", "x", "y"},
		{"wallet", "list"}, {"wallet", "remove", "y"}, {"wallet", "remove", "x"}, {"wallet", "remove", "x", "-f"}, {"wallet", "list", "x"},
		{"sign"}, sign, append(sign, "-t", text), append(sign, "-f", "two.txn"), append(sign, "-f", "two.txn", "-o", "out"), append(sign, "-f", "none"), append(sign, "-t", "x"), append(sign, "-t", text, "-f", "two.txn"),
		{"sign", "-a", "alice", "-t", text}, {"sign", "-a", "nobody", "-t", text, "--force"},
		{"send"}, {"send", "-t", "x"}, {"send", "-f", "none"}, {"send", "-t", "x", "-f", "two.txn"}, {"send", "-t", text}, {"send", "-n", "nope", "-t", text},
		{"transfer"}, {"transfer", "-s", "alice", "-r", "alice"}, {"transfer", "-s", "alice", "-r", "alice", "-a", "1.5"}, {"transfer", "-s", "nobody", "-r", "alice", "-a", "1"}, {"transfer", "-s", "alice", "-r", "alice", "-a", "1", "-n", "nope"},
		{"opt-in"}, {"opt-in", "-a", "alice"}, {"opt-in", "5"}, {"opt-in", "-a", "alice", "x"}, {"opt-out", "-a", "alice"}, {"opt-out", "5"}, {"opt-out", "-a", "alice", "x"},
		{"mint", "--creator", "alice", "--name", "x", "-u", "TOOLONGUN", "-i", "i.png"}, {"mint", "--creator", "alice", "--name", "x", "-u", "x", "-i", "none", "-t", "1", "-d", "0", "--nft", "--mutable", "-n", "localnet"},
		{"mint", "--creator", "alice", "--name", "x", "-u", "x", "-i", "i.png", "-t", "10", "-d", "0", "--nft", "--mutable", "-n", "localnet"},
		{"ipfs"}, {"ipfs", "logout"}, {"ipfs", "upload"}, {"ipfs", "upload", "-f", "a.txt"}, {"ipfs", "upload", "-f", "none"}, {"ipfs", "login"},
		{"nfd-lookup"}, {"nfd-lookup", "nope"}, {"nfd-lookup", "x.algo", "-o", "nope"},
		{"vanity-address"}, {"vanity-address", "abc"}, {"vanity-address", "AB", "-m", "nope"}, {"vanity-address", "AB", "-o", "alias"}, {"vanity-address", "AB", "-o", "file"}, {"vanity-address", "AB", "-o", "nope"}, {"vanity-address", "A", "-o", "alias", "-a", "v"},
		{"analyze"}, {"analyze", "none", "--force"},
	} {
		want, told := theirs("", args...)
		got, out, diag := s.input("", append([]string{"task"}, args...)...)
		if got != want {
			t.Errorf("%q: exit code %d, AlgoKit has %d\n%s%s", args, got, want, out, diag)
		}
		if len(args) == 2 && args[1] == "list" { // a key here is that of an address, and there that of an alias
			key := regexp.MustCompile(`("alias": "x",\s+"address": "\w+",\s+"has_private_key": )\w+`)
			out, told = key.ReplaceAllString(out, "$1"), key.ReplaceAllString(told, "$1")
		}
		if same := len(args) == 2 && args[1] == "list" || len(args) > 5 && args[0] == "sign" && args[3] == "--force" && !slices.Contains(args, "-o"); same && got == 0 && out != told {
			t.Errorf("%q: %s, AlgoKit has %s", args, out, told)
		}
		if slices.Contains(args, "out") { // each writes the same file
			ours := s.tree("")["out"]
			theirs("", args...)
			if s.tree("")["out"] != ours || ours == "" {
				t.Error("another file of signed transactions")
			}
		}
	}
	if n := s.gate.Sent(); n != 0 {
		t.Error(n, "groups were sent")
	}
}
