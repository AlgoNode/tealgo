// Package keys has the accounts of the user: names and addresses in a file, and
// private keys only in the key store of the system, which is the Keychain of
// macOS, the Credential Manager of Windows, or the Secret Service of Linux.
package keys

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/BurntSushi/toml"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/mnemonic"
	"github.com/algorand/go-algorand-sdk/v2/types"
	"github.com/zalando/go-keyring"
)

// Key is a private key. Every way to print, log or encode it gives its address
// instead. Only Mnemonic and Private give it away.
type Key struct{ private secret }

// secret is a function, because fmt does not ask a field of another struct how
// to print itself. It follows pointers for some verbs, but it calls nothing.
type secret func() ed25519.PrivateKey

func hide(private ed25519.PrivateKey) Key {
	return Key{func() ed25519.PrivateKey { return private }}
}

// FromMnemonic reads 25 words. The error has none of them.
func FromMnemonic(words string) (Key, error) {
	list := strings.Fields(strings.ToLower(words))
	if len(list) != 25 {
		return Key{}, fmt.Errorf("a mnemonic has 25 words, and this has %d", len(list))
	}
	private, err := mnemonic.ToPrivateKey(strings.Join(list, " "))
	if err != nil {
		return Key{}, errors.New("this is no mnemonic of an account: a word is wrong or two are in the wrong order")
	}
	return hide(private), nil
}

// FromPrivate takes a private key, such as that of crypto.GenerateAccount.
func FromPrivate(private ed25519.PrivateKey) (Key, error) {
	if len(private) != ed25519.PrivateKeySize || !slices.Equal(ed25519.NewKeyFromSeed(private.Seed()), private) {
		return Key{}, errors.New("this is no private key")
	}
	return hide(slices.Clone(private)), nil
}

// Zero reports whether there is no key.
func (k Key) Zero() bool { return k.private == nil }

// Address is that of the public key.
func (k Key) Address() (a types.Address) {
	if !k.Zero() {
		copy(a[:], k.private()[ed25519.SeedSize:])
	}
	return a
}

// Sign signs a transaction. A sender that was rekeyed to this key is fine.
func (k Key) Sign(tx types.Transaction) (id string, signed []byte, err error) {
	if k.Zero() {
		return "", nil, errors.New("there is no key to sign with")
	}
	return crypto.SignTransaction(k.private(), tx)
}

// Mnemonic gives the secret away, for a program that takes it from a variable of
// its environment. Never print it and never make it an argument of a program.
func (k Key) Mnemonic() (string, error) { return mnemonic.FromPrivateKey(k.private()) }

// Private gives the secret away, for a call of the SDK that signs.
func (k Key) Private() ed25519.PrivateKey { return slices.Clone(k.private()) }

// Format prints the address for every verb.
func (k Key) Format(f fmt.State, _ rune) { io.WriteString(f, "key of "+k.Address().String()) }

// MarshalText keeps the secret out of JSON, TOML and logs.
func (k Key) MarshalText() ([]byte, error) { return fmt.Append(nil, k), nil }

// Account is an account with a name.
type Account struct {
	Name    string
	Address types.Address
	Signs   bool // its key is in the key store
}

// Store is a key store of a system. Get and Delete return ErrNoKey if there is
// no entry.
type Store interface {
	Set(name, secret string) error
	Get(name string) (secret string, err error)
	Delete(name string) error
}

// System is the key store. A test sets another one, see package keystest.
var System Store = system{}

// Service is the name of the entries in the key store.
const Service = "tealgokit"

var (
	ErrNoKey     = errors.New("the key store has no such key")
	ErrNoAccount = errors.New("no such account")
	ErrTaken     = errors.New("the name is taken")
)

type system struct{}

func (system) Set(name, secret string) error { return explain(keyring.Set(Service, name, secret)) }

func (system) Get(name string) (string, error) {
	secret, err := keyring.Get(Service, name)
	return secret, explain(err)
}

func (system) Delete(name string) error { return explain(keyring.Delete(Service, name)) }

// noSession is ERROR_NO_SUCH_LOGON_SESSION. Its text is in the language of Windows.
const noSession = syscall.Errno(1312)

