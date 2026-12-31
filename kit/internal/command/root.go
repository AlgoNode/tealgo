// Package command has the commands of tealgokit. Names, options and exit codes
// are those of AlgoKit CLI 2.10.2 where it has the command.
package command

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/kit/internal/build"
	"github.com/AlgoNode/tealgo/kit/internal/network"
	"github.com/AlgoNode/tealgo/kit/internal/project"
	"github.com/AlgoNode/tealgo/kit/internal/txns"
)

// Version of the kit is that of the compiler in it.
const Version = compiler.Version

// commands lists what the kit can do, one file for each. A new command needs a
// line here and nothing else.
var commands = []func(*app) *cobra.Command{
	compileCommand,
	completionsCommand,
	configCommand,
	doctorCommand,
	generateCommand,
	initCommand,
	projectCommand,
	exploreCommand,
	goalCommand,
	localnetCommand,
	taskCommand,
	testCommand,
	vetCommand,
}

// app is what the commands share.
type app struct {
	out, err io.Writer
	verbose  bool
	quiet    bool            // no question, not even at a terminal
	told     map[string]bool // notices about project files
}

// Exit codes.
const (
	exitFailed = 1
	exitUsage  = 2
)

// exit is an error with a code of its own. Without an error the command has
// already said everything.
type exit struct {
	code  int
	err   error
	usage bool // the command line is wrong, so show how it goes
}

func (e exit) Error() string {
	if e.err == nil {
		return ""
	}
	return e.err.Error()
}

func (e exit) Unwrap() error { return e.err }

func wrong(format string, args ...any) error {
	return exit{exitUsage, fmt.Errorf(format, args...), true}
}

// Run executes one command line and returns the exit code.
func Run(args []string, out, stderr io.Writer) int {
	a := &app{out: out, err: stderr}
	root := a.root()
	root.SetArgs(joinAnswers(args))
	at, err := root.ExecuteC()
	if err == nil {
		return 0
	}
	code := exitFailed
	var e exit
	if errors.As(err, &e) {
		code = e.code
	}
	if err.Error() == "" {
		return code
	}
	if e.usage && at != nil {
		fmt.Fprintf(stderr, "Usage: %s\nTry '%s -h' for help.\n\n", strings.TrimSpace(at.UseLine()), at.CommandPath())
	}
	fmt.Fprintln(stderr, color.RedString("Error:"), err)
	return code
}

func (a *app) root() *cobra.Command {
	var colors, plain bool
	root := &cobra.Command{
		Use:   "tealgokit",
		Short: "Develop Algorand contracts in TealGo and Algorand Python",
		Long: "tealgokit takes an Algorand project from source to tested contracts, in TealGo and in\n" +
			"Algorand Python. Its commands and its project file are those of AlgoKit.",
		Version:       Version,
		SilenceErrors: true, SilenceUsage: true,
		TraverseChildren: true, // each option belongs to the command that it follows
		Args: func(c *cobra.Command, args []string) error {
			if len(args) > 0 {
				return noCommand(c, args[0])
			}
			return wrong("Missing command.")
		},
		Run: func(*cobra.Command, []string) {},
		PersistentPreRun: func(*cobra.Command, []string) {
			if colors {
				color.NoColor = false
			}
			if plain {
				color.NoColor = true
			}
		},
	}
	root.SetOut(a.out)
	root.SetErr(a.err)
	root.SetVersionTemplate("{{.Name}}, version {{.Version}}\n")
	root.SetHelpCommand(&cobra.Command{Hidden: true})
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		var unknown *pflag.NotExistError
		if errors.As(err, &unknown) {
			var names []string
			c.Flags().VisitAll(func(f *pflag.Flag) {
				if !f.Hidden {
					names = append(names, f.Name)
				}
			})
			err = fmt.Errorf("%w.%s", err, meant("--", unknown.GetSpecifiedName(), names))
		}
		return exit{exitUsage, err, true}
	})
	flags := root.Flags()
	flags.BoolVarP(&a.verbose, "verbose", "v", false, "say more about what is done")
	flags.BoolVar(&colors, "color", false, "force colors")
	flags.BoolVar(&plain, "no-color", false, "no colors")
	flags.Bool("skip-version-check", false, "accepted as in AlgoKit, there is no version check to skip")
	flags.Bool("version", false, "show the version")
	root.MarkFlagsMutuallyExclusive("color", "no-color")
	for _, c := range commands {
		root.AddCommand(c(a))
	}
	return root
}

