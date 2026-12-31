// Package cli connects the TealGo commands to the compiler.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/asm"
)

// Mode is what a build does beside the files of its options.
type Mode struct {
	Strict bool // write nothing if there is a finding or a program fell back, and print the hints too
	Debug  bool // also write a source map for each program and sources.avm.json
}

// Build compiles a contract or a signature program and publishes all its files
// as one new directory. The notes get the findings of the static checks.
func Build(name, dir string, options compiler.Options, mode Mode, notes io.Writer) error {
	src, err := contract(name)
	if err != nil {
		return err
	}
	options.Module, options.Vet = compiler.ModuleOf(name), true
	built, err := compiler.BuildWith(name, src, options)
	if err != nil {
		return err
	}
	fell := built.Notes()
	for _, note := range fell {
		fmt.Fprintln(notes, note)
	}
	findings := 0
	for _, f := range built.Vet {
		if !f.Hint {
			findings++
		}
		if mode.Strict || !f.Hint {
			fmt.Fprintln(notes, f)
		}
	}
	if mode.Strict && findings > 0 {
		return fmt.Errorf("nothing is written, because --strict takes no findings, see docs/VET.md: %d here", findings)
	}
	if mode.Strict && len(fell) > 0 {
		return errors.New(compiler.NoFallback)
	}
	if mode.Debug {
		more, err := built.DebugFiles(dir, name, options.Module)
		if err == nil {
			more.Files["sources.avm.json"], err = more.Registry()
		}
		if err != nil {
			return failed(name, "E_OUTPUT", err)
		}
		maps.Copy(built.Files, more.Files)
	}
	return Publish(name, dir, built.Files)
}

func failed(name, id string, err error) error {
	return fmt.Errorf("%s:1:1: %s: %w", filepath.Base(name), id, err)
}

func contract(name string) ([]byte, error) {
	fail := func(err error) error { return fmt.Errorf("%s:1:1: E_INPUT: %w", filepath.Base(name), err) }
	if filepath.Ext(name) != ".go" {
		return nil, fail(errors.New("a contract is a .go file"))
	}
	src, err := os.ReadFile(name)
	if err != nil {
		return nil, fail(err)
	}
	return src, nil
}

// Vet prints what the static checks say about a unit, as text or as one JSON
// list. It reports whether there are findings, for which hints do not count.
func Vet(name string, options compiler.Options, list bool, out io.Writer) (found bool, err error) {
	src, err := contract(name)
	if err != nil {
		return false, err
	}
	options.Module = compiler.ModuleOf(name)
	all, err := compiler.Vet(name, src, options)
	if err != nil {
		return false, err
	}
	type row struct {
		File    string   `json:"file"`
		Line    int      `json:"line"`
		Column  int      `json:"column"`
		Rule    string   `json:"rule"`
		Level   string   `json:"level"`
		Group   string   `json:"group,omitempty"` // style, or nothing for what is about safety
		Message string   `json:"message"`
		Repair  string   `json:"repair"`
		Methods []string `json:"methods,omitempty"`
	}
	rows := []row{}
	for _, f := range all {
		found = found || !f.Hint
		group := ""
		if f.Style {
			group = "style"
		}
		rows = append(rows, row{f.File, f.Line, f.Col, f.ID, f.Level(), group, f.Reason, f.Repair, f.Methods})
		if !list {
			fmt.Fprintln(out, f)
		}
	}
	if list {
		e := json.NewEncoder(out)
		e.SetEscapeHTML(false)
		e.SetIndent("", "  ")
		err = e.Encode(rows)
	}
	return found, err
}

// Publish writes the files of a build as one new directory. A failure leaves
// nothing behind and never touches dir.
func Publish(name, dir string, files map[string][]byte) error {
	fail := func(id string, err error) error {
		return fmt.Errorf("%s:1:1: %s: %w", filepath.Base(name), id, err)
	}
	dir = filepath.Clean(dir)
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			err = errors.New("already exists")
		}
		return fail("E_OUTPUT", fmt.Errorf("destination %s: %w", dir, err))
	}
	stage, err := os.MkdirTemp(filepath.Dir(dir), ".tealgo-")
	if err != nil {
		return fail("E_OUTPUT", err)
	}
	defer os.RemoveAll(stage) // a no-op after the rename
	for file, data := range files {
		file = filepath.Join(stage, file)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return fail("E_OUTPUT", err)
		}
		if err := os.WriteFile(file, data, 0o644); err != nil {
			return fail("E_OUTPUT", err)
		}
	}
	if err := os.Chmod(stage, 0o755); err != nil {
		return fail("E_OUTPUT", err)
	}
	if err := os.Rename(stage, dir); err != nil {
		return fail("E_OUTPUT", err)
	}
	return nil
}

// Assemble writes the program of a TEAL file to out and its source map next to
// it, replacing older ones. The program goes next to the file if out is empty.
// A file with an error leaves both as they are.
func Assemble(name, out string) error {
	if filepath.Ext(name) != ".teal" {
		return fmt.Errorf("%s: the name of a TEAL file ends with .teal", name)
	}
	if out == "" {
		out = strings.TrimSuffix(name, ".teal") + ".bin"
	}
	if filepath.Ext(out) == ".teal" {
		return fmt.Errorf("%s: a program cannot replace a TEAL file", out)
	}
	src, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	program, mapping, err := compiler.Assemble(filepath.Base(name), src)
	if list := (asm.Errors)(nil); errors.As(err, &list) {
		return errors.New(list.In(name))
	}
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if err := os.WriteFile(out, program, 0o644); err != nil {
		return err
	}
	return os.WriteFile(strings.TrimSuffix(out, filepath.Ext(out))+".map.json", mapping, 0o644)
}

// ClientSpec writes the ARC-56 file for client generators from the build in
// dir.
func ClientSpec(dir string, out io.Writer) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	files := map[string][]byte{}
	for _, e := range entries {
		if e.Type().IsRegular() {
			if files[e.Name()], err = os.ReadFile(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	spec, err := compiler.ClientSpec(files)
	if err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	_, err = out.Write(spec)
	return err
}

// Interface writes the declarations of an ARC-56 or ARC-4 file. The notes say
// how many methods are left out.
func Interface(name string, options compiler.InterfaceOptions, out, notes io.Writer) error {
	data, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	options.Source = filepath.Base(name)
	r, err := compiler.Interface(data, options)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if n := len(r.Omitted); n > 0 {
		fmt.Fprintf(notes, "%d of %d methods left out, the end of the output says why\n", n, n+len(r.Methods))
	}
	_, err = out.Write(r.Source)
	return err
}
