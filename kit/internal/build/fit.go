package build

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/kballard/go-shellquote"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/avm"
)

// Interface is the name of the interface file in a build.
const Interface = "contract.arc56.json"

// origin is a source file as a manifest names it, with the files that it uses.
type origin struct {
	Name, Package, SHA256 string
	Imports, Embeds       []origin
}

// made says how a build was made.
type made struct {
	Compiler        string // its version
	Input           origin
	Imports, Embeds []origin
	AVM             int
	Optimize        *int
	Lookup          string
	Templates       []struct{ Name, Value string }
}

func (m made) origins() origin {
	m.Input.Imports, m.Input.Embeds = m.Imports, m.Embeds
	return m.Input
}

// options are those of the build, so that a new one differs only by its source.
func (m made) options() compiler.Options {
	o := compiler.Options{AVM: cmp.Or(m.AVM, avm.V14.Version), Lookup: m.Lookup, Templates: map[string]string{}}
	o.Plain = m.Optimize != nil && *m.Optimize == 0
	for _, t := range m.Templates {
		o.Templates[t.Name] = t.Value
	}
	return o
}

// builds returns the builds of a source by their directories.
func (s *Source) builds() map[string]made {
	all := map[string]made{}
	entries, _ := os.ReadDir(s.Out)
	for _, e := range entries {
		dir := filepath.Join(s.Out, e.Name())
		if s.Language == TealGo && dir != s.dir() {
			continue
		}
		var m made
		text, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err == nil && json.Unmarshal(text, &m) == nil && m.Input.Name == filepath.Base(s.Path) {
			all[dir] = m
		}
	}
	return all
}

// Built reports whether the source has a build.
func (s *Source) Built() bool { return len(s.builds()) > 0 }

// dir is the directory for the build of a TealGo source.
func (s *Source) dir() string {
	return filepath.Join(s.Out, strings.TrimSuffix(filepath.Base(s.Path), ".go"))
}

// At returns the sources that are at a path or have their builds there.
func At(path string, sources []*Source) (all []*Source) {
	build := filepath.Dir(path) // if the path is a file of a build
	if name, ok := strings.CutSuffix(path, ".arc56.json"); ok && filepath.Base(path) != Interface {
		build = name
	}
	for _, s := range sources {
		dirs := slices.Collect(maps.Keys(s.builds()))
		if s.Language == TealGo {
			dirs = append(dirs, s.dir())
		}
		if inside(path, s.Path) || inside(path, s.Out) ||
			slices.ContainsFunc(dirs, func(dir string) bool { return dir == build || inside(path, dir) }) {
			all = append(all, s)
		}
	}
	return all
}

// Fit makes the builds fit their sources. A build stays as it is if the compiler
// writes the same for the present text. Any other is made again with the options
// that it had, and a missing one with those of tealgo build.
func Fit(sources []*Source) (results []Result) { return fit(sources, true, true) }

// Verify is Fit without a build. A contract whose build is missing, old or not
// what the compiler writes has an error. Nothing that the build says about itself
// counts but its options.
func Verify(sources []*Source) (results []Result) { return fit(sources, false, true) }

// Check is Verify for commands that change nothing. If a contract is one file it
// compiles nothing and takes the word of the manifest that the build came from
// this source, so whoever can change the manifest can deceive it.
func Check(sources []*Source) (results []Result) { return fit(sources, false, false) }

