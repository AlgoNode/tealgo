package command

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/kit/internal/build"
	"github.com/AlgoNode/tealgo/kit/internal/client"
	"github.com/AlgoNode/tealgo/kit/internal/files"
	"github.com/AlgoNode/tealgo/kit/internal/project"
)

func projectCommand(a *app) *cobra.Command {
	return group("project", "Work with the projects of a workspace",
		a.bootstrapCommand(), a.callCommand(), a.deployCommand(), a.linkCommand(), a.listCommand(), a.runCommand())
}

// kinds are the values of --type.
var kinds = []string{project.Frontend, project.Contract, project.Backend}

func checkKind(kind string) error {
	if kind != "" && !slices.Contains(kinds, kind) {
		return wrong("Invalid value for '--type': '%s' is not one of %s.", kind, strings.Join(kinds, ", "))
	}
	return nil
}

// around returns the workspace of the current directory with its projects, or
// nil. AlgoKit looks from a project upwards too.
func (a *app) around(p *project.Project) (*project.Project, []*project.Project, error) {
	if p.Type != project.Workspace {
		above, err := p.Above()
		a.about(p)
		a.about(above)
		if err != nil || above == nil {
			return nil, nil, err
		}
		p = above
	}
	members, err := p.Members()
	return p, members, err
}

func (a *app) listCommand() *cobra.Command {
	return &cobra.Command{
		Use: "list [WORKSPACE_PATH]", Short: "List the projects of the workspace",
		Args: func(c *cobra.Command, args []string) error {
			if len(args) > 1 {
				return noArgs(c, args[1:])
			}
			return nil
		},
		RunE: func(_ *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			if info, err := os.Stat(dir); err != nil || !info.IsDir() {
				return wrong("Invalid value for '[WORKSPACE_PATH]': Directory '%s' does not exist.", dir)
			}
			p, err := a.find(dir)
			if err != nil {
				return err
			}
			w, members, err := a.around(p)
			if err != nil {
				return err
			}
			if w == nil {
				a.note("Warning: there is no workspace here. Its %s would have the type workspace", project.Name)
				return nil
			}
			fmt.Fprintf(a.out, "workspace: %s\n", w.Dir)
			for _, m := range members {
				fmt.Fprintf(a.out, "  - %s (%s) %s\n", m.Title(), m.Dir, m.Type)
			}
			return nil
		},
	}
}

// runCommand has a command for each entry of project.run, so that the help and
// the shell know them.
func (a *app) runCommand() *cobra.Command {
	c := group("run", "Run a command that the project file defines")
	c.Long = "Runs an entry of project.run in the project file. In a workspace it runs in each project that\n" +
		"has it, at the same time unless the workspace gives an order. Further arguments go to the last\n" +
		"command of the entry, options for it after two dashes."
	here, err := os.Getwd()
	var p *project.Project
	if err == nil {
		p, err = project.Find(here)
	}
	var members []*project.Project
	if err == nil {
		members, err = p.Members()
	}
	if err != nil {
		c.Args = func(*cobra.Command, []string) error { return err }
		return c
	}
	c.Args = func(c *cobra.Command, args []string) error {
		if len(args) == 0 {
			return nil
		}
		if !p.Found {
			return wrong("No such command '%s', because %s.", args[0], noProject)
		}
		err := noCommand(c, args[0])
		if known := slices.Collect(maps.Keys(names(p, members))); len(known) > 0 {
			slices.Sort(known)
			err = wrong("%w The project file has: %s.", err, strings.Join(known, ", "))
		}
		return err
	}
	if p.Type != project.Workspace {
		for name, entry := range p.Run {
			c.AddCommand(&cobra.Command{
				Use: name, Short: cmp.Or(entry.Description, strings.Join(entry.Commands, " && ")),
				DisableFlagParsing: true, // they are for the command
				RunE: func(c *cobra.Command, args []string) error {
					if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
						return c.Help()
					}
					if len(args) > 0 && args[0] == "--" {
						args = args[1:]
					}
					a.about(p)
					ok, err := a.run(p, name, entry, args, a.out, a.err)
					if err == nil && !ok {
						err = fmt.Errorf("'%s' failed in %s", name, p.Title())
					}
					return err
				},
			})
		}
		return c
	}
	for name := range names(p, members) {
		c.AddCommand(a.runAllCommand(p, members, name))
	}
	return c
}

