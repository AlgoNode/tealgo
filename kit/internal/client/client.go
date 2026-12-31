// Package client generates typed clients with the generators of AlgoKit.
package client

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/kit/internal/build"
)

// Languages are those of the clients.
var Languages = []string{"python", "typescript"}

// generator is a program of AlgoKit for one language.
type generator struct{ pkg, version, program, end string }

// generators has the only place for their versions, which are those that the
// tests of TealGo use, see docs/CLIENTS.md.
var generators = map[string]generator{
	"typescript": {"@algorandfoundation/algokit-client-generator", "6.0.2", "algokitgen", ".ts"},
	"python":     {"algokit-client-generator", "2.2.0", "algokitgen-py", ".py"},
}

// Extension is the end of the name of a client.
func Extension(language string) string { return generators[language].end }

// Generator says how to make a client.
type Generator struct {
	Language string
	Version  string // or empty for the one of the project, else that of the tests
	Manager  string // of packages, which gets the generator if the project has none
	Dir      string // of the project
	Out      io.Writer
	Verbose  bool // show what the generator says also if all is well
}

// Find returns the interface files below a directory: one for each build, and
// ARC-32 only where there is no ARC-56.
func Find(dir string) (specs []string, err error) {
	err = filepath.WalkDir(dir, func(name string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && name == dir {
			return nil
		}
		if err != nil {
			return err
		}
		if e.IsDir() {
			if name != dir && build.Ignored(name) {
				return fs.SkipDir
			}
			return nil
		}
		if beside, ok := strings.CutSuffix(name, ".arc56.json"); ok && e.Type().IsRegular() && !IsBuild(filepath.Join(beside, build.Interface)) {
			specs = append(specs, name) // and not the copy beside a build
		}
		if e.Name() == "application.json" {
			specs = append(specs, name)
		}
		if arc56 := strings.TrimSuffix(name, ".arc32.json") + ".arc56.json"; strings.HasSuffix(name, ".arc32.json") {
			if _, err := os.Stat(arc56); err != nil {
				specs = append(specs, name)
			}
		}
		return nil
	})
	return specs, err
}

// Spec is an interface file.
type Spec struct {
	Path     string
	Contract string // its name
	Dir      string // of the file, or around the directory of a build of TealGo
	Build    bool   // it is one of TealGo
	ARC32    bool
	text     []byte
}

// IsBuild reports whether a path is the interface file of a build of TealGo.
func IsBuild(name string) bool {
	return filepath.Base(name) == build.Interface && isFile(name) && isFile(filepath.Join(filepath.Dir(name), "manifest.json"))
}

// ErrNoInterface is the error for a file that is missing or no interface.
var ErrNoInterface = errors.New("no interface file")

// parts are the files of a build that Read joins.
var parts = []string{"manifest.json", build.Interface, "approval.bin", "clear.bin", "approval.map.json", "clear.map.json"}

// Read reads an interface file, for a build of TealGo with its programs and
// messages. Nobody compared that build with its source.
func Read(name string) (s *Spec, err error) {
	s = &Spec{Path: name, Dir: filepath.Dir(name), Build: IsBuild(name)}
	if s.text, err = os.ReadFile(name); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoInterface, err)
	}
	if s.Build {
		files := map[string][]byte{}
		for _, one := range parts {
			if files[one], err = os.ReadFile(filepath.Join(s.Dir, one)); err != nil {
				return nil, err
			}
		}
		return Made(name, files)
	}
	return s, s.named()
}

// Made is the interface of a build of TealGo from files in memory. The name says
// where the build is.
func Made(name string, files map[string][]byte) (s *Spec, err error) {
	dir := filepath.Dir(name)
	s = &Spec{Path: name, Dir: filepath.Dir(dir), Build: true}
	if s.text, err = compiler.ClientSpec(files); err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	return s, s.named()
}

// named reads the name of the contract and which standard the text follows.
func (s *Spec) named() error {
	var file struct {
		Name     string
		Contract struct{ Name string } // ARC-32
	}
	if err := json.Unmarshal(s.text, &file); err != nil {
		return fmt.Errorf("%w: %w", ErrNoInterface, err)
	}
	s.ARC32 = file.Name == ""
	s.Contract = cmp.Or(file.Name, file.Contract.Name)
	if s.Contract == "" {
		return fmt.Errorf("%w: it names no contract", ErrNoInterface)
	}
	if !regexp.MustCompile(`^[\w-]+$`).MatchString(s.Contract) {
		return fmt.Errorf("%q cannot be the name of a client", s.Contract)
	}
	return nil
}

// Text is the file, for a build of TealGo with its programs and messages.
func (s *Spec) Text() []byte { return s.text }

// Title is the name of the contract in the name of a client, as AlgoKit writes it.
func (s *Spec) Title(language string) string {
	if language == "python" {
		return Snake(s.Contract)
	}
	return s.Contract
}

// Name is the default name of the file of a client, that of AlgoKit.
func (s *Spec) Name(language string) string {
	return s.Title(language) + map[string]string{"python": "_client.py", "typescript": "Client.ts"}[language]
}

