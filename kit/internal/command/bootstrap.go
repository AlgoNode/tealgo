package command

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/joho/godotenv"
	"github.com/spf13/cobra"
	"golang.org/x/mod/semver"

	"github.com/AlgoNode/tealgo/kit/internal/build"
	"github.com/AlgoNode/tealgo/kit/internal/files"
	"github.com/AlgoNode/tealgo/kit/internal/project"
	"github.com/AlgoNode/tealgo/tealtest/devnode"
)

// algokit is the version whose commands and project file tealgokit follows.
const algokit = "v2.10.2"

// installer gets the packages of a project.
type installer struct {
	name, language string
	file           string   // that the project must have
	locks          []string // files that only this one writes
	install, ci    []string // ci if there is a lock file, so that nothing changes it
	get            string   // where to get the program
}

// installers in the order in which their lock files count.
var installers = []installer{
	{"bun", "typescript", "package.json", []string{"bun.lock", "bun.lockb"}, []string{"install"}, []string{"install", "--frozen-lockfile"}, "https://bun.sh"},
	{"pnpm", "typescript", "package.json", []string{"pnpm-lock.yaml"}, []string{"install"}, []string{"install", "--frozen-lockfile"}, "https://pnpm.io"},
	{"npm", "typescript", "package.json", []string{"package-lock.json"}, []string{"install"}, []string{"ci"}, "https://nodejs.org"},
	{"uv", "python", "pyproject.toml", []string{"uv.lock"}, []string{"sync"}, []string{"sync", "--locked"}, "https://docs.astral.sh/uv"},
	{"poetry", "python", "pyproject.toml", []string{"poetry.lock", "poetry.toml"}, []string{"install"}, []string{"install"}, "https://python-poetry.org"},
}

type bootstrapping struct {
	force, ci bool
}

func (a *app) bootstrapCommand() *cobra.Command {
	b := &bootstrapping{}
	c := group("bootstrap", "Install what a project needs")
	c.PersistentFlags().BoolVar(&b.force, "force", false, "go on if the project wants a later AlgoKit than tealgokit follows")
	mode := func(c *cobra.Command, run func() error) *cobra.Command {
		var ask *bool
		either(c.Flags(), &ask, "interactive", "non-interactive", "ask for missing values, the default with a terminal and without the variable CI")
		c.Flags().VarPF(choice{&ask, false}, "ci", "", "the same as --non-interactive").NoOptDefVal = "true"
		c.Flags().VarPF(choice{&ask, true}, "no-ci", "", "the same as --interactive").NoOptDefVal = "true"
		c.Args = noArgs
		c.RunE = func(*cobra.Command, []string) error {
			b.ci = os.Getenv("CI") != ""
			if ask != nil {
				b.ci = !*ask
			}
			if err := a.fits(b); err != nil {
				return err
			}
			return run()
		}
		return c
	}
	var only []string
	var kind string
	all := mode(&cobra.Command{Use: "all", Short: "Install everything for the project, or for each project of the workspace"}, func() error {
		if err := checkKind(kind); err != nil {
			return err
		}
		here, err := os.Getwd()
		if err != nil {
			return err
		}
		p, err := project.Load(here)
		if err != nil {
			return err
		}
		if !p.Found {
			a.note("Warning: there is no %s here", project.Name)
		}
		if p.Type != project.Workspace {
			if len(only) > 0 || kind != "" {
				if len(a.choose([]*project.Project{p}, only, kind)) == 0 {
					return nil
				}
			}
			return a.bootstrapAll(b, here)
		}
		members, err := p.Members()
		if err != nil {
			return err
		}
		if len(only) == 0 && kind == "" {
			if err := a.bootstrapAll(b, here); err != nil {
				return err
			}
		}
		for _, m := range a.choose(members, only, kind) {
			if err := a.bootstrapAll(b, m.Dir); err != nil {
				return err
			}
		}
		return nil
	})
	all.Flags().StringArrayVarP(&only, "project-name", "p", nil, "only this project, can be repeated")
	all.Flags().StringVarP(&kind, "type", "t", "", "only projects of this type: "+strings.Join(kinds, ", "))
	c.AddCommand(all, mode(&cobra.Command{Use: "env", Short: "Copy .env.template to .env and ask for the empty values"}, func() error {
		return a.bootstrapEnv(b, ".")
	}), &cobra.Command{Use: "go", Short: "Get the Go modules and a node for the tests", Args: noArgs, RunE: func(*cobra.Command, []string) error {
		return a.bootstrapGo(".")
	}})
	for _, i := range installers {
		c.AddCommand(mode(&cobra.Command{Use: i.name, Short: "Get the packages with " + i.name}, func() error {
			if !exists(i.file) {
				a.note("There is no %s, so there is nothing to do for %s", i.file, i.name)
				return nil
			}
			return a.packages(b, i, ".")
		}))
	}
	return c
}