// names are those of the entries of project.run, in a workspace of all projects.
func names(p *project.Project, members []*project.Project) map[string]bool {
	if p.Type != project.Workspace {
		members = []*project.Project{p}
	}
	all := map[string]bool{}
	for _, m := range members {
		for name := range m.Run {
			all[name] = true
		}
	}
	return all
}

func (a *app) runAllCommand(w *project.Project, members []*project.Project, name string) *cobra.Command {
	var sequential *bool
	var list bool
	var kind string
	var only []string
	c := &cobra.Command{
		Use: name + " [flags] [-- ARG...]", Short: "Run " + name + " in each project that has it",
		RunE: func(_ *cobra.Command, args []string) error {
			if err := checkKind(kind); err != nil {
				return err
			}
			a.about(w)
			chosen := a.choose(members, only, kind)
			chosen = slices.DeleteFunc(chosen, func(p *project.Project) bool { return p.Run[name] == nil })
			order := w.Order[name]
			place := func(p *project.Project) int {
				if at := slices.Index(order, p.Name); at >= 0 {
					return at
				}
				return len(order)
			}
			slices.SortStableFunc(chosen, func(a, b *project.Project) int { return place(a) - place(b) })
			if list {
				for _, p := range chosen {
					fmt.Fprintf(a.out, "%s: %s\n", p.Title(), strings.Join(p.Run[name].Commands, " && "))
				}
				return nil
			}
			return a.runAll(chosen, name, args, len(order) == 0 && (sequential == nil || !*sequential))
		},
	}
	f := c.Flags()
	either(f, &sequential, "sequential,s", "concurrent,c", "one project after the other")
	f.BoolVarP(&list, "list", "l", false, "only show the commands")
	f.StringVarP(&kind, "type", "t", "", "only projects of this type: "+strings.Join(kinds, ", "))
	f.StringArrayVarP(&only, "project-name", "p", nil, "only this project, can be repeated")
	return c
}

// choose returns the projects with one of the names and the type.
func (a *app) choose(members []*project.Project, only []string, kind string) (chosen []*project.Project) {
	missing := slices.Clone(only)
	for _, p := range members {
		if (kind == "" || p.Type == kind) && (len(only) == 0 || slices.Contains(only, p.Title())) {
			chosen = append(chosen, p)
			missing = slices.DeleteFunc(missing, func(name string) bool { return name == p.Title() })
		}
	}
	if len(missing) > 0 {
		a.note("Warning: there is no such project: %s", strings.Join(missing, ", "))
	}
	return chosen
}

// runAll runs an entry in all projects. Side by side, each one shows its output
// as a whole when it is done.
func (a *app) runAll(chosen []*project.Project, name string, args []string, parallel bool) error {
	results, errs := make([]bool, len(chosen)), make([]error, len(chosen))
	var group sync.WaitGroup
	var show sync.Mutex
	for i, p := range chosen {
		if !parallel {
			fmt.Fprintf(a.out, "== %s\n", p.Title())
			if results[i], errs[i] = a.run(p, name, p.Run[name], args, a.out, a.err); !results[i] {
				break // AlgoKit stops here too
			}
			continue
		}
		group.Go(func() {
			var out, diag bytes.Buffer
			results[i], errs[i] = a.run(p, name, p.Run[name], args, &out, &diag)
			show.Lock()
			defer show.Unlock()
			fmt.Fprintf(a.out, "== %s\n%s", p.Title(), &out)
			a.err.Write(diag.Bytes())
		})
	}
	group.Wait()
	for i, p := range chosen {
		if errs[i] != nil {
			return errs[i]
		}
		if !results[i] {
			return fmt.Errorf("'%s' failed in %s", name, p.Title())
		}
	}
	return nil
}

