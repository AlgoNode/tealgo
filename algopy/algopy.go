// Package algopy compiles Algorand Python contracts with the TealGo pipeline.
// It is written from the public documentation of the language and from what
// PuyaPy 5.10.1 answers, see docs/ALGOPY.md. It runs no Python.
package algopy

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/algopy/lower"
	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
)

// Contract is the build of one contract, or of one signature program.
type Contract struct {
	Name string
	*compiler.Artifact
}

// Compile builds all contracts of one source file, in their order, and then its
// signature programs. Imports are read from the directory above the package of
// the file, then from the current one, like PuyaPy does. The templates of the
// options have the names of the source, with a prefix only if the source gives
// another one than TMPL_.
func Compile(name string, src []byte, options compiler.Options) ([]Contract, error) {
	f, err := syntax.Parse(filepath.Base(name), src)
	if err != nil {
		return nil, front.Errors{front.At(filepath.Base(name), syntax.Clean(src), syntax.Offset(err), "E_PARSE", err.Error())}
	}
	root, module, pack := locate(name)
	info, err := check.Program(f, module, pack, func(module string) (check.Source, bool) {
		s, ok := find(module, root, ".")
		s.Main = ok && s.Name != "" && (same(filepath.Join(root, s.Name), name) || same(s.Name, name))
		return s, ok
	})
	if err != nil {
		return nil, err
	}
	b := &builds{info: info, options: options, values: templates(info, options.Templates), done: map[string]*compiler.Embedded{}}
	b.options.Templates = nil
	var programs []lower.Program
	for _, k := range info.Contracts {
		programs = append(programs, lower.Program{Contract: k})
	}
	for _, s := range info.Signatures {
		programs = append(programs, lower.Program{Signature: s})
	}
	var all []Contract
	for _, p := range programs {
		title, at, _ := p.Source()
		info.Guard(func() {
			for _, other := range all {
				if other.Name == title {
					info.Fail(at, "E_NAME", "two programs have the name %s", title)
				}
			}
			if title != filepath.Base(title) || title == "." || title == ".." || title == "" {
				info.Fail(at, "E_NAME", "%q cannot name a directory", title)
			}
		})
		built, err := b.build(p)
		if err != nil {
			return nil, err
		}
		all = append(all, Contract{title, built.Artifact})
	}
	if len(all) == 0 {
		info.Report(avm.Span{}, "E_INPUT", "the module has no contract and no signature program")
	}
	return all, info.Failures()
}

// builds holds the programs that are built, also those inside of others.
type builds struct {
	info    *check.Info
	options compiler.Options
	values  map[string]string // of the templates, by their names with the prefix
	open    []any             // the sources that are being built
	done    map[string]*compiler.Embedded
}

// child is the lower.Build of all programs.
func (b *builds) child(p lower.Program) (*front.Child, error) {
	e, err := b.build(p)
	if err != nil {
		return nil, err
	}
	return e.Child, nil
}

func (b *builds) build(p lower.Program) (*compiler.Embedded, error) {
	title, at, options := p.Source()
	if slices.Contains(b.open, at) {
		return nil, front.ErrCycle
	}
	from := b.info.File.Part(b.info.File.Start(at))
	name := from.Name + ":" + title
	key := fmt.Sprintf("%q %q", name, p.Values) // sorted by name
	if e := b.done[key]; e != nil {
		return e, nil
	}
	with := b.options
	b.info.Guard(func() { with.AVM = version(b.info, options, b.options.AVM) })
	if err := b.info.Failures(); err != nil {
		return nil, err
	}
	values := maps.Clone(b.values)
	maps.Copy(values, p.Values)
	one := func(room *lower.Room) (*compiler.Artifact, error) {
		p.Room = room
		b.open = append(b.open, at)
		app, err := p.Lower(b.info, cmp.Or(avm.For(with.AVM), avm.V14), values, b.child)
		b.open = b.open[:len(b.open)-1]
		if err != nil {
			return nil, err
		}
		return compiler.BuildApp(from.Name, from.Text, app, with, slices.Collect(maps.Values(b.done))...)
	}
	built, err := roomy(one)
	if err != nil {
		return nil, err
	}
	e := compiler.Embed(name, from.Text, built)
	for _, same := range b.done { // the values make no difference
		if same.File == name && bytes.Equal(same.Files["manifest.json"], built.Files["manifest.json"]) {
			e = same
		}
	}
	b.done[key] = e
	return e, nil
}