func fit(sources []*Source, again, full bool) (results []Result) {
	all, olds := make([]*built, len(sources)), make([]map[string]made, len(sources))
	parallel(len(all), func(i int) {
		s := sources[i]
		olds[i] = s.builds()
		options := made{}.options()
		if dirs := slices.Sorted(maps.Keys(olds[i])); len(dirs) > 0 {
			options = olds[i][dirs[0]].options()
		}
		if old, ok := olds[i][s.dir()]; ok && !full && s.Language == TealGo && len(old.Imports)+len(old.Embeds) == 0 {
			if text, err := s.Read(); err == nil && fmt.Sprintf("%x", sha256.Sum256(text)) == old.Input.SHA256 {
				return
			}
		}
		b := compile(s, options)
		all[i] = &b
	})
	taken := map[string]*Source{}
	for i, s := range sources {
		b := all[i]
		if b == nil {
			results = append(results, Result{Source: s, Dir: s.dir()})
			continue
		}
		if b.err != nil && !again && len(olds[i]) == 0 { // such as a template without a value
			b.err = fmt.Errorf("%s: there was no build. Build it first", s.Show)
		}
		if b.err != nil {
			results = append(results, Result{Source: s, Err: b.err})
		}
		for _, c := range b.contracts {
			var now made
			dir := filepath.Join(s.Out, c.name)
			old, ok := olds[i][dir]
			if err := json.Unmarshal(c.Files["manifest.json"], &now); err != nil {
				results = append(results, Result{Source: s, Err: err})
				continue
			}
			_, err := os.Stat(dir + ".arc56.json")
			whole := err == nil || s.Language != Python || c.Files[Interface] == nil
			r := Result{Source: s, Dir: dir, Files: c.Files}
			switch {
			case !ok || !whole:
				r.Why = "there was no build"
			case !reflect.DeepEqual(old.origins(), now.origins()):
				r.Why = "the source has changed since the last build"
			default:
				r.Why = c.other(dir, old.Compiler, now.Compiler)
			}
			if again && r.Why == "" && s.Language == Python && c.Files[Interface] != nil { // others read that copy
				copied, err := os.ReadFile(dir + ".arc56.json")
				if own, failed := compiler.ClientSpec(c.Files); err != nil || failed != nil || !bytes.Equal(copied, own) {
					r.Why = c.name + ".arc56.json is not the file that the compiler writes for this source"
				}
			}
			if r.Why == "" {
				results = append(results, r)
				continue
			}
			if again {
				why := r.Why
				r = write(taken, s, c, false)
				r.Why, r.Files = why, c.Files
			} else if r.Err = fmt.Errorf("%s: %s. Build it first", s.Show, r.Why); ok {
				r.Err = fmt.Errorf("%s: %s. Build it again: %s", s.Show, r.Why, s.command(old))
			}
			results = append(results, r)
		}
	}
	return results
}

// other compares both programs and the interface of a build with what the compiler
// writes now. It says what is wrong, or nothing. The other files do not count,
// because whoever gets a Result takes them from the compiler.
func (c contract) other(dir, before, now string) string {
	for _, name := range []string{"approval.bin", "clear.bin", "program.bin", Interface} {
		want, ok := c.Files[name]
		if !ok {
			continue
		}
		text, err := os.ReadFile(filepath.Join(dir, name))
		switch {
		case err != nil:
			return fmt.Sprintf("the build has no %s that can be read", name)
		case bytes.Equal(text, want) || name == Interface && compact(text) == compact(want):
		case before != now:
			return fmt.Sprintf("TealGo %q made the build, and this one, %s, writes another %s", before, now, name)
		default:
			return fmt.Sprintf("%s is not the file that the compiler writes for this source. Somebody changed the build, or another compiler made it", name)
		}
	}
	return ""
}

// compact is a JSON text without spaces. Git and editors change the ends of lines.
func compact(text []byte) string {
	var out bytes.Buffer
	if err := json.Compact(&out, text); err != nil {
		return string(text)
	}
	return out.String()
}

// command is the call that builds the source again with the options of a build.
// It leaves the values of the templates to the user, as every message does.
func (s *Source) command(m made) string {
	all := []string{"tealgokit", "compile"}
	if m.AVM != 0 && m.AVM != avm.V14.Version {
		all = append(all, "--target-avm-version", fmt.Sprint(m.AVM))
	}
	if m.Optimize != nil && *m.Optimize == 0 {
		all = append(all, "-O", "0")
	}
	if m.Lookup != "" && m.Lookup != compiler.Lookups[0] {
		all = append(all, "--lookup", m.Lookup)
	}
	for _, t := range m.Templates {
		all = append(all, "-T", t.Name+"=VALUE")
	}
	return shellquote.Join(append(all, s.Show)...)
}