func (a *app) linkCommand() *cobra.Command {
	var all, fast bool
	var language, version string
	var only []string
	c := &cobra.Command{
		Use: "link", Short: "Generate clients for the contracts of the workspace", Args: noArgs,
		Long: "Generates typed clients with the generators of AlgoKit, for the builds of the contract projects\n" +
			"in the workspace. It runs in a project of the type frontend and writes to its project.artifacts.",
		RunE: func(*cobra.Command, []string) error {
			if !slices.Contains(client.Languages, language) {
				return wrong("Invalid value for '--language': '%s' is not one of '%s'.", language, strings.Join(client.Languages, "', '"))
			}
			return a.link(all, fast, language, version, only)
		},
	}
	f := c.Flags()
	f.StringArrayVarP(&only, "project-name", "p", nil, "only this contract project, can be repeated")
	f.StringVarP(&language, "language", "l", "typescript", "language of the clients: "+strings.Join(client.Languages, ", "))
	f.BoolVarP(&all, "all", "a", false, "all contract projects")
	f.BoolVarP(&fast, "fail-fast", "f", false, "stop at the first failure")
	f.StringVarP(&version, "version", "v", "", "version of the generator, by default the one of the project or the one that TealGo is tested with")
	return c
}

// linkOne generates a client beside its place and moves it there, unless there
// is a different one from another build of this call. AlgoKit keeps one of them
// and says nothing. Further arguments go to the generator.
func linkOne(g client.Generator, spec *client.Spec, to string, from map[string]string, args ...string) error {
	dir := filepath.Dir(to)
	if client.IsBuild(filepath.Join(dir, build.Interface)) {
		return fmt.Errorf("%s is a build, and no new one would replace it with a client in it. Name another directory", build.Show(dir))
	}
	if err := files.Check(g.Dir, dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(dir, ".link-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	made := filepath.Join(tmp, filepath.Base(to))
	if err := g.Run(spec, made, args...); err != nil {
		return err
	}
	first, taken := from[strings.ToLower(to)] // some systems do not tell a.py from A.py
	if !taken {
		from[strings.ToLower(to)] = spec.Path
		return os.Rename(made, to)
	}
	text, err := os.ReadFile(made)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(to)
	if err == nil && !bytes.Equal(old, text) {
		err = fmt.Errorf("a different contract has the client %s already: %s. Give one another name, or make their clients one by one", build.Show(to), build.Show(first))
	}
	return err
}

// linked writes a client as algokit project link names it.
func linked(g client.Generator, f face, dir string, from map[string]string) (string, error) {
	spec, err := f.read()
	if err != nil {
		return "", err
	}
	to := filepath.Join(dir, spec.Title(g.Language)+client.Extension(g.Language))
	return to, linkOne(g, spec, to, from)
}

func (a *app) link(all, fast bool, language, version string, only []string) error {
	p, _, err := a.project()
	if err != nil {
		return err
	}
	if p.Type != project.Frontend {
		a.note("Warning: nothing is linked, because this is no project of the type frontend")
		return nil
	}
	w, members, err := a.around(p)
	if err != nil {
		return err
	}
	if w == nil {
		a.note("Warning: nothing is linked, because the project is in no workspace")
		return nil
	}
	members = slices.DeleteFunc(members, func(p *project.Project) bool { return p.Type != project.Contract })
	if len(only) == 0 && !all && len(members) > 0 {
		if !terminal() {
			return errors.New("name the contract projects with --project-name, or take --all")
		}
		var options []huh.Option[string]
		for _, m := range members {
			options = append(options, huh.NewOption(m.Title(), m.Title()))
		}
		if err := question(huh.NewMultiSelect[string]().Title("Which contract projects?").Options(options...).Value(&only)); err != nil || len(only) == 0 {
			return err
		}
	}
	manager, err := a.manager(p, language)
	if err != nil {
		return err
	}
	failed := 0
	from := map[string]string{} // the build of each client that is written
	for _, m := range a.choose(members, only, "") {
		var faces []face
		bad := 0
		if exists(m.Output()) {
			if faces, bad, err = a.interfaces(m.Output(), false); err != nil {
				return err
			}
		}
		if failed += bad; bad > 0 && fast {
			return errors.New("a client is missing")
		}
		if len(faces) == 0 && bad == 0 {
			a.note("Warning: %s has no build in %s. Run tealgokit compile there first", m.Title(), build.Show(m.Output()))
		}
		for _, f := range faces {
			g := client.Generator{Language: language, Version: version, Manager: manager, Dir: p.Dir, Out: a.err, Verbose: a.verbose}
			to, err := linked(g, f, p.Output(), from)
			if err != nil {
				failed++
				a.note("%s: %v", build.Show(f.path), err)
				if fast {
					return errors.New("a client is missing")
				}
				continue
			}
			fmt.Fprintf(a.out, "%s: %s\n", build.Show(f.path), build.Show(to))
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d clients are missing", failed)
	}
	return nil
}