// roomy gives shared arrays the scratch slots that the variables of a program
// leave. Their number is only known when the program is there, and with too few
// of them the optimizer does less. So such a program is built with slots to
// spare, and then with the fewest for its variables that make it no longer.
func roomy(build func(*lower.Room) (*compiler.Artifact, error)) (*compiler.Artifact, error) {
	full := func(err error) bool {
		var why front.Errors
		return errors.As(err, &why) && why[0].ID == "E_STACK"
	}
	room := &lower.Room{From: 128}
	best, err := build(room)
	if !room.Used {
		return best, err
	}
	if full(err) {
		room.From = 224
		best, err = build(room)
	}
	if err != nil {
		return nil, err
	}
	for from := 2; from < room.From; from += max(1, from/8) {
		tight, err := build(&lower.Room{From: from})
		if err == nil && tight.Size["approval"] <= best.Size["approval"] && tight.Size["program"] <= best.Size["program"] {
			return tight, nil
		} else if err != nil && !full(err) {
			return nil, err
		}
	}
	return best, nil
}

// CompileFile is Compile for a file of the disk.
func CompileFile(name string, options compiler.Options) ([]Contract, error) {
	src, err := os.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("%s:1:1: E_INPUT: %w", filepath.Base(name), err)
	}
	return Compile(name, src, options)
}

var importable = regexp.MustCompile(`^[\pL_][\pL\pN_]*$`)

// locate finds the directory from which imports of a file start, and the full
// name of the file there. The highest directory with an __init__.py is the first
// package. Directories below it need none, but then their name has to be one
// that an import can have.
func locate(name string) (root, module string, pack bool) {
	root = filepath.Dir(name)
	if module = strings.TrimSuffix(filepath.Base(name), ".py"); module == "__init__" {
		pack = true
	}
	full, err := filepath.Abs(root)
	if err != nil {
		return root, module, false
	}
	path := []string{module}
	if pack {
		path = nil
	}
	for dir := full; filepath.Dir(dir) != dir; dir = filepath.Dir(dir) {
		path = append(path, filepath.Base(dir))
		if _, err := os.Stat(filepath.Join(dir, "__init__.py")); err == nil {
			names := slices.Clone(path)
			slices.Reverse(names)
			root, module = filepath.Dir(dir), strings.Join(names, ".")
		} else if !importable.MatchString(filepath.Base(dir)) {
			break
		}
	}
	return root, module, pack
}

func same(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// find reads a module from the first root that has it.
func find(module string, roots ...string) (check.Source, bool) {
	path := filepath.FromSlash(strings.ReplaceAll(module, ".", "/"))
	directory := false
	for _, root := range roots {
		at := filepath.Join(root, path)
		for _, s := range []check.Source{{Name: filepath.Join(path, "__init__.py"), Package: true}, {Name: path + ".py"}} {
			if text, err := os.ReadFile(filepath.Join(root, s.Name)); err == nil {
				s.Name, s.Text = filepath.ToSlash(s.Name), text
				return s, true
			}
		}
		if info, err := os.Stat(at); err == nil && info.IsDir() {
			directory = true
		}
	}
	return check.Source{Package: true}, directory
}

// version gives the program version of one build. Without one in the options
// it is the avm_version of the source, or else the default. The options can ask
// for a later one than the source, but not for an earlier one.
func version(info *check.Info, of check.Options, asked int) int {
	switch {
	case of.AVM == 0:
	case asked == 0 && avm.For(of.AVM) == nil:
		info.Fail(of.Version, "E_TARGET", "there are only builds for AVM %d and %d. Ask for one with -avm to build this source for it", avm.Versions[0], avm.Versions[1])
	case asked == 0:
		return of.AVM
	case asked < of.AVM:
		info.Fail(of.Version, "E_TARGET", "the source wants AVM %d, this build is for AVM %d", of.AVM, asked)
	}
	return asked
}

// templates puts the prefix in front of the given names, and reports those that
// the source does not have.
func templates(info *check.Info, given map[string]string) map[string]string {
	known, values := map[string]bool{}, map[string]string{}
	for _, t := range info.Templates {
		known[t.Name] = true
	}
	for _, name := range slices.Sorted(maps.Keys(given)) {
		switch {
		case known["TMPL_"+name]:
			values["TMPL_"+name] = given[name]
		case known[name]:
			values[name] = given[name]
		default:
			info.NoTemplate(name)
		}
	}
	return values
}