func exists(parts ...string) bool {
	_, err := os.Stat(filepath.Join(parts...))
	return err == nil
}

// fits checks the version that the project of the current directory wants.
func (a *app) fits(b *bootstrapping) error {
	p, err := project.Load(".")
	if err != nil {
		return err
	}
	if v := "v" + strings.TrimPrefix(p.AlgoKit, "v"); semver.Compare(v, algokit) > 0 {
		if !b.force {
			return fmt.Errorf("%s wants AlgoKit %s, and tealgokit follows %s. --force goes on", p.File(), v, algokit)
		}
		a.note("Warning: %s wants AlgoKit %s, and tealgokit follows %s", p.File(), v, algokit)
	}
	return nil
}

// bootstrapAll does each step that a directory needs.
func (a *app) bootstrapAll(b *bootstrapping, dir string) error {
	p, err := project.Load(dir)
	if err != nil {
		return err
	}
	if err := a.bootstrapEnv(b, dir); err != nil {
		return err
	}
	if exists(dir, "go.mod") {
		if err := a.bootstrapGo(dir); err != nil {
			return err
		}
	}
	for _, language := range []string{"python", "typescript"} {
		file := map[string]string{"python": "pyproject.toml", "typescript": "package.json"}[language]
		if !exists(dir, file) {
			continue
		}
		name, err := a.manager(p, language)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(installers, func(i installer) bool { return i.name == name })
		if err := a.packages(b, installers[i], dir); err != nil {
			return err
		}
	}
	return nil
}

// manager returns the package manager for a language: that of the project file,
// or the one that made the lock file, or the setting of the user. AlgoKit lets
// the setting win over a lock file, which then has no effect.
func (a *app) manager(p *project.Project, language string) (string, error) {
	named, s, fallback := p.Python, pyManager, "uv"
	if language == "typescript" {
		named, s, fallback = p.Script, jsManager, "npm"
	}
	if named != "" {
		if !slices.ContainsFunc(installers, func(i installer) bool { return i.name == named && i.language == language }) {
			return "", fmt.Errorf("%s: package_manager: tealgokit does not know %s", p.File(), named)
		}
		return named, nil
	}
	for _, i := range installers {
		for _, lock := range i.locks {
			if i.language == language && exists(p.Dir, lock) {
				return i.name, nil
			}
		}
	}
	chosen, err := s.get()
	return cmp.Or(chosen, fallback), err
}

func (a *app) packages(b *bootstrapping, i installer, dir string) error {
	step := i.install
	if b.ci && slices.ContainsFunc(i.locks, func(lock string) bool { return exists(dir, lock) }) {
		step = i.ci
	}
	return a.step(dir, i.get, append([]string{i.name}, step...)...)
}

// step runs a program in a directory. get says where to find it.
func (a *app) step(dir, get string, args ...string) error {
	if _, err := exec.LookPath(args[0]); err != nil {
		return fmt.Errorf("%s is missing, see %s", args[0], get)
	}
	a.note("%s: %s", build.Show(dir), joinCommand(args...))
	c := exec.Command(args[0], args[1:]...)
	c.Dir, c.Stdin, c.Stdout, c.Stderr = dir, os.Stdin, a.err, a.err
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s: %w", joinCommand(args...), err)
	}
	return nil
}