// group makes a command that only holds others. As in AlgoKit it shows its help
// if no command follows.
func group(use, short string, children ...*cobra.Command) *cobra.Command {
	c := &cobra.Command{
		Use: use, Short: short,
		Args: func(c *cobra.Command, args []string) error {
			if len(args) > 0 {
				return noCommand(c, args[0])
			}
			return nil
		},
		RunE: func(c *cobra.Command, _ []string) error { return c.Help() },
	}
	c.AddCommand(children...)
	return c
}

func noCommand(c *cobra.Command, name string) error {
	var names []string
	for _, child := range c.Commands() {
		if child.IsAvailableCommand() {
			names = append(names, child.Name())
		}
	}
	return wrong("No such command '%s'.%s", name, meant("", name, names))
}

// meant asks if one of the names was meant. Cobra knows which are near, but only
// for commands.
func meant(before, name string, names []string) string {
	all := &cobra.Command{SuggestionsMinimumDistance: min(2, len(name)/3)}
	for _, n := range names {
		all.AddCommand(&cobra.Command{Use: n, Run: func(*cobra.Command, []string) {}})
	}
	near := all.SuggestionsFor(name)
	if len(near) == 0 {
		return ""
	}
	return " Did you mean " + before + strings.Join(near, " or "+before) + "?"
}

// noProject says that a command did not find the project that it needs.
var noProject = fmt.Sprintf("there is no %s here or above. Go to the directory of a project, or make one with tealgokit init", project.Name)

// noArgs refuses arguments with the exit code of a wrong command line.
func noArgs(_ *cobra.Command, args []string) error {
	if len(args) > 0 {
		return wrong("Got unexpected extra argument (%s)", args[0])
	}
	return nil
}

func (a *app) note(format string, args ...any) { fmt.Fprintf(a.err, format+"\n", args...) }

func (a *app) debug(format string, args ...any) {
	if a.verbose {
		a.note(format, args...)
	}
}

// about tells the user once which project file above a directory counts, since
// its commands run.
func (a *app) about(p *project.Project) {
	if p == nil || p.Notice == "" || a.told[p.Notice] {
		return
	}
	if here, err := os.Getwd(); err == nil && p.Found && p.Dir == here {
		return // the way began at a file below it
	}
	if a.told == nil {
		a.told = map[string]bool{}
	}
	a.told[p.Notice] = true
	a.note("%s", p.Notice)
}

// find is project.Find for a command that runs.
func (a *app) find(dir string) (*project.Project, error) {
	p, err := project.Find(dir)
	if err == nil {
		a.about(p)
	}
	return p, err
}

// env reads the environment files of a network. A token of the user can be for
// another server than the one that the project names, so that is said.
func (a *app) env(p *project.Project, name string) (map[string]string, error) {
	env, err := network.Env(p.Dir, name)
	for _, service := range []string{"ALGOD", "INDEXER", "KMD"} {
		at := env[service+"_SERVER"] // not the one of the environment, which comes first
		if os.Getenv(service+"_TOKEN") != "" && at != "" && at != network.Default(name, service+"_SERVER") {
			a.note("Warning: %s_TOKEN of your environment goes to the server that the project names, %s", service, txns.Text(network.At(at)))
		}
	}
	return env, err
}

// project finds the project of the current directory and its members. It names
// the keys that nobody knows, since one of them can be a slip.
func (a *app) project() (*project.Project, []*project.Project, error) {
	here, err := os.Getwd()
	if err != nil {
		return nil, nil, err
	}
	p, err := a.find(here)
	if err != nil {
		return nil, nil, err
	}
	members, err := p.Members()
	if err != nil {
		return nil, nil, err
	}
	for i, one := range append([]*project.Project{p}, members...) {
		if len(one.Unknown) > 0 && (i == 0 || one != p) {
			a.note("%s: AlgoKit has no such key, so it is ignored: %s", build.Show(one.File()), strings.Join(one.Unknown, ", "))
		}
	}
	return p, members, nil
}
