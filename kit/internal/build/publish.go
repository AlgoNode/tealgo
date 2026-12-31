package build

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/internal/cli"
	"github.com/AlgoNode/tealgo/kit/internal/files"
)

// publish writes the files of a contract as one directory. It replaces an older
// build as a whole, and nothing else.
func publish(s *Source, dir string, all map[string][]byte) error {
	if err := files.Check(s.Base, dir); err != nil {
		return err
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return cli.Publish(s.Path, dir, all)
	}
	if err := former(dir); err != nil {
		return fmt.Errorf("%s stays as it is, because it is no earlier build: %w", Show(dir), err)
	}
	stage, err := os.MkdirTemp(parent, ".tealgokit-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	fresh, old := filepath.Join(stage, "new"), filepath.Join(stage, "old")
	if err := cli.Publish(s.Path, fresh, all); err != nil {
		return err
	}
	if err := os.Rename(dir, old); err != nil {
		return err
	}
	if err := os.Rename(fresh, dir); err != nil {
		return errors.Join(err, os.Rename(old, dir))
	}
	return nil
}

// former returns an error unless the directory is empty or has only files that
// its manifest names.
func former(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("not a directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		return err
	}
	const name = "manifest.json"
	var manifest struct{ Files map[string]string }
	text, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(text, &manifest); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	for _, e := range entries {
		if _, known := manifest.Files[e.Name()]; e.Name() != name && !known || !e.Type().IsRegular() {
			return fmt.Errorf("it also has %s", e.Name())
		}
	}
	return nil
}

// publishWithInterface also writes the interface with the programs beside the
// directory, as NAME.arc56.json. PuyaPy puts it there, and the templates of
// AlgoKit look for it.
func publishWithInterface(s *Source, dir string, c contract) error {
	text, err := compiler.ClientSpec(c.Files)
	if err != nil {
		return err
	}
	path := dir + ".arc56.json"
	if err := files.Check(s.Base, path); err != nil {
		return err
	}
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var is struct{ Name string }
	if err == nil && (json.Unmarshal(old, &is) != nil || is.Name != c.name) {
		return fmt.Errorf("%s stays as it is, because it is no interface of %s", Show(path), c.name)
	}
	if err := publish(s, dir, c.Files); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dir), ".tealgokit-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	fresh := filepath.Join(stage, "new")
	if err := os.WriteFile(fresh, text, 0o644); err != nil {
		return err
	}
	return os.Rename(fresh, path)
}
