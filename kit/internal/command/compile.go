package command

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/kit/internal/build"
	"github.com/AlgoNode/tealgo/kit/internal/project"
)

// options are the options of a build. compile and the commands below it share
// one set, so an option counts before and after the name of the language.
type options struct {
	out, version, lookup string
	avm, level           int
	templates            values
	strict               bool
}

// values collects the values of an option that can be repeated. All the flags for
// it share one list. Those of pflag start a list of their own.
type values []string

func (v *values) String() string { return "" }
func (v *values) Type() string   { return "NAME=VALUE" }
func (v *values) Set(text string) error {
	*v = append(*v, text)
	return nil
}

func compileCommand(a *app) *cobra.Command {
	o := &options{}
	c := &cobra.Command{
		Use:   "compile [flags] [PATH]...",
		Short: "Build contracts written in TealGo or Algorand Python",
		Long: "Builds the contracts of the project, or of the files and directories that you name. Each\n" +
			"contract gets a directory with the files of tealgo build. Files that are no contracts are\n" +
			"left out, and an error in one contract does not stop the others.",
		RunE: func(_ *cobra.Command, args []string) error { return a.compile(o, build.Where{Out: o.out}, args) },
	}
	o.add(c, "directory for the builds, by default project.artifacts of the project file or artifacts")

	tealgo := &cobra.Command{
		Use: "tealgo [flags] [PATH]...", Short: "Build only the TealGo contracts",
		RunE: func(_ *cobra.Command, args []string) error {
			return a.compile(o, build.Where{Only: build.TealGo, Out: o.out}, args)
		},
	}
	o.add(tealgo, "directory for the builds, by default project.artifacts of the project file or artifacts")

	var wanted []string // files that the user does not want but gets
	python := &cobra.Command{
		Use: "python [flags] [PATH]...", Aliases: []string{"py"}, Short: "Build only the Algorand Python contracts",
		Long: "Builds Algorand Python contracts without Python. The options of PuyaPy for files that a build\n" +
			"always has are accepted, such as --output-bytecode, and so are those against files that it\n" +
			"never has, such as --no-output-arc32.",
		RunE: func(c *cobra.Command, args []string) error {
			for _, name := range wanted {
				if c.Flags().Changed(name) {
					a.note("--%s has no effect, a build always has all its files", name)
				}
			}
			return a.compile(o, build.Where{Only: build.Python, Out: o.out, Below: true}, args)
		},
	}
	o.add(python, "directory for the builds, starting at each PATH as with PuyaPy")
	accept := func(name string) {
		python.Flags().Bool(name, false, "")
		python.Flags().Lookup(name).Hidden = true
	}
	for _, kind := range []string{"teal", "source-map", "arc56", "bytecode"} {
		accept("output-" + kind)
		accept("no-output-" + kind)
		wanted = append(wanted, "no-output-"+kind)
	}
	for _, kind := range []string{"arc32", "client", "assembly-report"} {
		accept("no-output-" + kind)
	}
	c.AddCommand(tealgo, python)
	return c
}

func (o *options) add(c *cobra.Command, out string) {
	f := c.Flags()
	f.StringVar(&o.out, "out-dir", "", out)
	f.IntVar(&o.avm, "target-avm-version", avm.V14.Version, "program version, 13 or 14")
	f.IntVarP(&o.level, "optimization-level", "O", 1, "0 leaves out the optimizer, 2 is the same as 1")
	f.VarP(&o.templates, "template-var", "T", "template value, can be repeated")
	f.VarP(&o.templates, "define", "D", "the same, as in tealgo build")
	f.StringVar(&o.lookup, "lookup", compiler.Lookups[0], "how a TealGo program finds the method: "+strings.Join(compiler.Lookups, ", "))
	f.BoolVar(&o.strict, "strict", false, "do not write a TealGo contract with a finding of vet, and name its hints")
	f.StringVarP(&o.version, "version", "v", "", "stop unless the compiler has this version")
	f.Lookup("define").Hidden = true
}

