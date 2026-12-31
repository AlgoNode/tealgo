// Package keystest has a key store for tests. No program imports it.
package keystest

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"

	"github.com/AlgoNode/tealgo/kit/internal/keys"
)

// File keeps the entries in a file, so that a program that a test starts has the
// store of the test. The secrets are in plain text there.
type File string

func (f File) read() (map[string]string, error) {
	all := map[string]string{}
	text, err := os.ReadFile(string(f))
	if errors.Is(err, fs.ErrNotExist) {
		return all, nil
	}
	if err == nil {
		err = json.Unmarshal(text, &all)
	}
	return all, err
}

func (f File) write(all map[string]string) error {
	text, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return os.WriteFile(string(f), text, 0o600)
}

func (f File) Set(name, secret string) error {
	all, err := f.read()
	if err != nil {
		return err
	}
	all[name] = secret
	return f.write(all)
}

func (f File) Get(name string) (string, error) {
	all, err := f.read()
	secret, ok := all[name]
	if err == nil && !ok {
		err = keys.ErrNoKey
	}
	return secret, err
}

func (f File) Delete(name string) error {
	all, err := f.read()
	if err != nil {
		return err
	}
	if _, ok := all[name]; !ok {
		return keys.ErrNoKey
	}
	delete(all, name)
	return f.write(all)
}