// Snake writes a name as AlgoKit does for Python.
func Snake(name string) string {
	var out strings.Builder
	runes := []rune(name)
	for i, r := range runes {
		if i > 0 && unicode.IsUpper(r) {
			before := runes[i-1]
			ends := unicode.IsUpper(before) && i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if ends || unicode.IsLower(before) || unicode.IsDigit(before) {
				out.WriteByte('_')
			}
		}
		out.WriteRune(unicode.ToLower(r))
	}
	return strings.ReplaceAll(out.String(), "-", "_")
}

// Run writes a client. Further arguments go to the generator. If the generator
// fails, the error is an *exec.ExitError.
func (g Generator) Run(s *Spec, to string, args ...string) error {
	to, err := filepath.Abs(to)
	if err != nil {
		return err
	}
	text, err := guard(s.text)
	if err != nil {
		return err
	}
	if !s.ARC32 {
		var changed []string
		if text, changed, err = rename(text, g.Language); err != nil {
			return err
		}
		if len(changed) > 0 {
			fmt.Fprintf(g.Out, "%s: the client differs, because the generator cannot write these names: %s\n", build.Show(s.Path), strings.Join(changed, ", "))
		}
	}
	tmp, err := os.MkdirTemp("", "tealgokit-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	from := filepath.Join(tmp, build.Interface)
	if s.ARC32 {
		from = filepath.Join(tmp, "contract.arc32.json")
	}
	if err := os.WriteFile(from, text, 0o600); err != nil {
		return err
	}
	return g.start(append([]string{"-a", from, "-o", to}, args...), to)
}

// Help shows the options of the generator.
func (g Generator) Help() error {
	g.Verbose = true
	return g.start([]string{"--help"}, "")
}

// start runs the generator, which must make a file.
func (g Generator) start(args []string, file string) error {
	step, err := g.command(generators[g.Language])
	if err != nil {
		return err
	}
	if g.Language == "typescript" {
		step = append(step, "generate")
	}
	c := exec.Command(step[0], append(step[1:], args...)...)
	c.Dir, c.Stdin = g.Dir, os.Stdin
	if !filepath.IsAbs(step[0]) { // from the network, so no settings of the project say from where
		cache, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(cache, 0o700); err != nil {
			return err
		}
		if c.Dir, err = os.MkdirTemp(cache, "tealgokit-generator-"); err != nil {
			return err
		}
		defer os.RemoveAll(c.Dir)
	}
	out, err := c.CombinedOutput()
	if err == nil && file != "" {
		_, err = os.Stat(file)
	}
	if err != nil || g.Verbose {
		g.Out.Write(out)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(step[0]), err)
	}
	return nil
}

// runners start a program without installing its package, by language.
var runners = map[string][]string{"typescript": {"bun", "pnpm", "npm"}, "python": {"uv", "pipx"}}

// command starts the generator: that of the project, or one from the network.
func (g Generator) command(what generator) ([]string, error) {
	here := func(name string) bool { _, err := exec.LookPath(name); return err == nil }
	// The first line of the generator for TypeScript names node. With --bun it runs in Bun.
	alone := g.Language == "typescript" && !here("node")
	if g.Version == "" {
		places := []string{"node_modules/.bin/" + what.program, ".venv/bin/" + what.program}
		if runtime.GOOS == "windows" {
			places = []string{ // npm and pnpm make .cmd, Bun makes .exe
				"node_modules/.bin/" + what.program + ".cmd", "node_modules/.bin/" + what.program + ".exe", ".venv/Scripts/" + what.program + ".exe"}
		}
		for _, place := range places {
			if path := filepath.Join(g.Dir, filepath.FromSlash(place)); isFile(path) {
				if bun, err := exec.LookPath("bun"); alone && err == nil && runtime.GOOS != "windows" { // where .bin has programs, not scripts
					return []string{bun, "--bun", path}, nil
				}
				return []string{path}, nil
			}
		}
	}
	runner, all := g.Manager, runners[g.Language]
	if !slices.Contains(all, runner) || !here(runner) { // nothing is installed, so another one does
		i := slices.IndexFunc(all, here)
		if i < 0 {
			return nil, fmt.Errorf("the generator of %s clients needs one of these programs: %s", g.Language, strings.Join(all, ", "))
		}
		runner = all[i]
	}
	version := cmp.Or(g.Version, what.version)
	switch runner {
	case "bun":
		step := []string{"bun", "x", "--package", what.pkg + "@" + version, what.program}
		if alone {
			step = slices.Insert(step, 1, "--bun")
		}
		return step, nil
	case "pnpm":
		return []string{"pnpm", "--package=" + what.pkg + "@" + version, "dlx", what.program}, nil
	case "npm":
		return []string{"npm", "exec", "--yes", "--package=" + what.pkg + "@" + version, "--", what.program}, nil
	case "uv":
		return []string{"uv", "tool", "run", "--from", what.pkg + "==" + version, what.program}, nil
	}
	return []string{"pipx", "run", "--spec", what.pkg + "==" + version, what.program}, nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