func explain(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, keyring.ErrNotFound) {
		return ErrNoKey
	}
	if errors.Is(err, noSession) {
		return errors.New("Windows opens its Credential Manager only in a session at the screen, not over SSH (error 1312), so take the variable of the environment instead")
	}
	// The text of the error comes from a service of the system.
	return fmt.Errorf("the key store of the system does not answer, so take the variable of the environment instead: %w", err)
}

// Ring is the accounts of a directory with settings.
type Ring struct{ path string }

// Open names the directory. Nothing is read yet, and it need not exist.
func Open(dir string) *Ring { return &Ring{filepath.Join(dir, "accounts.toml")} }

var name = regexp.MustCompile(`^[\w.-]{1,50}$`)

func (r *Ring) read() (map[string]string, error) {
	all := map[string]string{}
	if _, err := toml.DecodeFile(r.path, &all); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", r.path, err)
	}
	return all, nil
}

func (r *Ring) write(all map[string]string) error {
	text, err := toml.Marshal(all)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(r.path), ".accounts-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(text)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), r.path)
}

// Add stores an account under a name, with its key if there is one. Two names can
// have one address. A name that exists is ErrTaken, so Remove it first.
func (r *Ring) Add(as string, address types.Address, key Key) error {
	if !name.MatchString(as) {
		return errors.New("a name has 1 to 50 letters, digits, dots, dashes or underscores")
	}
	if !key.Zero() && key.Address() != address {
		return fmt.Errorf("the key belongs to %s, not to %s", key.Address(), address)
	}
	all, err := r.read()
	if err != nil {
		return err
	}
	if _, taken := all[as]; taken {
		return fmt.Errorf("%s: %w", as, ErrTaken)
	}
	if !key.Zero() {
		if err := System.Set(address.String(), base64.StdEncoding.EncodeToString(key.private().Seed())); err != nil {
			return err
		}
	}
	all[as] = address.String()
	return r.write(all)
}

// List returns all accounts by name.
func (r *Ring) List() ([]Account, error) {
	all, err := r.read()
	if err != nil {
		return nil, err
	}
	var list []Account
	for _, as := range slices.Sorted(maps.Keys(all)) {
		a, err := r.account(as, all[as])
		if err != nil {
			return nil, err
		}
		_, err = load(a.Address)
		if a.Signs = err == nil; err != nil && !errors.Is(err, ErrNoKey) {
			return nil, err
		}
		list = append(list, a)
	}
	return list, nil
}

func (r *Ring) account(as, text string) (Account, error) {
	address, err := types.DecodeAddress(text)
	if err != nil {
		return Account{}, fmt.Errorf("%s: %s: %w", r.path, as, err)
	}
	return Account{Name: as, Address: address}, nil
}

// Find returns an account without a look at the key store, so Signs is false.
func (r *Ring) Find(as string) (Account, error) {
	all, err := r.read()
	if err != nil {
		return Account{}, err
	}
	text, ok := all[as]
	if !ok {
		return Account{}, fmt.Errorf("%s: %w", as, ErrNoAccount)
	}
	return r.account(as, text)
}

// Key returns the key of an account, or ErrNoAccount or ErrNoKey.
func (r *Ring) Key(as string) (Key, error) {
	a, err := r.Find(as)
	if err != nil {
		return Key{}, err
	}
	key, err := load(a.Address)
	if err != nil {
		return Key{}, fmt.Errorf("%s: %w", as, err)
	}
	return key, nil
}

func load(address types.Address) (Key, error) {
	text, err := System.Get(address.String())
	if err != nil {
		return Key{}, err
	}
	seed, err := base64.StdEncoding.DecodeString(text)
	if err != nil || len(seed) != ed25519.SeedSize {
		return Key{}, errors.New("the entry in the key store is no key of tealgokit")
	}
	key := hide(ed25519.NewKeyFromSeed(seed))
	if key.Address() != address {
		return Key{}, errors.New("the entry in the key store has the key of another account")
	}
	return key, nil
}

// Remove forgets a name, and the key once no name has its address.
func (r *Ring) Remove(as string) error {
	all, err := r.read()
	if err != nil {
		return err
	}
	address, ok := all[as]
	if !ok {
		return fmt.Errorf("%s: %w", as, ErrNoAccount)
	}
	delete(all, as)
	if !slices.Contains(slices.Collect(maps.Values(all)), address) {
		if err := System.Delete(address); err != nil && !errors.Is(err, ErrNoKey) {
			return err
		}
	}
	return r.write(all)
}