// tooOld runs a node for a moment and returns an error if it cannot run tests
// for AVM 14.
func tooOld(program string) error {
	dir, err := os.MkdirTemp("", "tealgokit-node-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	n, err := devnode.Run(program, dir, 14, nil)
	if err != nil {
		return err
	}
	defer n.Stop()
	return devnode.Check(context.Background(), n.Algod, n.Faucet.Address)
}

// bootstrapGo gets the modules, and the node if the module has contract tests
// and tealtest would find none or one that is too old for AVM 14.
func (a *app) bootstrapGo(dir string) error {
	if !exists(dir, "go.mod") {
		a.note("There is no go.mod, so there is nothing to do for Go")
		return nil
	}
	if err := a.step(dir, "https://go.dev/dl", "go", "mod", "download"); err != nil {
		return err
	}
	c := exec.Command("go", "list", "-m", "github.com/AlgoNode/tealgo/tealtest")
	c.Dir = dir
	if c.Run() != nil {
		return nil // no contract tests
	}
	if program, err := devnode.Find(); err == nil {
		// One that the user chose stays, and the tests say what is wrong with it.
		if os.Getenv("TEALGO_ALGOD") != "" {
			return nil
		}
		if err = tooOld(program); err == nil {
			return nil
		}
		a.note("%s is %v. The right one goes beside it to ~/.cache/tealgo", program, err)
	}
	if text := noNode(runtime.GOOS); text != "" {
		a.note("%s", text)
		return nil
	}
	return a.node()
}

// nodeScript is tealtest/node.sh. The project names the module tealtest, so its
// file can be of anybody, and this one is that of the program.
//
//go:embed node.sh
var nodeScript []byte

// node gets the node for the tests, in an empty directory.
func (a *app) node() error {
	dir, err := os.MkdirTemp("", "tealgokit-node-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "node.sh"), nodeScript, 0o600); err != nil {
		return err
	}
	return a.step(dir, "docs/CLIENTS.md of TealGo", "bash", "node.sh")
}

// noNode says how to run contract tests on a system for which nobody builds a node.
func noNode(system string) string {
	if system == "linux" || system == "darwin" {
		return ""
	}
	return "No node is built for " + system + ", so contract tests need a running network: tealgokit localnet start --avm 13, or 14 as the tests want, and TEALGO_LOCALNET=http://localhost:4001 in the environment"
}

var empty = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_]\w*)\s*=\s*$`)

// bootstrapEnv copies .env.template to .env with a value for each empty entry.
func (a *app) bootstrapEnv(b *bootstrapping, dir string) error {
	from, to := filepath.Join(dir, ".env.template"), filepath.Join(dir, ".env")
	text, err := os.ReadFile(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := files.Check(dir, to); err != nil && !exists(to) { // a link to nothing yet
		return err
	}
	if exists(to) {
		a.note("%s exists already, so it stays as it is", build.Show(to))
		return nil
	}
	var out bytes.Buffer
	var above []string
	for s := bufio.NewScanner(bytes.NewReader(text)); s.Scan(); {
		line := s.Text()
		m := empty.FindStringSubmatch(line)
		switch {
		case m == nil:
			if above = append(above, strings.TrimSpace(strings.TrimPrefix(line, "#"))); !strings.HasPrefix(line, "#") {
				above = nil
			}
		case b.ci:
			a.note("Warning: %s has no value in %s", m[1], build.Show(to))
		case !terminal():
			return fmt.Errorf("%s needs a value for %s. Without a terminal, --ci leaves it empty", build.Show(to), m[1])
		default:
			value := ""
			if err := question(huh.NewInput().Title("Value for " + m[1]).Description(strings.Join(above, "\n")).Value(&value)); err != nil {
				return err
			}
			if line, err = godotenv.Marshal(map[string]string{m[1]: value}); err != nil {
				return err
			}
		}
		out.WriteString(line + "\n")
	}
	if err := files.Create(dir, to, out.Bytes(), 0o600); err != nil {
		return err
	}
	a.note("Made %s from %s", build.Show(to), build.Show(from))
	return nil
}
