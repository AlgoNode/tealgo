package build

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/kit/internal/project"
)

// Language of a contract.
type Language string

const (
	TealGo Language = "tealgo"
	Python Language = "python"
)

var extensions = map[string]Language{".go": TealGo, ".py": Python}

// Source is a file with a contract, as far as one can tell without a compiler.
type Source struct {
	Path     string // absolute
	Show     string // as messages name it
	Out      string // directory for the directories of its contracts
	Base     string // directory below which no link may lead to them
	Language Language
}

// Where says which contracts to take and where their builds go.
type Where struct {
	Only  Language // or empty for all
	Out   string   // directory for the builds instead of that of the project
	Below bool     // Out starts at each path, as with PuyaPy
}

// ErrPath is the kind of error that a wrong path gives.
var ErrPath = errors.New("no contract file")

// A line like this makes a file a contract. A Python file needs both.
var (
	directive = regexp.MustCompile(`(?m)^//tealgo:(app|lsig)\b`)
	imports   = regexp.MustCompile(`(?m)^\s*(from\s+algopy\b|import\s.*\balgopy\b)`)
	declares  = regexp.MustCompile(`(?m)^(class\s+\w+\s*\(|@(\w+\.)*logicsig\b)`)
)

// Find returns the contracts of files and directories, sorted within each. A
// file that is named goes to the compiler without a look at its text.
func Find(paths []string, where Where) (all []*Source, err error) {
	seen := map[string]bool{}
	add := func(path, base string) error {
		if seen[path] {
			return nil
		}
		seen[path] = true
		s := &Source{Path: path, Show: Show(path), Language: extensions[filepath.Ext(path)]}
		s.Out, s.Base, err = where.out(path, base)
		all = append(all, s)
		return err
	}
	for _, name := range paths {
		path, err := filepath.Abs(name)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrPath, err)
		}
		if !info.IsDir() {
			language, ok := extensions[filepath.Ext(path)]
			if !ok || where.Only != "" && where.Only != language {
				return nil, fmt.Errorf("%w: %s does not end with %s", ErrPath, name, where.endings())
			}
			if err := add(path, filepath.Dir(path)); err != nil {
				return nil, err
			}
			continue
		}
		p, err := project.Find(path)
		if err != nil {
			return nil, err
		}
		err = filepath.WalkDir(path, func(at string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.IsDir() {
				if at != path && (Ignored(at) || at == p.Output()) {
					return filepath.SkipDir
				}
				return nil
			}
			if ok, err := where.wants(at, e); !ok {
				return err
			}
			return add(at, path)
		})
		if err != nil {
			return nil, err
		}
	}
	return all, nil
}

func (w Where) endings() string {
	switch w.Only {
	case TealGo:
		return ".go"
	case Python:
		return ".py"
	}
	return ".go or .py"
}

// Ignored reports whether a directory holds the work of others or of tools.
func Ignored(dir string) bool {
	name := filepath.Base(dir)
	if strings.HasPrefix(name, ".") || slices.Contains([]string{"node_modules", "vendor", "__pycache__"}, name) {
		return true
	}
	_, err := os.Stat(filepath.Join(dir, "pyvenv.cfg"))
	return err == nil
}

// wants reports whether a file below a directory looks like a contract. Tests
// can have one in a text, so they never do.
func (w Where) wants(path string, e fs.DirEntry) (bool, error) {
	language, ok := extensions[filepath.Ext(path)]
	name := strings.TrimSuffix(e.Name(), filepath.Ext(path))
	if !ok || !e.Type().IsRegular() || w.Only != "" && w.Only != language || strings.HasSuffix(name, "_test") {
		return false, nil
	}
	if language == Python && (strings.HasPrefix(name, "test_") || name == "conftest") {
		return false, nil
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	if language == Python {
		return imports.Match(text) && declares.Match(text), nil
	}
	return directive.Match(text), nil
}

// out returns the directory for the builds of a file. It mirrors the place of
// the file: below the path that the user gave if he also gave an output, else
// below the parent of the output of its project, else below the project. The
// second result is the directory that the user or the project named.
func (w Where) out(path, base string) (at, from string, err error) {
	dir := filepath.Dir(path)
	if w.Out != "" {
		out := w.Out
		if from, err = os.Getwd(); err != nil {
			return "", "", err
		}
		if filepath.IsAbs(out) {
			from = out
		}
		if w.Below && !filepath.IsAbs(out) {
			out, from = filepath.Join(base, out), base
		}
		out, err := filepath.Abs(out)
		return filepath.Join(out, relative(base, dir)), from, err
	}
	p, err := project.Find(dir)
	if err != nil {
		return "", "", err
	}
	if !p.Found {
		if p.Dir, err = os.Getwd(); err != nil {
			return "", "", err
		}
		if !inside(p.Dir, dir) {
			p.Dir = base
		}
	}
	out := p.Output()
	if parent := filepath.Dir(out); inside(parent, dir) && inside(p.Dir, parent) {
		return filepath.Join(out, relative(parent, dir)), p.Dir, nil
	}
	return filepath.Join(out, relative(p.Dir, dir)), p.Dir, nil
}

// Read returns the text of the source.
func (s *Source) Read() ([]byte, error) {
	text, err := os.ReadFile(s.Path)
	if err != nil {
		return nil, fmt.Errorf("%s:1:1: E_INPUT: %w", s.Show, err)
	}
	return text, nil
}

func relative(base, path string) string {
	name, err := filepath.Rel(base, path)
	if err != nil {
		return ""
	}
	return name
}

// inside reports whether path is dir or below it.
func inside(dir, path string) bool {
	name, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(name)
}

// Show returns the shorter form of an absolute path: from the current directory
// if it is below, else as it is.
func Show(path string) string {
	if here, err := os.Getwd(); err == nil && inside(here, path) {
		return relative(here, path)
	}
	return path
}
