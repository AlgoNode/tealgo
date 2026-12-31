package keys_test

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/mnemonic"

	"github.com/AlgoNode/tealgo/kit/internal/keys"
	"github.com/AlgoNode/tealgo/kit/internal/keys/keystest"
)

// TestKeyIsNotPrinted looks for the key in every form of the ways out of Go.
func TestKeyIsNotPrinted(t *testing.T) {
	account := crypto.GenerateAccount()
	key, err := keys.FromPrivate(account.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	words, err := key.Mnemonic()
	if err != nil {
		t.Fatal(err)
	}
	seed := account.PrivateKey.Seed()
	secrets := []string{words, hex.EncodeToString(seed), base64.StdEncoding.EncodeToString(seed), strings.Trim(fmt.Sprint(seed), "[]"), string(seed)}
	hidden := struct{ key keys.Key }{key}
	var log strings.Builder
	logger := slog.New(slog.NewJSONHandler(&log, nil))
	logger.Info("x", "key", key, "in", []any{key})
	slog.New(slog.NewTextHandler(&log, nil)).Info("x", "key", key, "hidden", hidden)
	encoded, err := json.Marshal(map[string]any{"key": key})
	if err != nil {
		t.Fatal(err)
	}
	out := log.String() + string(encoded) + fmt.Sprint(key, &key, hidden, []keys.Key{key}) + fmt.Errorf("%w %v", errors.New("x"), key).Error()
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
		out += fmt.Sprintf(verb+verb+verb, key, &key, hidden)
	}
	for i, secret := range secrets {
		if strings.Contains(strings.ToLower(out), strings.ToLower(secret)) {
			t.Errorf("secret %d is in the output", i)
		}
	}
	if !strings.Contains(out, account.Address.String()) {
		t.Error("no address in the output")
	}
	again, err := keys.FromMnemonic("  " + strings.ToUpper(strings.ReplaceAll(words, " ", "\n ")))
	if err != nil || again.Address() != account.Address {
		t.Error(err)
	}
}

func TestWrongMnemonic(t *testing.T) {
	words, _ := mnemonic.FromPrivateKey(crypto.GenerateAccount().PrivateKey)
	list := strings.Fields(words)
	for _, text := range []string{"", "hunter2secret", strings.Join(append([]string{"hunter2secret"}, list[1:]...), " "), strings.Join(append(list[1:len(list):len(list)], list[0]), " ")} {
		_, err := keys.FromMnemonic(text)
		if err == nil {
			t.Error("a wrong mnemonic is taken")
			continue
		}
		if strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), list[3]+" "+list[4]) {
			t.Error("the error has words of the mnemonic")
		}
	}
}

func TestRing(t *testing.T) {
	was := keys.System
	t.Cleanup(func() { keys.System = was })
	store := keystest.File(filepath.Join(t.TempDir(), "store"))
	keys.System = store
	ring(t)
	if text, err := os.ReadFile(string(store)); err != nil || string(text) != "{}" {
		t.Errorf("left in the store: %s %v", text, err)
	}
}

// ring takes the store through its life.
func ring(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "settings")
	r := keys.Open(dir)
	key, _ := keys.FromPrivate(crypto.GenerateAccount().PrivateKey)
	other := crypto.GenerateAccount().Address
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if list, err := r.List(); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	must(r.Add("deployer", key.Address(), key))
	must(r.Add("same", key.Address(), keys.Key{}))
	must(r.Add("watch", other, keys.Key{}))
	if err := r.Add("watch", other, keys.Key{}); !errors.Is(err, keys.ErrTaken) {
		t.Error(err)
	}
	for _, as := range []string{"", "a b", "a\nb", "-x\x00", strings.Repeat("a", 51)} {
		if err := r.Add(as, other, keys.Key{}); err == nil {
			t.Errorf("the name %q is taken", as)
		}
	}
	if err := r.Add("wrong", other, key); err == nil {
		t.Error("a key of another account is taken")
	}
	list, err := r.List()
	if must(err); fmt.Sprint(list) != fmt.Sprint([]keys.Account{{"deployer", key.Address(), true}, {"same", key.Address(), true}, {"watch", other, false}}) {
		t.Error(list)
	}
	if got, err := r.Key("deployer"); err != nil || got.Address() != key.Address() {
		t.Error(err)
	}
	if _, err := r.Key("watch"); !errors.Is(err, keys.ErrNoKey) {
		t.Error(err)
	}
	if _, err := r.Key("nobody"); !errors.Is(err, keys.ErrNoAccount) {
		t.Error(err)
	}
	text, err := os.ReadFile(filepath.Join(dir, "accounts.toml"))
	if must(err); strings.Count(string(text), "\n") != 3 || len(text) > 3*80 {
		t.Errorf("the file has more than names and addresses: %d bytes", len(text))
	}
	must(r.Remove("deployer"))
	if _, err := r.Key("same"); err != nil {
		t.Error("the key went with the first of two names:", err)
	}
	must(r.Remove("same"))
	if _, err := keys.System.Get(key.Address().String()); !errors.Is(err, keys.ErrNoKey) {
		t.Error("the key is still there:", err)
	}
	must(r.Remove("watch"))
	if err := r.Remove("watch"); !errors.Is(err, keys.ErrNoAccount) {
		t.Error(err)
	}
}

// TestSecretService runs the same with the real key store of Linux, in a session
// and a home of its own.
func TestSecretService(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux has the Secret Service")
	}
	if os.Getenv("TEALGOKIT_IN_SESSION") != "" {
		ring(t)
		return
	}
	for _, program := range []string{"dbus-run-session", "gnome-keyring-daemon"} {
		if _, err := exec.LookPath(program); err != nil {
			t.Skip(program, "is missing")
		}
	}
	home, err := os.MkdirTemp("", "k") // the path of a socket is short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	c := exec.Command("dbus-run-session", "--", "sh", "-c",
		`printf x | gnome-keyring-daemon --unlock --components=secrets >/dev/null && exec "$0" -test.run '^TestSecretService$'`, os.Args[0])
	c.Env = []string{"TEALGOKIT_IN_SESSION=1", "HOME=" + home, "XDG_RUNTIME_DIR=" + home, "XDG_DATA_HOME=" + home, "PATH=" + os.Getenv("PATH"), "TMPDIR=" + home}
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// TestNoStore: without a key store the error names the way out.
func TestNoStore(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux has the Secret Service")
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nowhere")
	key, _ := keys.FromPrivate(crypto.GenerateAccount().PrivateKey)
	err := keys.Open(t.TempDir()).Add("a", key.Address(), key)
	if err == nil || !strings.Contains(err.Error(), "variable of the environment") {
		t.Error(err)
	}
}
