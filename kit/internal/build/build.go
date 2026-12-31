// Package build finds the contracts of a project in both languages, builds
// them and writes the files of tealgo build.
package build

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/AlgoNode/tealgo/algopy"
	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/front"
)

// Result is one contract, or a source that has none because of Err.
type Result struct {
	Source *Source
	Dir    string // with the files
	Size   map[string]int
	Vet    []front.Finding   // of the static checks, for TealGo
	Notes  []string          // about programs without the optimizer, see compiler.Artifact
	AVM    int               // version of the programs that were written now
	Why    string            // Fit had to write them, or empty
	Files  map[string][]byte // what the compiler writes now, or nil if Check compiled nothing
	Err    error
}

// contract is a build that is not written yet.
type contract struct {
	name string
	*compiler.Artifact
}

// built is what comes of one source.
type built struct {
	contracts []contract
	unknown   []string // template values that it does not declare
	skipped   bool     // the source has no contract after all
	err       error
}

// Run builds the sources and writes each contract. The results are in the order
// of the sources. It also returns the sources without a contract and the
// template values that no source declares. A strict build does not write a
// contract with a finding of the static checks, and none that fell back.
func Run(sources []*Source, options compiler.Options, strict bool) (results []Result, skipped []*Source, unknown []string) {
	all := make([]built, len(sources))
	parallel(len(all), func(i int) { all[i] = compile(sources[i], options) })

	for name := range options.Templates {
		if len(all) > 0 && !slices.ContainsFunc(all, func(b built) bool { return !b.skipped && !slices.Contains(b.unknown, name) }) {
			unknown = append(unknown, name)
		}
	}
	slices.Sort(unknown)

	taken := map[string]*Source{}
	for i, s := range sources {
		switch b := all[i]; {
		case b.skipped:
			skipped = append(skipped, s)
		case b.err != nil:
			results = append(results, Result{Source: s, Err: b.err})
		default:
			for _, c := range b.contracts {
				results = append(results, write(taken, s, c, strict))
			}
		}
	}
	return results, skipped, unknown
}

func parallel(n int, do func(int)) {
	var group sync.WaitGroup
	free := make(chan bool, max(1, min(runtime.GOMAXPROCS(0), runtime.NumCPU()-1)))
	for i := range n {
		free <- true
		group.Go(func() {
			defer func() { <-free }()
			do(i)
		})
	}
	group.Wait()
}

func write(taken map[string]*Source, s *Source, c contract, strict bool) Result {
	r := Result{Source: s, Dir: filepath.Join(s.Out, c.name), Size: c.Size, Vet: c.Vet, Notes: c.Notes(), AVM: c.Target.Version}
	for i := range r.Vet {
		r.Vet[i].File = s.Name(r.Vet[i].File)
	}
	if n := findings(r.Vet); strict && n > 0 {
		r.Err = fmt.Errorf("%s: nothing is written, because --strict takes no findings, see docs/VET.md: %d here", s.Show, n)
	} else if strict && len(r.Notes) > 0 {
		r.Err = fmt.Errorf("%s: %s", s.Show, compiler.NoFallback)
	} else if r.Err = claim(taken, r.Dir, s); r.Err == nil {
		if s.Language == Python && c.Files[Interface] != nil {
			r.Err = publishWithInterface(s, r.Dir, c)
		} else {
			r.Err = publish(s, r.Dir, c.Files)
		}
	}
	return r
}

func findings(all []front.Finding) (n int) {
	for _, f := range all {
		if !f.Hint {
			n++
		}
	}
	return n
}

// claim takes a directory for a source. No contract may write to the directory
// of another one or below it, also where names differ only in case.
func claim(taken map[string]*Source, dir string, s *Source) error {
	key := strings.ToLower(dir)
	for other, by := range taken {
		if inside(other, key) || inside(key, other) {
			return fmt.Errorf("%s: its directory %s is in the way of that of %s, build one of them with --out-dir", s.Show, dir, by.Show)
		}
	}
	taken[key] = s
	return nil
}

// compile builds one source. A panic of a compiler is an error of that source.
func compile(s *Source, options compiler.Options) (b built) {
	defer func() {
		if fault := recover(); fault != nil {
			b = built{err: fmt.Errorf("%s: the compiler failed: %v", s.Show, fault)}
		}
	}()
	text, err := s.Read()
	if err != nil {
		return built{err: err}
	}
	if s.Language == Python {
		all, unknown, err := WithTemplates(options, func(options compiler.Options) ([]algopy.Contract, error) {
			return algopy.Compile(s.Path, text, options)
		})
		b.unknown = unknown
		if none(err) {
			b.skipped = true
			return b
		}
		for _, c := range all {
			b.contracts = append(b.contracts, contract{c.Name, c.Artifact})
		}
		b.err = s.Rename(err)
		return b
	}
	options.Module, options.Vet = compiler.ModuleOf(s.Path), true
	artifact, unknown, err := WithTemplates(options, func(options compiler.Options) (*compiler.Artifact, error) {
		return compiler.BuildWith(s.Path, text, options)
	})
	b.unknown, b.err = unknown, s.Rename(err)
	if err == nil {
		b.contracts = []contract{{strings.TrimSuffix(filepath.Base(s.Path), ".go"), artifact}}
	}
	return b
}

// none reports whether the only error is that a module has no contract. Of all
// errors of algopy.Compile only that one is E_INPUT.
func none(err error) bool {
	var list front.Errors
	return errors.As(err, &list) && len(list) == 1 && list[0].ID == "E_INPUT"
}

// WithTemplates calls do with the template values that a contract declares. A
// project has one set of values for all its contracts, and the compiler refuses
// a value that a contract does not know. It returns the names of those.
func WithTemplates[T any](options compiler.Options, do func(compiler.Options) (T, error)) (result T, unknown []string, err error) {
	values := map[string]string{}
	for name, value := range options.Templates {
		values[name] = value
	}
	options.Templates = values
	for {
		result, err = do(options)
		var list front.Errors
		if !errors.As(err, &list) {
			return result, unknown, err
		}
		before := len(values)
		for _, d := range list {
			if _, given := values[d.Template]; given && d.ID == "E_NAME" {
				delete(values, d.Template)
				unknown = append(unknown, d.Template)
			}
		}
		if len(values) == before {
			return result, unknown, err
		}
	}
}

// Name returns the name for a file in a message about the source. The compiler
// leaves out the directory.
func (s *Source) Name(file string) string {
	if file == filepath.Base(s.Path) {
		return s.Show
	}
	return file
}

// Rename does the same in an error.
func (s *Source) Rename(err error) error {
	var list front.Errors
	if !errors.As(err, &list) {
		return err
	}
	list = slices.Clone(list)
	for i := range list {
		list[i].File = s.Name(list[i].File)
	}
	return list
}