// compiler checks the options. An error never shows a template value.
func (o *options) compiler() (all compiler.Options, err error) {
	if !slices.Contains(avm.Versions, o.avm) {
		return all, wrong("Invalid value for '--target-avm-version': %d is not one of %v.", o.avm, avm.Versions)
	}
	if o.level < 0 || o.level > 2 {
		return all, wrong("Invalid value for '--optimization-level': %d is not one of 0, 1, 2.", o.level)
	}
	if !slices.Contains(compiler.Lookups, o.lookup) {
		return all, wrong("Invalid value for '--lookup': '%s' is not one of %s.", o.lookup, strings.Join(compiler.Lookups, ", "))
	}
	if o.level == 0 && o.lookup == "cheap" {
		return all, wrong("--lookup cheap needs the optimizer.")
	}
	all = compiler.Options{AVM: o.avm, Plain: o.level == 0, Lookup: o.lookup, Templates: map[string]string{}}
	for _, one := range o.templates {
		name, value, ok := strings.Cut(one, "=")
		if !ok || name == "" {
			return all, wrong("A template value is NAME=VALUE.")
		}
		if _, twice := all.Templates[name]; twice {
			return all, wrong("The template value %s is given twice.", name)
		}
		all.Templates[name] = value
	}
	if want := strings.TrimPrefix(o.version, "v"); want != "" && want != compiler.Version {
		return all, fmt.Errorf("this program has the compiler TealGo %s and runs no other, so not %s", compiler.Version, o.version)
	}
	return all, nil
}

// paths returns what to look at if the user names nothing: the project, or the
// contract projects of a workspace.
func (a *app) paths(args []string) ([]string, error) {
	p, members, err := a.project()
	if err != nil || len(args) > 0 {
		return args, err
	}
	if p.Type != project.Workspace {
		return []string{p.Dir}, nil
	}
	for _, m := range members {
		if cmp.Or(m.Type, project.Contract) == project.Contract {
			args = append(args, m.Dir)
		} else {
			a.debug("%s: left out, a project of type %s", m.Title(), m.Type)
		}
	}
	return args, nil
}

// find is build.Find with the exit code of a wrong command line for a wrong path.
func find(paths []string, where build.Where) ([]*build.Source, error) {
	sources, err := build.Find(paths, where)
	if errors.Is(err, build.ErrPath) {
		return nil, exit{exitUsage, err, true}
	}
	return sources, err
}

func (a *app) compile(o *options, where build.Where, args []string) error {
	options, err := o.compiler()
	if err != nil {
		return err
	}
	paths, err := a.paths(args)
	if err != nil {
		return err
	}
	sources, err := find(paths, where)
	if err != nil {
		return err
	}
	results, skipped, unknown := build.Run(sources, options, o.strict)
	for _, s := range skipped {
		a.debug("%s: no contract", s.Show)
	}
	good, bad := 0, 0
	for _, r := range results {
		for _, note := range r.Notes {
			a.note("%s", note)
		}
		for _, f := range r.Vet {
			if o.strict || !f.Hint {
				a.note("%v", f)
			}
		}
		if r.Err != nil {
			bad++
			a.note("%v", r.Err)
			continue
		}
		good++
		var sizes []string
		for _, name := range []string{"approval", "clear", "program"} {
			if n, ok := r.Size[name]; ok {
				sizes = append(sizes, name+" "+strconv.Itoa(n))
			}
		}
		fmt.Fprintf(a.out, "%s: %s (%s bytes)\n", r.Source.Show, build.Show(r.Dir), strings.Join(sizes, ", "))
	}
	if len(results) == 0 {
		a.note("%s no contracts found", color.YellowString("Warning:"))
		return nil
	}
	if good > 0 {
		a.noteTarget(o.avm)
	}
	if len(unknown) > 0 {
		return fmt.Errorf("no contract has a template named %s", strings.Join(unknown, ", "))
	}
	if bad > 0 {
		return fmt.Errorf("%d of %d contracts failed", bad, good+bad)
	}
	return nil
}

// noteTarget says that a build is not for MainNet.
func (a *app) noteTarget(version int) {
	if version > avm.MainNet {
		a.note("note: MainNet and TestNet do not accept AVM %d yet, use --target-avm-version %d for them", version, avm.MainNet)
	}
}
